// SPDX-License-Identifier: Apache-2.0
package analyzer

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/aggregate"
	"github.com/Meli0dass/fsfootprint/internal/filesystem"
	"github.com/Meli0dass/fsfootprint/internal/filesystem/getfsmap"
	"github.com/Meli0dass/fsfootprint/internal/mapper"
	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

type MountResolver interface {
	Resolve(string) (topology.Mount, error)
}

type Analyzer struct {
	Mounts   MountResolver
	Topology topology.Discoverer
	Scanner  filesystem.Scanner
	Resolver mapper.Resolver
}

func New() Analyzer {
	return Analyzer{
		Mounts: topology.MountResolver{}, Topology: topology.SysfsDiscoverer{},
		Scanner: getfsmap.Scanner{}, Resolver: mapper.Resolver{},
	}
}

func (a Analyzer) Analyze(ctx context.Context, target string) (model.AnalysisResult, error) {
	return a.AnalyzeWithOptions(ctx, target, Options{})
}

func (a Analyzer) AnalyzeWithOptions(ctx context.Context, target string, options Options) (model.AnalysisResult, error) {
	if a.Mounts == nil || a.Topology == nil || a.Scanner == nil {
		return model.AnalysisResult{}, fmt.Errorf("analyzer dependencies are incomplete")
	}
	mount, err := a.Mounts.Resolve(target)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	topo, err := a.Topology.Discover(ctx, mount.Device)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	if err := topo.Validate(); err != nil {
		return model.AnalysisResult{}, err
	}
	before := topologyFingerprint(topo)
	extents, err := a.Scanner.Scan(ctx, mount.MountPoint)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	acc := aggregate.NewAccumulator()
	var edgeAcc *aggregate.EdgeAccumulator
	var observe mapper.EdgeObserver
	if options.IncludeTopology {
		edgeAcc = aggregate.NewEdgeAccumulator()
		observe = edgeAcc.Add
	}
	var scannedLogical uint64
	for i := range extents {
		extent := &extents[i]
		extent.Device = mount.Device
		if extent.LengthBytes > ^uint64(0)-scannedLogical {
			return model.AnalysisResult{}, fmt.Errorf("logical extent total overflows")
		}
		scannedLogical += extent.LengthBytes
		mapped, err := a.Resolver.ResolveWithObserver(ctx, topo, model.MapRequest{
			Device: mount.Device, OffsetBytes: extent.OffsetBytes,
			LengthBytes: extent.LengthBytes, Role: roleFor(extent.Kind),
		}, observe)
		if err != nil {
			return model.AnalysisResult{}, err
		}
		for _, item := range mapped {
			acc.Add(item)
		}
	}
	filesystemUsed := scannedLogical
	if provider, ok := a.Scanner.(filesystem.UsageProvider); ok {
		filesystemUsed, err = provider.UsedBytes(ctx, mount.MountPoint)
		if err != nil {
			return model.AnalysisResult{}, err
		}
	}
	after, err := a.Topology.Discover(ctx, mount.Device)
	if err != nil {
		return model.AnalysisResult{}, fmt.Errorf("re-read block topology: %w", err)
	}
	if topologyFingerprint(after) != before {
		return model.AnalysisResult{}, fmt.Errorf("block topology changed during scan")
	}
	usage := acc.Result()
	usage, err = alignUsage(usage, scannedLogical, filesystemUsed)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	publicUsage := make([]model.DeviceUsage, 0, len(usage))
	var physicalData, redundancy, physicalFootprint uint64
	for _, item := range usage {
		physicalData += item.DataBytes + item.MetadataBytes + item.UnknownBytes
		redundancy += item.MirrorBytes + item.ParityBytes
		physicalFootprint += item.TotalBytes
		if device, ok := after.Device(item.Device); ok {
			item.SizeBytes = device.SizeBytes
			if device.Path != "" {
				item.Device = model.DeviceID(device.Path)
			}
		}
		item.UsedBytes = item.TotalBytes
		publicUsage = append(publicUsage, item)
	}
	sort.Slice(publicUsage, func(i, j int) bool { return publicUsage[i].Device < publicUsage[j].Device })
	warnings := []string{"filesystem allocated extents mapped through read-only block topology"}
	accountingMode := "unscaled"
	if filesystemUsed != scannedLogical {
		accountingMode = "df-scaled"
		warnings = append(warnings, fmt.Sprintf("device usage scaled from %d scanned allocated bytes to %d statfs used bytes", scannedLogical, filesystemUsed))
	}
	accuracy := "full"
	topoList := topologyDevices(after)
	var physicalCapacity uint64
	var warnedSuperblock bool
	for _, dev := range topoList {
		if dev.Type == model.DeviceRaw {
			physicalCapacity += dev.SizeBytes
		}
		if dev.DM != nil && dev.DM.Suspended {
			accuracy = "best-effort"
			warnings = append(warnings, fmt.Sprintf("DM device %s is suspended", dev.Name))
		}
		if dev.MD == nil {
			continue
		}
		if !isStableMD(*dev.MD) {
			accuracy = "best-effort"
			if reshapePos := strings.TrimSpace(dev.MD.ReshapePosition); reshapePos != "" && reshapePos != "none" {
				warnings = append(warnings, fmt.Sprintf("MD array %s has active reshape at %s", dev.Name, reshapePos))
			} else {
				warnings = append(warnings, fmt.Sprintf("MD array %s is not in a stable clean/idle state", dev.Name))
			}
		}
		if !warnedSuperblock && (dev.MD.Level == "raid1" || dev.MD.Level == "raid10") {
			warnings = append(warnings, "MD superblock and internal bitmap space are not included")
			warnedSuperblock = true
		}
	}
	result := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             mount.MountPoint,
		FilesystemUsedBytes:    filesystemUsed,
		ScannedAllocatedBytes:  scannedLogical,
		AccountingMode:         accountingMode,
		Filesystem:             model.FilesystemInfo{Mountpoint: mount.MountPoint, Type: mount.FSType, Source: mount.Source, Device: mount.Device},
		Target:                 target,
		LogicalAllocatedBytes:  filesystemUsed,
		PhysicalDataBytes:      physicalData,
		RedundancyBytes:        redundancy,
		PhysicalFootprintBytes: physicalFootprint,
		PhysicalCapacityBytes:  physicalCapacity,
		Devices:                publicUsage,
		Accuracy:               accuracy,
		Warnings:               warnings,
	}
	if options.IncludeTopology {
		result.Topology = topoList
		edgeAcc.EnsureTopology(after)
		result.TopologyEdges = alignEdges(edgeAcc.Result(), scannedLogical, filesystemUsed)
	}
	if options.IncludeExtents {
		result.SourceExtents = extents
	}
	return result, nil
}

func isStableMD(info model.MDInfo) bool {
	if strings.TrimSpace(info.ArrayState) != "clean" {
		return false
	}
	if strings.TrimSpace(info.ReshapePosition) != "none" {
		return false
	}
	syncAction := strings.TrimSpace(info.SyncAction)
	if strings.EqualFold(strings.TrimSpace(info.Level), "raid0") {
		return syncAction == "" || syncAction == "idle"
	}
	return syncAction == "idle"
}

func roleFor(kind model.ExtentKind) model.PhysicalRole {
	switch kind {
	case model.ExtentData:
		return model.RoleData
	case model.ExtentMetadata:
		return model.RoleMetadata
	default:
		return model.RoleUnknown
	}
}

func topologyDevices(t *topology.Topology) []model.BlockDevice {
	ids := make([]string, 0, len(t.Devices))
	for id := range t.Devices {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)
	out := make([]model.BlockDevice, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.Devices[model.DeviceID(id)])
	}
	return out
}

func topologyFingerprint(t *topology.Topology) string {
	devices := topologyDevices(t)
	b, _ := json.Marshal(devices)
	return string(b)
}

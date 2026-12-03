// SPDX-License-Identifier: Apache-2.0

// Package fsfootprint maps Linux filesystem allocated space through the block
// device stack (RAW, DM/LVM linear, MD RAID0/1/10 near) in read-only mode.
package fsfootprint

import (
	"context"
	"slices"

	"github.com/Meli0dass/fsfootprint/internal/analyzer"
	"github.com/Meli0dass/fsfootprint/internal/model"
)

// DeviceID identifies a block device by major:minor or its resolved device path.
type DeviceID string

// DeviceType identifies the block device layer role.
type DeviceType string

const (
	DeviceRaw DeviceType = "raw"
	DeviceMD  DeviceType = "md"
	DeviceDM  DeviceType = "dm"
)

// ExtentKind classifies a filesystem-level allocated extent.
type ExtentKind string

const (
	ExtentData     ExtentKind = "data"
	ExtentMetadata ExtentKind = "metadata"
	ExtentUnknown  ExtentKind = "unknown"
)

// Extent represents a byte-granular allocated range reported by the filesystem scanner.
type Extent struct {
	Device      DeviceID   `json:"device"`
	OffsetBytes uint64     `json:"offset_bytes"`
	LengthBytes uint64     `json:"length_bytes"`
	Kind        ExtentKind `json:"kind"`
	Owner       string     `json:"owner,omitempty"`
}

// MDMember describes one member slot in an MD RAID array.
type MDMember struct {
	Device          DeviceID `json:"device"`
	Slot            int      `json:"slot"`
	States          []string `json:"states,omitempty"`
	DataOffsetBytes uint64   `json:"data_offset_bytes"`
	DataSizeBytes   uint64   `json:"data_size_bytes"`
}

// MDInfo describes runtime MD array geometry and state.
type MDInfo struct {
	Level           string     `json:"level"`
	Layout          int        `json:"layout,omitempty"`
	ChunkBytes      uint64     `json:"chunk_bytes,omitempty"`
	RaidDisks       int        `json:"raid_disks"`
	ArrayState      string     `json:"array_state,omitempty"`
	SyncAction      string     `json:"sync_action,omitempty"`
	ReshapePosition string     `json:"reshape_position,omitempty"`
	Members         []MDMember `json:"members,omitempty"`
}

// DMSegment describes one Device Mapper table segment. Non-linear targets omit parameters.
type DMSegment struct {
	StartBytes       uint64   `json:"start_bytes"`
	LengthBytes      uint64   `json:"length_bytes"`
	Target           string   `json:"target"`
	Device           DeviceID `json:"device,omitempty"`
	DeviceStartBytes uint64   `json:"device_start_bytes,omitempty"`
}

// DMInfo describes runtime Device Mapper device metadata and active table segments.
type DMInfo struct {
	Name      string      `json:"name,omitempty"`
	UUID      string      `json:"uuid,omitempty"`
	Suspended bool        `json:"suspended,omitempty"`
	Segments  []DMSegment `json:"segments,omitempty"`
}

// BlockDevice describes a node in the discovered block topology graph.
type BlockDevice struct {
	ID                DeviceID   `json:"id"`
	Name              string     `json:"name"`
	Path              string     `json:"path"`
	Type              DeviceType `json:"type"`
	SizeBytes         uint64     `json:"size_bytes"`
	LogicalBlockBytes uint64     `json:"logical_block_bytes"`
	Children          []DeviceID `json:"children,omitempty"`
	MD                *MDInfo    `json:"md,omitempty"`
	DM                *DMInfo    `json:"dm,omitempty"`
}

// FilesystemInfo identifies the analyzed mounted filesystem.
type FilesystemInfo struct {
	Mountpoint string   `json:"mountpoint"`
	Type       string   `json:"type"`
	Source     string   `json:"source"`
	Device     DeviceID `json:"device"`
}

// DeviceUsage summarizes allocated physical space on one leaf block device.
// Adding struct fields preserves Go source compatibility for keyed struct literals;
// unkeyed positional struct literals are not part of the compatibility guarantee.
type DeviceUsage struct {
	Device        DeviceID `json:"device"`
	UsedBytes     uint64   `json:"used_bytes"`
	RawUsedBytes  uint64   `json:"raw_used_bytes"`
	SizeBytes     uint64   `json:"size_bytes"`
	DataBytes     uint64   `json:"data_bytes"`
	MetadataBytes uint64   `json:"metadata_bytes"`
	MirrorBytes   uint64   `json:"mirror_bytes"`
	ParityBytes   uint64   `json:"parity_bytes"`
	UnknownBytes  uint64   `json:"unknown_bytes"`
}

// TopologyEdge records byte-granular usage flowing along one directed
// parent->child block topology hop. From and To reference BlockDevice.ID values
// in Result.Topology.
type TopologyEdge struct {
	From          DeviceID `json:"from"`
	To            DeviceID `json:"to"`
	UsedBytes     uint64   `json:"used_bytes"`
	RawUsedBytes  uint64   `json:"raw_used_bytes"`
	DataBytes     uint64   `json:"data_bytes"`
	MetadataBytes uint64   `json:"metadata_bytes"`
	MirrorBytes   uint64   `json:"mirror_bytes"`
	ParityBytes   uint64   `json:"parity_bytes"`
	UnknownBytes  uint64   `json:"unknown_bytes"`
}

// Result contains the filesystem-to-physical-device allocation analysis output.
// Adding struct fields preserves Go source compatibility for keyed struct literals;
// unkeyed positional struct literals are not part of the compatibility guarantee.
type Result struct {
	SchemaVersion          int            `json:"schema_version"`
	Mountpoint             string         `json:"mountpoint"`
	FilesystemUsedBytes    uint64         `json:"filesystem_used_bytes"`
	ScannedAllocatedBytes  uint64         `json:"scanned_allocated_bytes"`
	AccountingMode         string         `json:"accounting_mode"`
	Filesystem             FilesystemInfo `json:"filesystem"`
	LogicalAllocatedBytes  uint64         `json:"logical_allocated_bytes"`
	PhysicalDataBytes      uint64         `json:"physical_data_bytes"`
	RedundancyBytes        uint64         `json:"redundancy_bytes"`
	PhysicalFootprintBytes uint64         `json:"physical_footprint_bytes"`
	PhysicalCapacityBytes  uint64         `json:"physical_capacity_bytes"`
	Accuracy               string         `json:"accuracy"`
	Warnings               []string       `json:"warnings,omitempty"`
	Devices                []DeviceUsage  `json:"devices"`
	Topology               []BlockDevice  `json:"topology,omitempty"`
	TopologyEdges          []TopologyEdge `json:"topology_edges,omitempty"`
	SourceExtents          []Extent       `json:"source_extents,omitempty"`
}

type options struct {
	includeTopology bool
	includeExtents  bool
}

// Option configures Analyze behavior.
type Option func(*options)

// WithTopology includes the discovered block device topology graph in
// Result.Topology and per-hop edge accounting in Result.TopologyEdges.
func WithTopology() Option {
	return func(o *options) {
		o.includeTopology = true
	}
}

// WithExtents includes the scanned filesystem extents in Result.SourceExtents.
func WithExtents() Option {
	return func(o *options) {
		o.includeExtents = true
	}
}

// Analyzer performs read-only filesystem-to-physical-device mapping analysis.
type Analyzer struct {
	inner analyzer.Analyzer
}

// New constructs an Analyzer backed by Linux sysfs, mountinfo, DM ioctl, and FS_IOC_GETFSMAP.
func New() *Analyzer {
	return &Analyzer{inner: analyzer.New()}
}

// Analyze analyzes the mounted filesystem containing target (mountpoint, path, or block device path).
func Analyze(ctx context.Context, target string, opts ...Option) (Result, error) {
	return New().Analyze(ctx, target, opts...)
}

// Analyze analyzes the mounted filesystem containing target (mountpoint, path, or block device path).
func (a *Analyzer) Analyze(ctx context.Context, target string, opts ...Option) (Result, error) {
	var cfg options
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	res, err := a.inner.AnalyzeWithOptions(ctx, target, analyzer.Options{
		IncludeTopology: cfg.includeTopology,
		IncludeExtents:  cfg.includeExtents,
	})
	if err != nil {
		return Result{}, err
	}
	return convertResult(res), nil
}

func convertResult(m model.AnalysisResult) Result {
	out := Result{
		SchemaVersion:         m.SchemaVersion,
		Mountpoint:            m.Mountpoint,
		FilesystemUsedBytes:   m.FilesystemUsedBytes,
		ScannedAllocatedBytes: m.ScannedAllocatedBytes,
		AccountingMode:        m.AccountingMode,
		Filesystem: FilesystemInfo{
			Mountpoint: m.Filesystem.Mountpoint,
			Type:       m.Filesystem.Type,
			Source:     m.Filesystem.Source,
			Device:     DeviceID(m.Filesystem.Device),
		},
		LogicalAllocatedBytes:  m.LogicalAllocatedBytes,
		PhysicalDataBytes:      m.PhysicalDataBytes,
		RedundancyBytes:        m.RedundancyBytes,
		PhysicalFootprintBytes: m.PhysicalFootprintBytes,
		PhysicalCapacityBytes:  m.PhysicalCapacityBytes,
		Accuracy:               m.Accuracy,
		Warnings:               slices.Clone(m.Warnings),
		Devices:                make([]DeviceUsage, len(m.Devices)),
	}
	for i, d := range m.Devices {
		out.Devices[i] = DeviceUsage{
			Device:        DeviceID(d.Device),
			UsedBytes:     d.UsedBytes,
			RawUsedBytes:  d.RawUsedBytes,
			SizeBytes:     d.SizeBytes,
			DataBytes:     d.DataBytes,
			MetadataBytes: d.MetadataBytes,
			MirrorBytes:   d.MirrorBytes,
			ParityBytes:   d.ParityBytes,
			UnknownBytes:  d.UnknownBytes,
		}
	}
	if len(m.Topology) > 0 {
		out.Topology = make([]BlockDevice, len(m.Topology))
		for i, dev := range m.Topology {
			out.Topology[i] = convertBlockDevice(dev)
		}
	}
	if len(m.TopologyEdges) > 0 {
		out.TopologyEdges = make([]TopologyEdge, len(m.TopologyEdges))
		for i, edge := range m.TopologyEdges {
			out.TopologyEdges[i] = TopologyEdge{
				From:          DeviceID(edge.From),
				To:            DeviceID(edge.To),
				UsedBytes:     edge.UsedBytes,
				RawUsedBytes:  edge.RawUsedBytes,
				DataBytes:     edge.DataBytes,
				MetadataBytes: edge.MetadataBytes,
				MirrorBytes:   edge.MirrorBytes,
				ParityBytes:   edge.ParityBytes,
				UnknownBytes:  edge.UnknownBytes,
			}
		}
	}
	if len(m.SourceExtents) > 0 {
		out.SourceExtents = make([]Extent, len(m.SourceExtents))
		for i, e := range m.SourceExtents {
			out.SourceExtents[i] = Extent{
				Device:      DeviceID(e.Device),
				OffsetBytes: e.OffsetBytes,
				LengthBytes: e.LengthBytes,
				Kind:        ExtentKind(e.Kind),
				Owner:       e.Owner,
			}
		}
	}
	return out
}

func convertBlockDevice(dev model.BlockDevice) BlockDevice {
	out := BlockDevice{
		ID:                DeviceID(dev.ID),
		Name:              dev.Name,
		Path:              dev.Path,
		Type:              DeviceType(dev.Type),
		SizeBytes:         dev.SizeBytes,
		LogicalBlockBytes: dev.LogicalBlockBytes,
	}
	if len(dev.Children) > 0 {
		out.Children = make([]DeviceID, len(dev.Children))
		for i, c := range dev.Children {
			out.Children[i] = DeviceID(c)
		}
	}
	if dev.MD != nil {
		md := &MDInfo{
			Level:           dev.MD.Level,
			Layout:          dev.MD.Layout,
			ChunkBytes:      dev.MD.ChunkBytes,
			RaidDisks:       dev.MD.RaidDisks,
			ArrayState:      dev.MD.ArrayState,
			SyncAction:      dev.MD.SyncAction,
			ReshapePosition: dev.MD.ReshapePosition,
		}
		if len(dev.MD.Members) > 0 {
			md.Members = make([]MDMember, len(dev.MD.Members))
			for i, mem := range dev.MD.Members {
				md.Members[i] = MDMember{
					Device:          DeviceID(mem.Device),
					Slot:            mem.Slot,
					States:          slices.Clone(mem.States),
					DataOffsetBytes: mem.DataOffsetBytes,
					DataSizeBytes:   mem.DataSizeBytes,
				}
			}
		}
		out.MD = md
	}
	if dev.DM != nil {
		dm := &DMInfo{
			Name:      dev.DM.Name,
			UUID:      dev.DM.UUID,
			Suspended: dev.DM.Suspended,
		}
		if len(dev.DM.Segments) > 0 {
			dm.Segments = make([]DMSegment, len(dev.DM.Segments))
			for i, seg := range dev.DM.Segments {
				dm.Segments[i] = DMSegment{
					StartBytes:       seg.StartBytes,
					LengthBytes:      seg.LengthBytes,
					Target:           seg.Target,
					Device:           DeviceID(seg.Device),
					DeviceStartBytes: seg.DeviceStartBytes,
				}
			}
		}
		out.DM = dm
	}
	return out
}

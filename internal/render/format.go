// SPDX-License-Identifier: Apache-2.0
package render

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// FormatBytes formats a byte count as exact bytes when rawBytes is true (or < 1 KiB),
// or as binary IEC units (KiB..EiB) with two decimal places.
func FormatBytes(n uint64, rawBytes bool) string {
	if rawBytes || n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	val := float64(n)
	for _, u := range units {
		val /= 1024.0
		if val < 1024.0 || u == "EiB" {
			return fmt.Sprintf("%.2f %s", val, u)
		}
	}
	return fmt.Sprintf("%d B", n)
}

// AccountingSummary formats the human-readable df-alignment mode and scale multiplier.
func AccountingSummary(result model.AnalysisResult) string {
	mode := result.AccountingMode
	if mode == "" {
		if result.FilesystemUsedBytes == result.ScannedAllocatedBytes {
			mode = "unscaled"
		} else {
			mode = "df-scaled"
		}
	}
	if mode == "df-scaled" && result.ScannedAllocatedBytes > 0 {
		approx := float64(result.FilesystemUsedBytes) / float64(result.ScannedAllocatedBytes)
		return fmt.Sprintf("accounting: df-scaled, ~%.2fx", approx)
	}
	return "accounting: " + mode
}

// FormatPercent renders part/total as a percentage with one decimal place.
func FormatPercent(part, total uint64) string {
	if total == 0 {
		return "0.0%"
	}
	return fmt.Sprintf("%.1f%%", float64(part)*100.0/float64(total))
}

// WriteSummaryHeader prints the shared mountpoint, accounting, physical footprint,
// backing capacity, and accuracy summary lines used by table and tree terminal outputs.
func WriteSummaryHeader(w io.Writer, result model.AnalysisResult, verbose, rawBytes bool) error {
	if verbose {
		if _, err := fmt.Fprintf(w, "Mountpoint:         %s (%s on %s, device=%s)\n",
			result.Mountpoint, result.Filesystem.Type, result.Filesystem.Source, result.Filesystem.Device); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "Mountpoint:         %s (%s on %s)\n",
			result.Mountpoint, result.Filesystem.Type, result.Filesystem.Source); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "Filesystem used:    %s (df -B1)\n", FormatBytes(result.FilesystemUsedBytes, rawBytes)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Scanned allocated:  %s (%s)\n", FormatBytes(result.ScannedAllocatedBytes, rawBytes), AccountingSummary(result)); err != nil {
		return err
	}

	var totalMirror, totalParity uint64
	for _, d := range result.Devices {
		totalMirror += d.MirrorBytes
		totalParity += d.ParityBytes
	}
	if totalParity > 0 {
		if _, err := fmt.Fprintf(w, "Physical footprint: %s (primary: %s, mirror: %s, parity: %s)\n",
			FormatBytes(result.PhysicalFootprintBytes, rawBytes),
			FormatBytes(result.PhysicalDataBytes, rawBytes),
			FormatBytes(totalMirror, rawBytes),
			FormatBytes(totalParity, rawBytes)); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "Physical footprint: %s (primary: %s, mirror: %s)\n",
			FormatBytes(result.PhysicalFootprintBytes, rawBytes),
			FormatBytes(result.PhysicalDataBytes, rawBytes),
			FormatBytes(totalMirror, rawBytes)); err != nil {
			return err
		}
	}
	capText := "n/a"
	if result.PhysicalCapacityBytes > 0 {
		capText = FormatBytes(result.PhysicalCapacityBytes, rawBytes)
	}
	if _, err := fmt.Fprintf(w, "Backing capacity:   %s\n", capText); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Accuracy:           %s\n", result.Accuracy)
	return err
}

type graphIndex struct {
	devByID   map[model.DeviceID]model.BlockDevice
	outEdges  map[model.DeviceID][]model.TopologyEdge
	inDegree  map[model.DeviceID]int
	inEdges   map[model.DeviceID][]model.TopologyEdge
	usageByID map[model.DeviceID]model.DeviceUsage
}

func buildGraph(result model.AnalysisResult) graphIndex {
	idx := graphIndex{
		devByID:   make(map[model.DeviceID]model.BlockDevice, len(result.Topology)),
		outEdges:  make(map[model.DeviceID][]model.TopologyEdge),
		inDegree:  make(map[model.DeviceID]int),
		inEdges:   make(map[model.DeviceID][]model.TopologyEdge),
		usageByID: make(map[model.DeviceID]model.DeviceUsage, len(result.Devices)),
	}
	for _, d := range result.Topology {
		idx.devByID[d.ID] = d
	}
	for _, u := range result.Devices {
		var matched bool
		for _, d := range result.Topology {
			if (d.Path != "" && model.DeviceID(d.Path) == u.Device) || d.ID == u.Device {
				idx.usageByID[d.ID] = u
				matched = true
				break
			}
		}
		if !matched {
			idx.usageByID[u.Device] = u
		}
	}
	for _, e := range result.TopologyEdges {
		idx.outEdges[e.From] = append(idx.outEdges[e.From], e)
		idx.inEdges[e.To] = append(idx.inEdges[e.To], e)
		idx.inDegree[e.To]++
	}
	for parentID, edges := range idx.outEdges {
		parent, hasParent := idx.devByID[parentID]
		if !hasParent {
			sort.Slice(edges, func(i, j int) bool { return edges[i].To < edges[j].To })
			idx.outEdges[parentID] = edges
			continue
		}
		orderRank := childOrderMap(parent)
		sort.SliceStable(edges, func(i, j int) bool {
			ri, oki := orderRank[edges[i].To]
			rj, okj := orderRank[edges[j].To]
			if oki && okj && ri != rj {
				return ri < rj
			}
			if oki != okj {
				return oki
			}
			return edges[i].To < edges[j].To
		})
		idx.outEdges[parentID] = edges
	}
	return idx
}

func childOrderMap(parent model.BlockDevice) map[model.DeviceID]int {
	rank := make(map[model.DeviceID]int)
	if parent.MD != nil {
		for _, m := range parent.MD.Members {
			if prev, ok := rank[m.Device]; !ok || m.Slot < prev {
				rank[m.Device] = m.Slot
			}
		}
		return rank
	}
	if parent.DM != nil {
		next := 0
		for _, seg := range parent.DM.Segments {
			if seg.Device == "" {
				continue
			}
			if _, ok := rank[seg.Device]; !ok {
				rank[seg.Device] = next
				next++
			}
		}
	}
	return rank
}

func deviceDisplayName(dev model.BlockDevice, fallback model.DeviceID) string {
	if dev.Type == model.DeviceDM && dev.DM != nil && dev.DM.Name != "" {
		return "/dev/mapper/" + dev.DM.Name
	}
	if dev.Path != "" {
		return dev.Path
	}
	if dev.Name != "" {
		return dev.Name
	}
	if dev.ID != "" {
		return string(dev.ID)
	}
	return string(fallback)
}

func deviceRoleTag(dev model.BlockDevice, fallbackID model.DeviceID, verbose bool) string {
	return deviceTagWithSize(dev, fallbackID, verbose, false, 0)
}

func deviceTagWithSize(dev model.BlockDevice, fallbackID model.DeviceID, verbose, rawBytes bool, leafSizeBytes uint64) string {
	var parts []string
	switch dev.Type {
	case model.DeviceDM:
		base := "dm"
		if dev.DM != nil && len(dev.DM.Segments) > 0 && dev.DM.Segments[0].Target != "" {
			base = "dm " + dev.DM.Segments[0].Target
		}
		parts = append(parts, base)
	case model.DeviceMD:
		base := "md"
		if dev.MD != nil && dev.MD.Level != "" {
			base = "md " + dev.MD.Level
		}
		parts = append(parts, base)
	default:
		parts = append(parts, "raw")
	}
	if leafSizeBytes > 0 {
		parts = append(parts, FormatBytes(leafSizeBytes, rawBytes))
	}
	if verbose {
		id := dev.ID
		if id == "" {
			id = fallbackID
		}
		if id != "" {
			parts = append(parts, fmt.Sprintf("id=%s", id))
		}
	}
	return strings.Join(parts, ", ")
}

func formatEdgeMetrics(e model.TopologyEdge, rawBytes, verbose, isLeaf bool, physFootprint uint64) string {
	if e.UsedBytes == 0 && e.RawUsedBytes == 0 {
		parts := []string{"unallocated"}
		if isLeaf {
			parts = append(parts, FormatPercent(0, physFootprint)+" of footprint")
		}
		return fmt.Sprintf("0 B (%s)", strings.Join(parts, ", "))
	}

	primary := e.DataBytes + e.MetadataBytes + e.UnknownBytes
	var parts []string
	switch {
	case primary > 0 && e.MirrorBytes == 0 && e.ParityBytes == 0:
		parts = append(parts, "primary")
	case primary == 0 && e.MirrorBytes > 0 && e.ParityBytes == 0:
		parts = append(parts, "mirror")
	case primary == 0 && e.MirrorBytes == 0 && e.ParityBytes > 0:
		parts = append(parts, "parity")
	default:
		if primary > 0 {
			parts = append(parts, "primary "+FormatBytes(primary, rawBytes))
		}
		if e.MirrorBytes > 0 {
			parts = append(parts, "mirror "+FormatBytes(e.MirrorBytes, rawBytes))
		}
		if e.ParityBytes > 0 {
			parts = append(parts, "parity "+FormatBytes(e.ParityBytes, rawBytes))
		}
	}
	if verbose {
		parts = append(parts, "raw "+FormatBytes(e.RawUsedBytes, rawBytes))
	}
	if isLeaf {
		parts = append(parts, FormatPercent(e.UsedBytes, physFootprint)+" of footprint")
	}
	return fmt.Sprintf("%s (%s)", FormatBytes(e.UsedBytes, rawBytes), strings.Join(parts, ", "))
}

// SPDX-License-Identifier: Apache-2.0
package raid0

import (
	"fmt"
	"sort"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

type Member struct {
	Device          model.DeviceID
	Slot            int
	DataOffsetBytes uint64
	DataSizeBytes   uint64
}

type Geometry struct {
	ChunkBytes uint64
	Layout     Layout
	Members    []Member
}

type Layout int

const (
	LayoutOriginal  Layout = 1
	LayoutAlternate Layout = 2
)

type zone struct {
	logicalStart uint64
	logicalLen   uint64
	memberStart  uint64
	active       []int
	diskShift    uint64
}

func (g Geometry) zones() ([]zone, error) {
	if g.ChunkBytes == 0 || len(g.Members) == 0 {
		return nil, fmt.Errorf("raid0 requires a positive chunk size and at least one member")
	}
	if g.Layout == 0 {
		g.Layout = LayoutOriginal
	}
	if g.Layout != LayoutOriginal && g.Layout != LayoutAlternate {
		return nil, fmt.Errorf("unsupported RAID0 layout %d", g.Layout)
	}
	boundaries := make([]uint64, 0, len(g.Members)+1)
	for _, m := range g.Members {
		if m.DataSizeBytes == 0 {
			return nil, fmt.Errorf("member %s has no usable space", m.Device)
		}
		usable := m.DataSizeBytes - (m.DataSizeBytes % g.ChunkBytes)
		if usable == 0 {
			return nil, fmt.Errorf("member %s is smaller than one RAID0 chunk", m.Device)
		}
		boundaries = append(boundaries, usable)
	}
	sort.Slice(boundaries, func(i, j int) bool { return boundaries[i] < boundaries[j] })
	unique := boundaries[:0]
	for _, b := range boundaries {
		if len(unique) == 0 || unique[len(unique)-1] != b {
			unique = append(unique, b)
		}
	}
	var logical uint64
	var previous uint64
	result := make([]zone, 0, len(unique))
	for _, boundary := range unique {
		if boundary == previous {
			continue
		}
		active := make([]int, 0, len(g.Members))
		for i, m := range g.Members {
			usable := m.DataSizeBytes - (m.DataSizeBytes % g.ChunkBytes)
			if usable > previous {
				active = append(active, i)
			}
		}
		if len(active) == 0 {
			break
		}
		physicalSpan := boundary - previous
		logicalLen := physicalSpan * uint64(len(active))
		diskShift := uint64(0)
		if g.Layout == LayoutOriginal && len(result) > 0 {
			diskShift = (previous / g.ChunkBytes) % uint64(len(active))
		}
		result = append(result, zone{logicalStart: logical, logicalLen: logicalLen, memberStart: previous, active: active, diskShift: diskShift})
		logical += logicalLen
		previous = boundary
	}
	return result, nil
}

// Map converts one MD logical byte range into member extents. It splits only at
// strip-zone and chunk boundaries, never per block.
func (g Geometry) Map(offset, length uint64) ([]model.MappedExtent, error) {
	return g.MapWithRole(offset, length, model.RoleData)
}

func (g Geometry) MapWithRole(offset, length uint64, role model.PhysicalRole) ([]model.MappedExtent, error) {
	if length == 0 {
		return nil, nil
	}
	zones, err := g.zones()
	if err != nil {
		return nil, err
	}
	end := offset + length
	if end < offset {
		return nil, fmt.Errorf("range overflow")
	}
	var total uint64
	for _, z := range zones {
		total += z.logicalLen
	}
	if offset >= total || end > total {
		return nil, fmt.Errorf("range [%d,%d) is outside RAID0 address space", offset, end)
	}
	var out []model.MappedExtent
	for _, z := range zones {
		zEnd := z.logicalStart + z.logicalLen
		start := max(offset, z.logicalStart)
		stop := min(end, zEnd)
		if start >= stop {
			continue
		}
		for cursor := start; cursor < stop; {
			local := cursor - z.logicalStart
			chunkOffset := local % g.ChunkBytes
			part := min(stop-cursor, g.ChunkBytes-chunkOffset)
			stripe := local / g.ChunkBytes
			memberIndex := stripe % uint64(len(z.active))
			if g.Layout == LayoutOriginal {
				memberIndex = (memberIndex + uint64(len(z.active)) - z.diskShift) % uint64(len(z.active))
			}
			memberIndex = uint64(z.active[memberIndex])
			memberChunk := stripe / uint64(len(z.active))
			member := g.Members[memberIndex]
			memberOffset := member.DataOffsetBytes + z.memberStart + memberChunk*g.ChunkBytes + chunkOffset
			out = append(out, model.MappedExtent{Device: member.Device, OffsetBytes: memberOffset, LengthBytes: part, Role: role})
			cursor += part
		}
	}
	return out, nil
}

func min(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}
func max(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

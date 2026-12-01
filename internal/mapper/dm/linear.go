// SPDX-License-Identifier: Apache-2.0
package dm

import (
	"fmt"
	"sort"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// Map translates a logical byte range on a DM device using its linear table segments.
// Any non-linear target or unmapped hole fails closed without echoing target parameters.
func Map(info model.DMInfo, offset, length uint64, role model.PhysicalRole) ([]model.MappedExtent, error) {
	if length == 0 {
		return nil, nil
	}
	if len(info.Segments) == 0 {
		return nil, fmt.Errorf("DM device %q has no active table segments", info.Name)
	}
	end := offset + length
	if end < offset {
		return nil, fmt.Errorf("DM range overflow")
	}

	segs := make([]model.DMSegment, len(info.Segments))
	copy(segs, info.Segments)
	sort.Slice(segs, func(i, j int) bool {
		return segs[i].StartBytes < segs[j].StartBytes
	})

	cursor := offset
	var out []model.MappedExtent
	for _, seg := range segs {
		if seg.LengthBytes == 0 {
			continue
		}
		segEnd := seg.StartBytes + seg.LengthBytes
		if segEnd < seg.StartBytes {
			return nil, fmt.Errorf("DM segment overflows bytes")
		}
		if segEnd <= cursor {
			continue
		}
		if seg.StartBytes > cursor {
			return nil, fmt.Errorf("DM range [%d,%d) hits unmapped hole at %d", offset, end, cursor)
		}
		if seg.Target != "linear" {
			return nil, fmt.Errorf("unsupported DM target %q", seg.Target)
		}
		if seg.Device == "" {
			return nil, fmt.Errorf("DM linear segment missing underlying device")
		}
		hi := end
		if segEnd < hi {
			hi = segEnd
		}
		delta := cursor - seg.StartBytes
		if seg.DeviceStartBytes > ^uint64(0)-delta {
			return nil, fmt.Errorf("DM target offset overflows bytes")
		}
		out = append(out, model.MappedExtent{
			Device:      seg.Device,
			OffsetBytes: seg.DeviceStartBytes + delta,
			LengthBytes: hi - cursor,
			Role:        role,
		})
		cursor = hi
		if cursor == end {
			break
		}
	}
	if cursor < end {
		return nil, fmt.Errorf("DM range [%d,%d) exceeds table end %d", offset, end, cursor)
	}
	return out, nil
}

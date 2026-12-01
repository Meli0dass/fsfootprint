// SPDX-License-Identifier: Apache-2.0
package raid10

import (
	"fmt"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// Map converts a logical MD RAID10 byte range using the near layout algorithm
// (far_copies == 1, far_offset == 0). The first healthy replica for each chunk
// inherits primary; remaining healthy replicas are marked RoleMirror.
func Map(info model.MDInfo, offset, length uint64, primary model.PhysicalRole) ([]model.MappedExtent, error) {
	if length == 0 {
		return nil, nil
	}
	if info.ChunkBytes == 0 || info.RaidDisks <= 0 {
		return nil, fmt.Errorf("RAID10 requires positive chunk size and raid_disks")
	}
	end := offset + length
	if end < offset {
		return nil, fmt.Errorf("RAID10 range overflow")
	}
	if info.Layout & ^0x1ffff != 0 {
		return nil, fmt.Errorf("unsupported RAID10 layout %d (only near layout is supported)", info.Layout)
	}
	nearCopies := info.Layout & 0xff
	farCopies := (info.Layout >> 8) & 0xff
	farOffset := (info.Layout >> 16) & 1
	if nearCopies < 1 || farCopies != 1 || farOffset != 0 || nearCopies > info.RaidDisks {
		return nil, fmt.Errorf("unsupported RAID10 layout %d (only near layout is supported)", info.Layout)
	}

	bySlot := make(map[int]model.MDMember, len(info.Members))
	for _, m := range info.Members {
		if m.Slot < 0 || m.Slot >= info.RaidDisks {
			continue
		}
		if !hasState(m.States, "in_sync") || hasState(m.States, "faulty") || hasState(m.States, "blocked") {
			continue
		}
		bySlot[m.Slot] = m
	}
	if len(bySlot) == 0 {
		return nil, fmt.Errorf("RAID10 has no in-sync members")
	}

	var out []model.MappedExtent
	for cursor := offset; cursor < end; {
		chunkIdx := cursor / info.ChunkBytes
		chunkOff := cursor % info.ChunkBytes
		part := end - cursor
		if rem := info.ChunkBytes - chunkOff; rem < part {
			part = rem
		}
		if chunkIdx > ^uint64(0)/uint64(nearCopies) {
			return nil, fmt.Errorf("RAID10 chunk index overflow")
		}
		baseSeq := chunkIdx * uint64(nearCopies)
		mappedReplicas := 0
		for c := 0; c < nearCopies; c++ {
			seq := baseSeq + uint64(c)
			slot := int(seq % uint64(info.RaidDisks))
			diskChunk := seq / uint64(info.RaidDisks)
			member, ok := bySlot[slot]
			if !ok {
				continue
			}
			if diskChunk > ^uint64(0)/info.ChunkBytes {
				return nil, fmt.Errorf("RAID10 member offset overflow")
			}
			relOff := diskChunk*info.ChunkBytes + chunkOff
			if relOff > member.DataSizeBytes || part > member.DataSizeBytes-relOff {
				return nil, fmt.Errorf("RAID10 range [%d,%d) exceeds member %s", offset, end, member.Device)
			}
			if member.DataOffsetBytes > ^uint64(0)-relOff {
				return nil, fmt.Errorf("RAID10 member physical offset overflow")
			}
			role := model.RoleMirror
			if mappedReplicas == 0 {
				role = primary
			}
			mappedReplicas++
			out = append(out, model.MappedExtent{
				Device:      member.Device,
				OffsetBytes: member.DataOffsetBytes + relOff,
				LengthBytes: part,
				Role:        role,
			})
		}
		if mappedReplicas == 0 {
			return nil, fmt.Errorf("RAID10 chunk %d has no in-sync replica", chunkIdx)
		}
		cursor += part
	}
	return out, nil
}

func hasState(states []string, want string) bool {
	for _, state := range states {
		if strings.TrimSpace(state) == want {
			return true
		}
	}
	return false
}

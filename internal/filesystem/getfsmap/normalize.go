// SPDX-License-Identifier: Apache-2.0
package getfsmap

import (
	"fmt"
	"sort"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func decodeDevT(dev uint32) model.DeviceID {
	maj := (dev >> 8) & 0xfff
	min := (dev & 0xff) | ((dev >> 12) & 0xfff00)
	return model.DeviceID(fmt.Sprintf("%d:%d", maj, min))
}

func kindRank(kind model.ExtentKind) int {
	switch kind {
	case model.ExtentData:
		return 3
	case model.ExtentMetadata:
		return 2
	default:
		return 1
	}
}

// normalizeExtents deduplicates overlapping physical intervals (e.g., XFS reflink
// shared blocks reported once per owner) and coalesces adjacent extents of the
// same device and kind. Output intervals on each device are strictly disjoint.
func normalizeExtents(extents []model.Extent) []model.Extent {
	filtered := make([]model.Extent, 0, len(extents))
	for _, e := range extents {
		if e.LengthBytes == 0 {
			continue
		}
		filtered = append(filtered, e)
	}
	if len(filtered) == 0 {
		return nil
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Device != filtered[j].Device {
			return filtered[i].Device < filtered[j].Device
		}
		if filtered[i].OffsetBytes != filtered[j].OffsetBytes {
			return filtered[i].OffsetBytes < filtered[j].OffsetBytes
		}
		if rankI, rankJ := kindRank(filtered[i].Kind), kindRank(filtered[j].Kind); rankI != rankJ {
			return rankI > rankJ
		}
		return filtered[i].LengthBytes > filtered[j].LengthBytes
	})

	out := make([]model.Extent, 0, len(filtered))
	for _, cur := range filtered {
		curEnd := cur.OffsetBytes + cur.LengthBytes
		if curEnd < cur.OffsetBytes {
			curEnd = ^uint64(0)
		}
		if len(out) == 0 {
			out = append(out, model.Extent{
				Device:      cur.Device,
				OffsetBytes: cur.OffsetBytes,
				LengthBytes: curEnd - cur.OffsetBytes,
				Kind:        cur.Kind,
				Owner:       cur.Owner,
			})
			continue
		}
		last := &out[len(out)-1]
		if last.Device != cur.Device {
			out = append(out, model.Extent{
				Device:      cur.Device,
				OffsetBytes: cur.OffsetBytes,
				LengthBytes: curEnd - cur.OffsetBytes,
				Kind:        cur.Kind,
				Owner:       cur.Owner,
			})
			continue
		}
		lastEnd := last.OffsetBytes + last.LengthBytes
		if curEnd <= lastEnd {
			if cur.OffsetBytes == last.OffsetBytes && curEnd == lastEnd && kindRank(cur.Kind) > kindRank(last.Kind) {
				last.Kind = cur.Kind
			}
			continue
		}
		if cur.OffsetBytes < lastEnd {
			cur.OffsetBytes = lastEnd
			cur.LengthBytes = curEnd - lastEnd
		}
		if lastEnd == cur.OffsetBytes && last.Kind == cur.Kind {
			last.LengthBytes += cur.LengthBytes
			continue
		}
		out = append(out, model.Extent{
			Device:      cur.Device,
			OffsetBytes: cur.OffsetBytes,
			LengthBytes: curEnd - cur.OffsetBytes,
			Kind:        cur.Kind,
			Owner:       cur.Owner,
		})
	}
	return out
}

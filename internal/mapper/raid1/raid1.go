// SPDX-License-Identifier: Apache-2.0
package raid1

import (
	"fmt"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func Map(info model.MDInfo, offset, length uint64, primary model.PhysicalRole) ([]model.MappedExtent, error) {
	if length == 0 {
		return nil, nil
	}
	end := offset + length
	if end < offset {
		return nil, fmt.Errorf("RAID1 range overflow")
	}
	var out []model.MappedExtent
	for _, member := range info.Members {
		if !hasState(member.States, "in_sync") || hasState(member.States, "faulty") || hasState(member.States, "blocked") {
			continue
		}
		if offset > member.DataSizeBytes || length > member.DataSizeBytes-offset {
			return nil, fmt.Errorf("RAID1 range [%d,%d) exceeds member %s", offset, end, member.Device)
		}
		role := model.RoleMirror
		if len(out) == 0 {
			role = primary
		}
		out = append(out, model.MappedExtent{
			Device:      member.Device,
			OffsetBytes: member.DataOffsetBytes + offset,
			LengthBytes: length,
			Role:        role,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("RAID1 has no in-sync members")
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

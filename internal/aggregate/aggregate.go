// SPDX-License-Identifier: Apache-2.0
package aggregate

import (
	"sort"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func Mapped(extents []model.MappedExtent) []model.DeviceUsage {
	byDevice := make(map[model.DeviceID]*model.DeviceUsage)
	for _, e := range extents {
		add(byDevice, e)
	}
	return result(byDevice)
}

// Accumulator lets the analyzer aggregate mapped extents without retaining the
// full expanded mapping in memory.
type Accumulator struct {
	byDevice map[model.DeviceID]*model.DeviceUsage
}

func NewAccumulator() *Accumulator {
	return &Accumulator{byDevice: make(map[model.DeviceID]*model.DeviceUsage)}
}

func (a *Accumulator) Add(e model.MappedExtent) {
	add(a.byDevice, e)
}

func (a *Accumulator) Result() []model.DeviceUsage {
	return result(a.byDevice)
}

func add(byDevice map[model.DeviceID]*model.DeviceUsage, e model.MappedExtent) {
	u := byDevice[e.Device]
	if u == nil {
		u = &model.DeviceUsage{Device: e.Device}
		byDevice[e.Device] = u
	}
	switch e.Role {
	case model.RoleData:
		u.DataBytes += e.LengthBytes
	case model.RoleMetadata:
		u.MetadataBytes += e.LengthBytes
	case model.RoleMirror:
		u.MirrorBytes += e.LengthBytes
	case model.RoleParity:
		u.ParityBytes += e.LengthBytes
	default:
		u.UnknownBytes += e.LengthBytes
	}
	u.TotalBytes += e.LengthBytes
	u.UsedBytes = u.TotalBytes
}

func result(byDevice map[model.DeviceID]*model.DeviceUsage) []model.DeviceUsage {
	result := make([]model.DeviceUsage, 0, len(byDevice))
	for _, u := range byDevice {
		result = append(result, *u)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Device < result[j].Device })
	return result
}

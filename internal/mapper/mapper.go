// SPDX-License-Identifier: Apache-2.0
package mapper

import (
	"context"
	"fmt"

	"github.com/Meli0dass/fsfootprint/internal/mapper/dm"
	"github.com/Meli0dass/fsfootprint/internal/mapper/raid0"
	"github.com/Meli0dass/fsfootprint/internal/mapper/raid1"
	"github.com/Meli0dass/fsfootprint/internal/mapper/raid10"
	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

// EdgeObserver receives each directed parent->child mapping hop with its
// physical byte length and propagated role during recursive resolution.
type EdgeObserver func(from, to model.DeviceID, lengthBytes uint64, role model.PhysicalRole)

type Resolver struct {
	MaxDepth int
}

func (r Resolver) Resolve(ctx context.Context, topo *topology.Topology, req model.MapRequest) ([]model.MappedExtent, error) {
	return r.ResolveWithObserver(ctx, topo, req, nil)
}

func (r Resolver) ResolveWithObserver(ctx context.Context, topo *topology.Topology, req model.MapRequest, observe EdgeObserver) ([]model.MappedExtent, error) {
	if topo == nil {
		return nil, fmt.Errorf("nil block topology")
	}
	maxDepth := r.MaxDepth
	if maxDepth == 0 {
		maxDepth = 32
	}
	return r.resolve(ctx, topo, req, 0, map[model.DeviceID]bool{}, maxDepth, observe)
}

func (r Resolver) resolve(ctx context.Context, topo *topology.Topology, req model.MapRequest, depth int, stack map[model.DeviceID]bool, maxDepth int, observe EdgeObserver) ([]model.MappedExtent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if depth > maxDepth {
		return nil, fmt.Errorf("block topology recursion exceeds %d levels", maxDepth)
	}
	if stack[req.Device] {
		return nil, fmt.Errorf("block topology cycle at %s", req.Device)
	}
	dev, ok := topo.Device(req.Device)
	if !ok {
		return nil, fmt.Errorf("device %s is missing from topology", req.Device)
	}
	if dev.Type == model.DeviceRaw {
		return []model.MappedExtent{{Device: req.Device, OffsetBytes: req.OffsetBytes, LengthBytes: req.LengthBytes, Role: req.Role}}, nil
	}
	stack[req.Device] = true
	defer delete(stack, req.Device)

	var children []model.MappedExtent
	switch {
	case dev.Type == model.DeviceMD && dev.MD != nil && dev.MD.Level == "raid0":
		geometry, err := raid0Geometry(*dev.MD)
		if err != nil {
			return nil, err
		}
		children, err = geometry.MapWithRole(req.OffsetBytes, req.LengthBytes, req.Role)
		if err != nil {
			return nil, err
		}
	case dev.Type == model.DeviceMD && dev.MD != nil && dev.MD.Level == "raid1":
		var err error
		children, err = raid1.Map(*dev.MD, req.OffsetBytes, req.LengthBytes, req.Role)
		if err != nil {
			return nil, err
		}
	case dev.Type == model.DeviceMD && dev.MD != nil && dev.MD.Level == "raid10":
		var err error
		children, err = raid10.Map(*dev.MD, req.OffsetBytes, req.LengthBytes, req.Role)
		if err != nil {
			return nil, err
		}
	case dev.Type == model.DeviceDM && dev.DM != nil:
		var err error
		children, err = dm.Map(*dev.DM, req.OffsetBytes, req.LengthBytes, req.Role)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported block mapper for %s (%s)", dev.Name, dev.Type)
	}

	var result []model.MappedExtent
	for _, child := range children {
		role := child.Role
		if req.Role == model.RoleMirror || req.Role == model.RoleParity {
			role = req.Role
		}
		if observe != nil && child.LengthBytes > 0 {
			observe(req.Device, child.Device, child.LengthBytes, role)
		}
		resolved, err := r.resolve(ctx, topo, model.MapRequest{Device: child.Device, OffsetBytes: child.OffsetBytes, LengthBytes: child.LengthBytes, Role: role}, depth+1, stack, maxDepth, observe)
		if err != nil {
			return nil, err
		}
		result = append(result, resolved...)
	}
	return coalesce(result), nil
}

func raid0Geometry(info model.MDInfo) (raid0.Geometry, error) {
	layout := raid0.Layout(info.Layout)
	// Linux MD sysfs reports layout 0 or -1 for single-zone (equal-size) RAID0.
	if layout == 0 || layout == -1 {
		layout = raid0.LayoutOriginal
	}
	if info.ChunkBytes == 0 {
		return raid0.Geometry{}, fmt.Errorf("RAID0 has no chunk size")
	}
	members := make([]raid0.Member, 0, len(info.Members))
	for _, member := range info.Members {
		if !hasState(member.States, "in_sync") || hasState(member.States, "faulty") {
			return raid0.Geometry{}, fmt.Errorf("RAID0 member %s is not in sync", member.Device)
		}
		members = append(members, raid0.Member{Device: member.Device, Slot: member.Slot, DataOffsetBytes: member.DataOffsetBytes, DataSizeBytes: member.DataSizeBytes})
	}
	return raid0.Geometry{ChunkBytes: info.ChunkBytes, Layout: layout, Members: members}, nil
}

func hasState(states []string, want string) bool {
	for _, state := range states {
		if state == want {
			return true
		}
	}
	return false
}

func coalesce(extents []model.MappedExtent) []model.MappedExtent {
	if len(extents) < 2 {
		return extents
	}
	out := make([]model.MappedExtent, 0, len(extents))
	for _, current := range extents {
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.Device == current.Device && last.Role == current.Role && last.OffsetBytes+last.LengthBytes == current.OffsetBytes {
				last.LengthBytes += current.LengthBytes
				continue
			}
		}
		out = append(out, current)
	}
	return out
}

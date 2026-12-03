// SPDX-License-Identifier: Apache-2.0
package aggregate

import (
	"sort"

	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

type edgeKey struct {
	from model.DeviceID
	to   model.DeviceID
}

// EdgeAccumulator aggregates per-hop byte usage across directed parent->child
// topology edges while keeping zero-byte structural edges visible.
type EdgeAccumulator struct {
	byEdge map[edgeKey]*model.TopologyEdge
}

// NewEdgeAccumulator constructs an empty EdgeAccumulator.
func NewEdgeAccumulator() *EdgeAccumulator {
	return &EdgeAccumulator{byEdge: make(map[edgeKey]*model.TopologyEdge)}
}

// Add records lengthBytes with the given role along directed edge from -> to.
func (a *EdgeAccumulator) Add(from, to model.DeviceID, lengthBytes uint64, role model.PhysicalRole) {
	if lengthBytes == 0 {
		return
	}
	e := a.ensureEdge(from, to)
	switch role {
	case model.RoleData:
		e.DataBytes += lengthBytes
	case model.RoleMetadata:
		e.MetadataBytes += lengthBytes
	case model.RoleMirror:
		e.MirrorBytes += lengthBytes
	case model.RoleParity:
		e.ParityBytes += lengthBytes
	default:
		e.UnknownBytes += lengthBytes
	}
	e.UsedBytes += lengthBytes
}

// EnsureTopology adds zero-byte structural edges for every parent->child link
// present in topo so unallocated physical volumes and members appear in output.
func (a *EdgeAccumulator) EnsureTopology(topo *topology.Topology) {
	if topo == nil {
		return
	}
	for _, dev := range topo.Devices {
		for _, child := range dev.Children {
			a.ensureEdge(dev.ID, child)
		}
	}
}

// Result returns all recorded edges sorted deterministically by (From, To).
func (a *EdgeAccumulator) Result() []model.TopologyEdge {
	out := make([]model.TopologyEdge, 0, len(a.byEdge))
	for _, e := range a.byEdge {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

func (a *EdgeAccumulator) ensureEdge(from, to model.DeviceID) *model.TopologyEdge {
	key := edgeKey{from: from, to: to}
	e := a.byEdge[key]
	if e == nil {
		e = &model.TopologyEdge{From: from, To: to}
		a.byEdge[key] = e
	}
	return e
}

// SPDX-License-Identifier: Apache-2.0
package aggregate

import (
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

func TestEdgeAccumulatorAggregationAndEnsureTopology(t *testing.T) {
	acc := NewEdgeAccumulator()
	acc.Add("253:0", "9:1", 4096, model.RoleData)
	acc.Add("253:0", "9:1", 1024, model.RoleMetadata)
	acc.Add("9:1", "8:16", 5120, model.RoleMirror)
	acc.Add("9:1", "8:0", 4096, model.RoleData)
	acc.Add("9:1", "8:0", 1024, model.RoleMetadata)
	acc.Add("9:1", "8:0", 0, model.RoleMirror) // zero length ignored by Add

	topo := &topology.Topology{
		Root: "253:0",
		Devices: map[model.DeviceID]model.BlockDevice{
			"253:0": {ID: "253:0", Children: []model.DeviceID{"9:1", "8:32"}},
			"9:1":   {ID: "9:1", Children: []model.DeviceID{"8:0", "8:16"}},
			"8:0":   {ID: "8:0"},
			"8:16":  {ID: "8:16"},
			"8:32":  {ID: "8:32"},
		},
	}
	acc.EnsureTopology(nil)
	acc.EnsureTopology(topo)

	got := acc.Result()
	if len(got) != 4 {
		t.Fatalf("expected 4 sorted edges including zero-byte 253:0->8:32, got %#v", got)
	}
	wantOrder := [][2]model.DeviceID{
		{"253:0", "8:32"},
		{"253:0", "9:1"},
		{"9:1", "8:0"},
		{"9:1", "8:16"},
	}
	for i, w := range wantOrder {
		if got[i].From != w[0] || got[i].To != w[1] {
			t.Fatalf("edge[%d] = %s->%s, want %s->%s", i, got[i].From, got[i].To, w[0], w[1])
		}
	}
	idle := got[0]
	if idle.UsedBytes != 0 || idle.DataBytes != 0 || idle.MirrorBytes != 0 {
		t.Fatalf("expected 0-byte idle edge, got %#v", idle)
	}
	dmToMD := got[1]
	if dmToMD.UsedBytes != 5120 || dmToMD.DataBytes != 4096 || dmToMD.MetadataBytes != 1024 {
		t.Fatalf("unexpected 253:0->9:1 edge: %#v", dmToMD)
	}
	mirror := got[3]
	if mirror.UsedBytes != 5120 || mirror.MirrorBytes != 5120 {
		t.Fatalf("unexpected mirror edge: %#v", mirror)
	}
}

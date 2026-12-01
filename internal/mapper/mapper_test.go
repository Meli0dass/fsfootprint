// SPDX-License-Identifier: Apache-2.0
package mapper

import (
	"context"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

func TestResolveRAID0LayoutMinusOne(t *testing.T) {
	topo := &topology.Topology{
		Root: "9:220",
		Devices: map[model.DeviceID]model.BlockDevice{
			"9:220": {
				ID: "9:220", Name: "md220", Type: model.DeviceMD,
				Children: []model.DeviceID{"7:0", "7:1"},
				MD: &model.MDInfo{
					Level:      "raid0",
					Layout:     -1,
					ChunkBytes: 512 * 1024,
					RaidDisks:  2,
					Members: []model.MDMember{
						{Device: "7:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 32 << 20},
						{Device: "7:1", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 32 << 20},
					},
				},
			},
			"7:0": {ID: "7:0", Name: "loop0", Type: model.DeviceRaw},
			"7:1": {ID: "7:1", Name: "loop1", Type: model.DeviceRaw},
		},
	}
	got, err := (Resolver{}).Resolve(context.Background(), topo, model.MapRequest{
		Device:      "9:220",
		OffsetBytes: 0,
		LengthBytes: 1 << 20,
		Role:        model.RoleData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Device != "7:0" || got[1].Device != "7:1" {
		t.Fatalf("unexpected mapped extents: %#v", got)
	}
}

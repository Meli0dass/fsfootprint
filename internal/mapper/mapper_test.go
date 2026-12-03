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

type edgeObs struct {
	from, to model.DeviceID
	length   uint64
	role     model.PhysicalRole
}

func TestResolveWithObserverStackedDMOverRAID1(t *testing.T) {
	topo := &topology.Topology{
		Root: "253:0",
		Devices: map[model.DeviceID]model.BlockDevice{
			"253:0": {
				ID: "253:0", Name: "dm-0", Type: model.DeviceDM, Children: []model.DeviceID{"9:1"},
				DM: &model.DMInfo{
					Name: "vg-lv",
					Segments: []model.DMSegment{
						{StartBytes: 0, LengthBytes: 1 << 20, Target: "linear", Device: "9:1", DeviceStartBytes: 0},
					},
				},
			},
			"9:1": {
				ID: "9:1", Name: "md1", Type: model.DeviceMD, Children: []model.DeviceID{"8:0", "8:16"},
				MD: &model.MDInfo{
					Level: "raid1",
					Members: []model.MDMember{
						{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
			"8:0":  {ID: "8:0", Name: "sda", Type: model.DeviceRaw},
			"8:16": {ID: "8:16", Name: "sdb", Type: model.DeviceRaw},
		},
	}

	var gotEdges []edgeObs
	_, err := (Resolver{}).ResolveWithObserver(context.Background(), topo, model.MapRequest{
		Device: "253:0", OffsetBytes: 0, LengthBytes: 8192, Role: model.RoleMetadata,
	}, func(from, to model.DeviceID, length uint64, role model.PhysicalRole) {
		gotEdges = append(gotEdges, edgeObs{from: from, to: to, length: length, role: role})
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []edgeObs{
		{from: "253:0", to: "9:1", length: 8192, role: model.RoleMetadata},
		{from: "9:1", to: "8:0", length: 8192, role: model.RoleMetadata},
		{from: "9:1", to: "8:16", length: 8192, role: model.RoleMirror},
	}
	if len(gotEdges) != len(want) {
		t.Fatalf("got %d edges (%#v), want %d (%#v)", len(gotEdges), gotEdges, len(want), want)
	}
	for i := range want {
		if gotEdges[i] != want[i] {
			t.Fatalf("edge[%d] = %#v, want %#v", i, gotEdges[i], want[i])
		}
	}
}

func TestResolveWithObserverRAID10ThreeDiskMixed(t *testing.T) {
	topo := &topology.Topology{
		Root: "9:10",
		Devices: map[model.DeviceID]model.BlockDevice{
			"9:10": {
				ID: "9:10", Name: "md10", Type: model.DeviceMD, Children: []model.DeviceID{"8:0", "8:16", "8:32"},
				MD: &model.MDInfo{
					Level: "raid10", Layout: 2 | (1 << 8), ChunkBytes: 4096, RaidDisks: 3,
					Members: []model.MDMember{
						{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:32", Slot: 2, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
			"8:0":  {ID: "8:0", Name: "sda", Type: model.DeviceRaw},
			"8:16": {ID: "8:16", Name: "sdb", Type: model.DeviceRaw},
			"8:32": {ID: "8:32", Name: "sdc", Type: model.DeviceRaw},
		},
	}

	byToRole := make(map[model.DeviceID]map[model.PhysicalRole]uint64)
	_, err := (Resolver{}).ResolveWithObserver(context.Background(), topo, model.MapRequest{
		Device: "9:10", OffsetBytes: 0, LengthBytes: 12288, Role: model.RoleData,
	}, func(from, to model.DeviceID, length uint64, role model.PhysicalRole) {
		if from != "9:10" {
			t.Fatalf("unexpected source %s", from)
		}
		if byToRole[to] == nil {
			byToRole[to] = make(map[model.PhysicalRole]uint64)
		}
		byToRole[to][role] += length
	})
	if err != nil {
		t.Fatal(err)
	}
	// 3 chunks (12288 B) on 3-disk RAID10 n2:
	// chunk0 -> slot0(data), slot1(mirror)
	// chunk1 -> slot2(data), slot0(mirror)
	// chunk2 -> slot1(data), slot2(mirror)
	for _, id := range []model.DeviceID{"8:0", "8:16", "8:32"} {
		if byToRole[id][model.RoleData] != 4096 || byToRole[id][model.RoleMirror] != 4096 {
			t.Fatalf("disk %s expected 4096 data + 4096 mirror, got %#v", id, byToRole[id])
		}
	}
}

func TestResolveWithObserverNestedRAID1OverRAID0MirrorPropagation(t *testing.T) {
	topo := &topology.Topology{
		Root: "9:1",
		Devices: map[model.DeviceID]model.BlockDevice{
			"9:1": {
				ID: "9:1", Name: "md1", Type: model.DeviceMD, Children: []model.DeviceID{"9:10", "9:20"},
				MD: &model.MDInfo{
					Level: "raid1",
					Members: []model.MDMember{
						{Device: "9:10", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "9:20", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
			"9:10": {
				ID: "9:10", Name: "md10", Type: model.DeviceMD, Children: []model.DeviceID{"8:0", "8:16"},
				MD: &model.MDInfo{
					Level: "raid0", ChunkBytes: 4096, RaidDisks: 2,
					Members: []model.MDMember{
						{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
			"9:20": {
				ID: "9:20", Name: "md20", Type: model.DeviceMD, Children: []model.DeviceID{"8:32", "8:48"},
				MD: &model.MDInfo{
					Level: "raid0", ChunkBytes: 4096, RaidDisks: 2,
					Members: []model.MDMember{
						{Device: "8:32", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:48", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
			"8:0":  {ID: "8:0", Name: "sda", Type: model.DeviceRaw},
			"8:16": {ID: "8:16", Name: "sdb", Type: model.DeviceRaw},
			"8:32": {ID: "8:32", Name: "sdc", Type: model.DeviceRaw},
			"8:48": {ID: "8:48", Name: "sdd", Type: model.DeviceRaw},
		},
	}

	got := make(map[[2]model.DeviceID]map[model.PhysicalRole]uint64)
	_, err := (Resolver{}).ResolveWithObserver(context.Background(), topo, model.MapRequest{
		Device: "9:1", OffsetBytes: 0, LengthBytes: 8192, Role: model.RoleData,
	}, func(from, to model.DeviceID, length uint64, role model.PhysicalRole) {
		k := [2]model.DeviceID{from, to}
		if got[k] == nil {
			got[k] = make(map[model.PhysicalRole]uint64)
		}
		got[k][role] += length
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[[2]model.DeviceID{"9:20", "8:32"}][model.RoleMirror] != 4096 || got[[2]model.DeviceID{"9:20", "8:48"}][model.RoleMirror] != 4096 {
		t.Fatalf("mirror role did not propagate into nested RAID0 legs: %#v", got)
	}
	if got[[2]model.DeviceID{"9:10", "8:0"}][model.RoleData] != 4096 || got[[2]model.DeviceID{"9:10", "8:16"}][model.RoleData] != 4096 {
		t.Fatalf("primary role did not propagate into primary RAID0 legs: %#v", got)
	}
}

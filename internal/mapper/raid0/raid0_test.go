package raid0

import (
	"github.com/Meli0dass/fsfootprint/internal/model"
	"testing"
)

func TestUnequalCapacityZones(t *testing.T) {
	g := Geometry{ChunkBytes: 4, Members: []Member{
		{Device: "sda", DataSizeBytes: 8}, {Device: "sdb", DataSizeBytes: 16}, {Device: "sdc", DataSizeBytes: 24},
	}}
	got, err := g.Map(0, 24)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.DeviceID{"sda", "sdb", "sdc", "sda", "sdb", "sdc"}
	if len(got) != len(want) {
		t.Fatalf("got %d extents, want %d", len(got), len(want))
	}
	for i, e := range got {
		if e.Device != want[i] {
			t.Errorf("extent %d on %s, want %s", i, e.Device, want[i])
		}
	}
}

func TestRangeCrossesChunk(t *testing.T) {
	g := Geometry{ChunkBytes: 4, Members: []Member{{Device: "a", DataSizeBytes: 32}, {Device: "b", DataSizeBytes: 32}}}
	got, err := g.Map(2, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d extents, want 3", len(got))
	}
	if got[0].LengthBytes != 2 || got[1].LengthBytes != 4 {
		t.Fatalf("unexpected split: %#v", got)
	}
}

func TestOriginalLayoutRotatesAfterZoneBoundary(t *testing.T) {
	g := Geometry{ChunkBytes: 4, Layout: LayoutOriginal, Members: []Member{
		{Device: "a", DataSizeBytes: 8}, {Device: "b", DataSizeBytes: 16}, {Device: "c", DataSizeBytes: 24},
	}}
	got, err := g.Map(24, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Device != "b" || got[1].Device != "c" {
		t.Fatalf("unexpected original-layout mapping: %#v", got)
	}
}

func TestMapWithRole(t *testing.T) {
	g := Geometry{ChunkBytes: 4, Members: []Member{{Device: "a", DataSizeBytes: 16}}}
	got, err := g.MapWithRole(0, 4, model.RoleMetadata)
	if err != nil || len(got) != 1 || got[0].Role != model.RoleMetadata {
		t.Fatalf("unexpected role mapping: %#v, %v", got, err)
	}
}

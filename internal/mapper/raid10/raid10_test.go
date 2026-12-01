// SPDX-License-Identifier: Apache-2.0
package raid10

import (
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func makeMembers(count int, size uint64) []model.MDMember {
	members := make([]model.MDMember, 0, count)
	for i := 0; i < count; i++ {
		members = append(members, model.MDMember{
			Device:          model.DeviceID("8:" + string(rune('0'+i))),
			Slot:            i,
			States:          []string{"in_sync"},
			DataOffsetBytes: 1024,
			DataSizeBytes:   size,
		})
	}
	return members
}

func TestMapNear4DisksN2(t *testing.T) {
	info := model.MDInfo{
		Level:      "raid10",
		Layout:     (1 << 8) | 2, // 258 = n2
		ChunkBytes: 4096,
		RaidDisks:  4,
		Members:    makeMembers(4, 1<<20),
	}
	// Chunk 0 -> slots 0, 1; Chunk 1 -> slots 2, 3.
	got, err := Map(info, 2048, 4096, model.RoleData)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d extents, want 4: %#v", len(got), got)
	}
	// First chunk half [2048, 4096) on slots 0, 1.
	if got[0].Device != "8:0" || got[0].OffsetBytes != 1024+2048 || got[0].LengthBytes != 2048 || got[0].Role != model.RoleData {
		t.Fatalf("unexpected got[0]: %#v", got[0])
	}
	if got[1].Device != "8:1" || got[1].OffsetBytes != 1024+2048 || got[1].LengthBytes != 2048 || got[1].Role != model.RoleMirror {
		t.Fatalf("unexpected got[1]: %#v", got[1])
	}
	// Second chunk half [4096, 6144) on slots 2, 3 at diskChunk=0.
	if got[2].Device != "8:2" || got[2].OffsetBytes != 1024 || got[2].LengthBytes != 2048 || got[2].Role != model.RoleData {
		t.Fatalf("unexpected got[2]: %#v", got[2])
	}
	if got[3].Device != "8:3" || got[3].OffsetBytes != 1024 || got[3].LengthBytes != 2048 || got[3].Role != model.RoleMirror {
		t.Fatalf("unexpected got[3]: %#v", got[3])
	}
}

func TestMapNearOdd3DisksN2(t *testing.T) {
	info := model.MDInfo{
		Level:      "raid10",
		Layout:     258,
		ChunkBytes: 4096,
		RaidDisks:  3,
		Members:    makeMembers(3, 1<<20),
	}
	// Chunk 0 -> seq 0,1 => slot 0 (dc 0), slot 1 (dc 0).
	// Chunk 1 -> seq 2,3 => slot 2 (dc 0), slot 0 (dc 1).
	got, err := Map(info, 4096, 4096, model.RoleData)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d extents, want 2: %#v", len(got), got)
	}
	if got[0].Device != "8:2" || got[0].OffsetBytes != 1024 {
		t.Fatalf("unexpected got[0]: %#v", got[0])
	}
	if got[1].Device != "8:0" || got[1].OffsetBytes != 1024+4096 || got[1].Role != model.RoleMirror {
		t.Fatalf("unexpected got[1]: %#v", got[1])
	}
}

func TestMapNear4DisksN3AndDegraded(t *testing.T) {
	members := makeMembers(4, 1<<20)
	members[0].States = []string{"faulty"}
	info := model.MDInfo{
		Level:      "raid10",
		Layout:     (1 << 8) | 3, // 259 = n3
		ChunkBytes: 4096,
		RaidDisks:  4,
		Members:    members,
	}
	got, err := Map(info, 0, 4096, model.RoleMetadata)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d extents, want 2: %#v", len(got), got)
	}
	if got[0].Device != "8:1" || got[0].Role != model.RoleMetadata {
		t.Fatalf("expected slot 1 promoted to primary RoleMetadata, got %#v", got[0])
	}
	if got[1].Device != "8:2" || got[1].Role != model.RoleMirror {
		t.Fatalf("expected slot 2 RoleMirror, got %#v", got[1])
	}
}

func TestMapRejectsFarAndOffsetLayouts(t *testing.T) {
	base := model.MDInfo{
		Level:      "raid10",
		ChunkBytes: 4096,
		RaidDisks:  4,
		Members:    makeMembers(4, 1<<20),
	}
	for _, layout := range []int{(2 << 8) | 1, (1 << 16) | (2 << 8) | 1, 0} {
		info := base
		info.Layout = layout
		if _, err := Map(info, 0, 4096, model.RoleData); err == nil {
			t.Fatalf("expected layout %d to be rejected", layout)
		}
	}
}

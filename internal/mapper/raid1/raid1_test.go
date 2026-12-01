package raid1

import (
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestMapHealthyMembers(t *testing.T) {
	info := model.MDInfo{Members: []model.MDMember{
		{Device: "8:1", Slot: 0, States: []string{"in_sync"}, DataOffsetBytes: 1024, DataSizeBytes: 20000},
		{Device: "8:2", Slot: 1, States: []string{"in_sync"}, DataOffsetBytes: 2048, DataSizeBytes: 20000},
	}}
	got, err := Map(info, 4096, 8192, model.RoleData)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %#v, %v", got, err)
	}
	if got[0].OffsetBytes != 5120 || got[1].OffsetBytes != 6144 {
		t.Fatalf("unexpected offsets: %#v", got)
	}
	if got[0].Role != model.RoleData || got[1].Role != model.RoleMirror {
		t.Fatalf("unexpected roles: %#v", got)
	}
}

func TestMapSkipsFaultyMember(t *testing.T) {
	info := model.MDInfo{Members: []model.MDMember{
		{Device: "8:1", Slot: 0, States: []string{"faulty"}, DataSizeBytes: 10000},
		{Device: "8:2", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 10000},
	}}
	got, err := Map(info, 0, 1, model.RoleData)
	if err != nil || len(got) != 1 || got[0].Device != "8:2" {
		t.Fatalf("got %#v, %v", got, err)
	}
}

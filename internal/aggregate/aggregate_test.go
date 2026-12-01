package aggregate

import (
	"github.com/Meli0dass/fsfootprint/internal/model"
	"testing"
)

func TestMapped(t *testing.T) {
	got := Mapped([]model.MappedExtent{{Device: "sda", LengthBytes: 4, Role: model.RoleData}, {Device: "sda", LengthBytes: 2, Role: model.RoleMetadata}})
	if len(got) != 1 || got[0].DataBytes != 4 || got[0].MetadataBytes != 2 || got[0].TotalBytes != 6 {
		t.Fatalf("unexpected usage: %#v", got)
	}
}

// SPDX-License-Identifier: Apache-2.0
package dm

import (
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestMapSingleLinearSegment(t *testing.T) {
	info := model.DMInfo{
		Name: "cclinux-data",
		Segments: []model.DMSegment{
			{StartBytes: 0, LengthBytes: 1024 * 1024, Target: "linear", Device: "8:8", DeviceStartBytes: 2048 * 512},
		},
	}
	got, err := Map(info, 4096, 8192, model.RoleData)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Device != "8:8" || got[0].OffsetBytes != 2048*512+4096 || got[0].LengthBytes != 8192 || got[0].Role != model.RoleData {
		t.Fatalf("unexpected mapping: %#v", got)
	}
}

func TestMapMultiSegmentAcrossPVs(t *testing.T) {
	info := model.DMInfo{
		Name: "vg-lv",
		Segments: []model.DMSegment{
			{StartBytes: 1000, LengthBytes: 2000, Target: "linear", Device: "8:32", DeviceStartBytes: 8192},
			{StartBytes: 0, LengthBytes: 1000, Target: "linear", Device: "8:16", DeviceStartBytes: 4096},
		},
	}
	got, err := Map(info, 600, 1000, model.RoleMetadata)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d extents, want 2: %#v", len(got), got)
	}
	if got[0].Device != "8:16" || got[0].OffsetBytes != 4696 || got[0].LengthBytes != 400 || got[0].Role != model.RoleMetadata {
		t.Fatalf("unexpected first extent: %#v", got[0])
	}
	if got[1].Device != "8:32" || got[1].OffsetBytes != 8192 || got[1].LengthBytes != 600 || got[1].Role != model.RoleMetadata {
		t.Fatalf("unexpected second extent: %#v", got[1])
	}
}

func TestMapRejectsNonLinearAndHoles(t *testing.T) {
	cryptInfo := model.DMInfo{
		Name:     "secret",
		Segments: []model.DMSegment{{StartBytes: 0, LengthBytes: 4096, Target: "crypt"}},
	}
	if _, err := Map(cryptInfo, 0, 512, model.RoleData); err == nil || !strings.Contains(err.Error(), "crypt") {
		t.Fatalf("expected unsupported crypt error, got %v", err)
	}

	holeInfo := model.DMInfo{
		Name: "hole",
		Segments: []model.DMSegment{
			{StartBytes: 0, LengthBytes: 512, Target: "linear", Device: "8:1"},
			{StartBytes: 1024, LengthBytes: 512, Target: "linear", Device: "8:2"},
		},
	}
	if _, err := Map(holeInfo, 0, 1200, model.RoleData); err == nil {
		t.Fatal("expected error on unmapped hole")
	}
	if _, err := Map(holeInfo, 1024, 1024, model.RoleData); err == nil {
		t.Fatal("expected error when exceeding table end")
	}
}

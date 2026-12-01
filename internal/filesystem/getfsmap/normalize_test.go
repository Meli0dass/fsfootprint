// SPDX-License-Identifier: Apache-2.0
package getfsmap

import (
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestDecodeDevT(t *testing.T) {
	if got := decodeDevT((8 << 8) | 2); got != "8:2" {
		t.Fatalf("got %q, want 8:2", got)
	}
	// Large minor > 255: major=259, minor=300 (0x12c -> low 0x2c, high 0x100 << 12)
	dev := uint32((0x2c) | (259 << 8) | (0x1 << 20))
	if got := decodeDevT(dev); got != "259:300" {
		t.Fatalf("got %q, want 259:300", got)
	}
}

func TestNormalizeExtentsDeduplicatesReflinkAndCoalesces(t *testing.T) {
	in := []model.Extent{
		{Device: "/mnt", OffsetBytes: 4096, LengthBytes: 8192, Kind: model.ExtentData, Owner: "101"},
		{Device: "/mnt", OffsetBytes: 4096, LengthBytes: 8192, Kind: model.ExtentData, Owner: "102"}, // exact reflink duplicate
		{Device: "/mnt", OffsetBytes: 8192, LengthBytes: 8192, Kind: model.ExtentData, Owner: "103"}, // partial overlap -> [12288,16384)
		{Device: "/mnt", OffsetBytes: 16384, LengthBytes: 4096, Kind: model.ExtentMetadata, Owner: "3"},
		{Device: "/mnt", OffsetBytes: 20480, LengthBytes: 4096, Kind: model.ExtentMetadata, Owner: "3"},
		{Device: "/mnt", OffsetBytes: 0, LengthBytes: 0, Kind: model.ExtentUnknown},
	}
	got := normalizeExtents(in)
	if len(got) != 2 {
		t.Fatalf("got %d extents, want 2: %#v", len(got), got)
	}
	if got[0].OffsetBytes != 4096 || got[0].LengthBytes != 12288 || got[0].Kind != model.ExtentData {
		t.Fatalf("unexpected data extent: %#v", got[0])
	}
	if got[1].OffsetBytes != 16384 || got[1].LengthBytes != 8192 || got[1].Kind != model.ExtentMetadata {
		t.Fatalf("unexpected metadata extent: %#v", got[1])
	}
}

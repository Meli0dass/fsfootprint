// SPDX-License-Identifier: Apache-2.0
package analyzer

import (
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestAlignUsageMatchesFilesystemUsed(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "sda", DataBytes: 60, TotalBytes: 60},
		{Device: "sdb", DataBytes: 40, TotalBytes: 40},
	}
	got, err := alignUsage(usage, 100, 80)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UsedBytes+got[1].UsedBytes != 80 {
		t.Fatalf("aligned usage does not match filesystem usage: %#v", got)
	}
	if got[0].UsedBytes != 48 || got[1].UsedBytes != 32 {
		t.Fatalf("unexpected proportional usage: %#v", got)
	}
	if got[0].RawUsedBytes != 60 || got[1].RawUsedBytes != 40 {
		t.Fatalf("expected RawUsedBytes preserved (60, 40), got: %#v", got)
	}
}

func TestAlignUsagePreservesMirrorFootprint(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "sda", DataBytes: 100, TotalBytes: 100},
		{Device: "sdb", MirrorBytes: 100, TotalBytes: 100},
	}
	got, err := alignUsage(usage, 100, 80)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UsedBytes != 80 || got[1].UsedBytes != 80 {
		t.Fatalf("unexpected RAID1 aligned usage: %#v", got)
	}
}

func TestAlignUsageScalesUpForReservedSpace(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "sda", DataBytes: 60, TotalBytes: 60},
		{Device: "sdb", DataBytes: 40, TotalBytes: 40},
	}
	got, err := alignUsage(usage, 100, 125)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UsedBytes+got[1].UsedBytes != 125 {
		t.Fatalf("aligned usage does not match filesystem usage: %#v", got)
	}
	if got[0].UsedBytes != 75 || got[1].UsedBytes != 50 {
		t.Fatalf("unexpected proportional scaled-up usage: %#v", got)
	}
}

func TestAlignUsageScalesUpMirror(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "sda", DataBytes: 100, TotalBytes: 100},
		{Device: "sdb", MirrorBytes: 100, TotalBytes: 100},
	}
	got, err := alignUsage(usage, 100, 130)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UsedBytes != 130 || got[1].UsedBytes != 130 {
		t.Fatalf("unexpected RAID1 scaled-up usage: %#v", got)
	}
}

func TestAlignUsageScaleUpRemainder(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "a", DataBytes: 1, TotalBytes: 1},
		{Device: "b", DataBytes: 1, TotalBytes: 1},
		{Device: "c", DataBytes: 1, TotalBytes: 1},
	}
	got, err := alignUsage(usage, 3, 4)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UsedBytes+got[1].UsedBytes+got[2].UsedBytes != 4 {
		t.Fatalf("aligned usage sum does not match 4: %#v", got)
	}
	if got[0].UsedBytes != 2 {
		t.Fatalf("expected remainder assigned to first device, got: %#v", got)
	}
	if got[0].RawUsedBytes != 1 || got[1].RawUsedBytes != 1 || got[2].RawUsedBytes != 1 {
		t.Fatalf("expected RawUsedBytes=1 on all devices, got: %#v", got)
	}
}

func TestAlignUsageUnscaledPreservesRawUsedBytes(t *testing.T) {
	usage := []model.DeviceUsage{
		{Device: "sda", DataBytes: 4096, TotalBytes: 4096},
		{Device: "sdb", MirrorBytes: 4096, TotalBytes: 4096},
	}
	got, err := alignUsage(usage, 4096, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].RawUsedBytes != 4096 || got[1].RawUsedBytes != 4096 {
		t.Fatalf("expected RawUsedBytes=4096 in unscaled path, got: %#v", got)
	}
	// Verify returned slice is independent from input slice.
	got[0].RawUsedBytes = 999
	if usage[0].RawUsedBytes != 0 {
		t.Fatalf("expected input slice not mutated: %#v", usage)
	}
}

func TestAlignUsageZeroScanned(t *testing.T) {
	got, err := alignUsage(nil, 0, 0)
	if err != nil || len(got) != 0 {
		t.Fatalf("unexpected result for zero scanned/used: %#v, %v", got, err)
	}
	if _, err := alignUsage(nil, 0, 4096); err == nil {
		t.Fatal("expected error when scanned=0 and filesystemUsed>0")
	}
}

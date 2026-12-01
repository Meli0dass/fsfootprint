// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestJSONContractIncrementalExtension(t *testing.T) {
	result := model.AnalysisResult{
		SchemaVersion:         1,
		Mountpoint:            "/data",
		FilesystemUsedBytes:   16384,
		ScannedAllocatedBytes: 16384,
		AccountingMode:        "unscaled",
		Filesystem:            model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/cclinux-data", Device: "253:0"},
		LogicalAllocatedBytes: 16384,
		PhysicalDataBytes:     16384,
		RedundancyBytes:       16384,
		PhysicalTotalBytes:    32768,
		Accuracy:              "full",
		Warnings:              []string{"w1"},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 16384, RawUsedBytes: 16384, DataBytes: 16384},
			{Device: "/dev/sdb", UsedBytes: 16384, RawUsedBytes: 16384, MirrorBytes: 16384},
		},
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"schema_version", "mountpoint", "filesystem_used_bytes",
		"scanned_allocated_bytes", "accounting_mode", "filesystem",
		"logical_allocated_bytes", "physical_data_bytes", "redundancy_bytes",
		"physical_total_bytes", "accuracy", "warnings", "devices",
	} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("missing JSON key %q in %s", key, string(raw))
		}
	}
	if _, ok := decoded["topology"]; ok {
		t.Fatalf("expected topology omitted when empty: %s", string(raw))
	}
}

func TestFormatBytes(t *testing.T) {
	if got := formatBytes(512, false); got != "512 B" {
		t.Fatalf("got %q, want 512 B", got)
	}
	if got := formatBytes(1024, false); got != "1.00 KiB" {
		t.Fatalf("got %q, want 1.00 KiB", got)
	}
	if got := formatBytes(64<<30, false); got != "64.00 GiB" {
		t.Fatalf("got %q, want 64.00 GiB", got)
	}
	if got := formatBytes(64<<30, true); got != "68719476736 B" {
		t.Fatalf("got %q, want 68719476736 B", got)
	}
}

func TestRenderTextDefaultHumanReadableWithUnknownAndMirror(t *testing.T) {
	result := model.AnalysisResult{
		SchemaVersion:         1,
		Mountpoint:            "/mnt/raid1",
		FilesystemUsedBytes:   1 << 30,
		ScannedAllocatedBytes: 1200 << 20,
		AccountingMode:        "df-scaled",
		Filesystem:            model.FilesystemInfo{Mountpoint: "/mnt/raid1", Type: "ext4", Source: "/dev/md127", Device: "9:127"},
		LogicalAllocatedBytes: 1 << 30,
		PhysicalDataBytes:     1 << 30,
		RedundancyBytes:       1 << 30,
		PhysicalTotalBytes:    2 << 30,
		Accuracy:              "full",
		Warnings: []string{
			"filesystem allocated extents mapped through read-only block topology",
			"MD superblock and internal bitmap space are not included",
		},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sde", UsedBytes: 1 << 30, RawUsedBytes: 1200 << 20, MetadataBytes: 64 << 20, UnknownBytes: 960 << 20},
			{Device: "/dev/sdg", UsedBytes: 1 << 30, RawUsedBytes: 1200 << 20, MirrorBytes: 1 << 30},
		},
	}
	var buf bytes.Buffer
	renderText(&buf, result, false, false, false, false)
	out := buf.String()
	for _, want := range []string{
		"Mountpoint:        /mnt/raid1 (ext4 on /dev/md127)",
		"Filesystem used:   1.00 GiB (df -B1)",
		"Scanned allocated: 1.17 GiB (accounting: df-scaled, ~0.85x)",
		"Physical total:    2.00 GiB (primary: 1.00 GiB, mirror: 1.00 GiB)",
		"Accuracy:          full",
		"DEVICE", "USED", "DATA+META", "UNKNOWN", "MIRROR", "% OF PHYS",
		"/dev/sde", "64.00 MiB", "960.00 MiB", "50.0%",
		"/dev/sdg", "1.00 GiB", "Notes:",
		"MD superblock and internal bitmap space are not included",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in default output:\n%s", want, out)
		}
	}
	if strings.Contains(out, "RAW_USED") {
		t.Fatalf("did not expect RAW_USED column without -v:\n%s", out)
	}
}

func TestRenderTextVerboseBytesAndDMTopology(t *testing.T) {
	result := model.AnalysisResult{
		SchemaVersion:         1,
		Mountpoint:            "/data",
		FilesystemUsedBytes:   8192,
		ScannedAllocatedBytes: 8192,
		AccountingMode:        "unscaled",
		Filesystem:            model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/cclinux-data", Device: "253:0"},
		LogicalAllocatedBytes: 8192,
		PhysicalDataBytes:     8192,
		PhysicalTotalBytes:    8192,
		Accuracy:              "full",
		Warnings:              []string{"filesystem allocated extents mapped through read-only block topology"},
		Topology: []model.BlockDevice{
			{
				ID: "253:0", Name: "dm-0", Type: model.DeviceDM, SizeBytes: 1 << 30, Children: []model.DeviceID{"8:8"},
				DM: &model.DMInfo{
					Name: "cclinux-data",
					Segments: []model.DMSegment{
						{StartBytes: 0, LengthBytes: 1 << 30, Target: "linear", Device: "8:8", DeviceStartBytes: 1048576},
					},
				},
			},
		},
		Devices: []model.DeviceUsage{{Device: "/dev/sda8", UsedBytes: 8192, RawUsedBytes: 8192, UnknownBytes: 8192}},
	}
	var buf bytes.Buffer
	renderText(&buf, result, true, false, true, true)
	out := buf.String()
	for _, want := range []string{
		"Mountpoint:        /data (xfs on /dev/mapper/cclinux-data, device=253:0)",
		"Filesystem used:   8192 B (df -B1)",
		"Scanned allocated: 8192 B (accounting: unscaled)",
		"RAW_USED",
		"dm name=cclinux-data suspended=false segments=1",
		"segment target=linear start=0 B length=1073741824 B device=8:8 device_start=1048576 B",
		"/dev/sda8", "100.0%",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in verbose --bytes output:\n%s", want, out)
		}
	}
}

func TestFormatAnalyzeErrorHints(t *testing.T) {
	if got := formatAnalyzeError(errors.New("open filesystem: permission denied")); !strings.Contains(got, "CAP_SYS_ADMIN") {
		t.Fatalf("expected CAP_SYS_ADMIN hint, got %q", got)
	}
	if got := formatAnalyzeError(errors.New("unsupported DM target \"crypt\"")); !strings.Contains(got, "fails closed") {
		t.Fatalf("expected fail-closed hint, got %q", got)
	}
}

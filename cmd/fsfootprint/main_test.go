// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/analyzer"
	"github.com/Meli0dass/fsfootprint/internal/model"
)

func TestJSONContractIncrementalExtension(t *testing.T) {
	result := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/data",
		FilesystemUsedBytes:    16384,
		ScannedAllocatedBytes:  16384,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/cclinux-data", Device: "253:0"},
		LogicalAllocatedBytes:  16384,
		PhysicalDataBytes:      16384,
		RedundancyBytes:        16384,
		PhysicalFootprintBytes: 32768,
		PhysicalCapacityBytes:  2 << 30,
		Accuracy:               "full",
		Warnings:               []string{"w1"},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 16384, RawUsedBytes: 16384, SizeBytes: 1 << 30, DataBytes: 16384},
			{Device: "/dev/sdb", UsedBytes: 16384, RawUsedBytes: 16384, SizeBytes: 1 << 30, MirrorBytes: 16384},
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
		"physical_footprint_bytes", "physical_capacity_bytes", "accuracy", "warnings", "devices",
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
		SchemaVersion:          1,
		Mountpoint:             "/mnt/raid1",
		FilesystemUsedBytes:    1 << 30,
		ScannedAllocatedBytes:  1200 << 20,
		AccountingMode:         "df-scaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/mnt/raid1", Type: "ext4", Source: "/dev/md127", Device: "9:127"},
		LogicalAllocatedBytes:  1 << 30,
		PhysicalDataBytes:      1 << 30,
		RedundancyBytes:        1 << 30,
		PhysicalFootprintBytes: 2 << 30,
		PhysicalCapacityBytes:  20 << 30,
		Accuracy:               "full",
		Warnings: []string{
			"filesystem allocated extents mapped through read-only block topology",
			"MD superblock and internal bitmap space are not included",
		},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sde", UsedBytes: 1 << 30, RawUsedBytes: 1200 << 20, SizeBytes: 10 << 30, MetadataBytes: 64 << 20, UnknownBytes: 960 << 20},
			{Device: "/dev/sdg", UsedBytes: 1 << 30, RawUsedBytes: 1200 << 20, SizeBytes: 10 << 30, MirrorBytes: 1 << 30},
		},
	}
	var buf bytes.Buffer
	renderText(&buf, result, false, false, false, false)
	out := buf.String()
	for _, want := range []string{
		"Mountpoint:         /mnt/raid1 (ext4 on /dev/md127)",
		"Filesystem used:    1.00 GiB (df -B1)",
		"Scanned allocated:  1.17 GiB (accounting: df-scaled, ~0.85x)",
		"Physical footprint: 2.00 GiB (primary: 1.00 GiB, mirror: 1.00 GiB)",
		"Backing capacity:   20.00 GiB",
		"Accuracy:           full",
		"DEVICE", "USED", "DEV_SIZE", "DATA+META", "UNKNOWN", "MIRROR", "FOOTPRINT%",
		"/dev/sde", "10.00 GiB", "64.00 MiB", "960.00 MiB", "50.0%",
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
		SchemaVersion:          1,
		Mountpoint:             "/data",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  8192,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/cclinux-data", Device: "253:0"},
		LogicalAllocatedBytes:  8192,
		PhysicalDataBytes:      8192,
		PhysicalFootprintBytes: 8192,
		PhysicalCapacityBytes:  1 << 30,
		Accuracy:               "full",
		Warnings:               []string{"filesystem allocated extents mapped through read-only block topology"},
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
		Devices: []model.DeviceUsage{{Device: "/dev/sda8", UsedBytes: 8192, RawUsedBytes: 8192, SizeBytes: 1 << 30, UnknownBytes: 8192}},
	}
	var buf bytes.Buffer
	renderText(&buf, result, true, false, true, true)
	out := buf.String()
	for _, want := range []string{
		"Mountpoint:         /data (xfs on /dev/mapper/cclinux-data, device=253:0)",
		"Filesystem used:    8192 B (df -B1)",
		"Scanned allocated:  8192 B (accounting: unscaled)",
		"Physical footprint: 8192 B (primary: 8192 B, mirror: 0 B)",
		"Backing capacity:   1073741824 B",
		"RAW_USED",
		"DEV_SIZE",
		"FOOTPRINT%",
		"dm name=cclinux-data suspended=false segments=1",
		"segment target=linear start=0 B length=1073741824 B device=8:8 device_start=1048576 B",
		"/dev/sda8", "1073741824 B", "100.0%",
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

func sampleCLIResult(includeTopo bool) model.AnalysisResult {
	res := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/data",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  8192,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/vg-lv", Device: "253:0"},
		LogicalAllocatedBytes:  8192,
		PhysicalDataBytes:      8192,
		RedundancyBytes:        8192,
		PhysicalFootprintBytes: 16384,
		PhysicalCapacityBytes:  2 << 30,
		Accuracy:               "full",
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 8192, SizeBytes: 1 << 30, DataBytes: 8192},
			{Device: "/dev/sdb", UsedBytes: 8192, RawUsedBytes: 8192, SizeBytes: 1 << 30, MirrorBytes: 8192},
		},
	}
	if includeTopo {
		res.Topology = []model.BlockDevice{
			{ID: "253:0", Type: model.DeviceDM, DM: &model.DMInfo{Name: "vg-lv", Segments: []model.DMSegment{{Device: "9:1"}}}},
			{ID: "9:1", Path: "/dev/md1", Type: model.DeviceMD, MD: &model.MDInfo{Level: "raid1", Members: []model.MDMember{{Device: "8:0", Slot: 0}, {Device: "8:16", Slot: 1}}}},
			{ID: "8:0", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 1 << 30},
			{ID: "8:16", Path: "/dev/sdb", Type: model.DeviceRaw, SizeBytes: 1 << 30},
		}
		res.TopologyEdges = []model.TopologyEdge{
			{From: "253:0", To: "9:1", UsedBytes: 8192, RawUsedBytes: 8192, DataBytes: 8192},
			{From: "9:1", To: "8:0", UsedBytes: 8192, RawUsedBytes: 8192, DataBytes: 8192},
			{From: "9:1", To: "8:16", UsedBytes: 8192, RawUsedBytes: 8192, MirrorBytes: 8192},
		}
	}
	return res
}

func TestRunFormatsAndFlags(t *testing.T) {
	var seenOpts analyzer.Options
	stub := func(_ context.Context, _ string, opts analyzer.Options) (model.AnalysisResult, error) {
		seenOpts = opts
		return sampleCLIResult(opts.IncludeTopology), nil
	}

	// Default table format does not request topology.
	var out, errBuf bytes.Buffer
	if code := run([]string{"/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("default table exit=%d stderr=%s", code, errBuf.String())
	}
	if seenOpts.IncludeTopology || !strings.Contains(out.String(), "DEVICE") {
		t.Fatalf("unexpected table behavior: opts=%#v out=%s", seenOpts, out.String())
	}

	// --format tree implicitly enables IncludeTopology.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--format", "tree", "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("tree exit=%d stderr=%s", code, errBuf.String())
	}
	if !seenOpts.IncludeTopology || !strings.Contains(out.String(), "└── /dev/mapper/vg-lv (dm)") {
		t.Fatalf("unexpected tree behavior: opts=%#v out=%s", seenOpts, out.String())
	}

	// --format mermaid implicitly enables IncludeTopology.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--format", "mermaid", "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("mermaid exit=%d stderr=%s", code, errBuf.String())
	}
	if !seenOpts.IncludeTopology || !strings.Contains(out.String(), "flowchart LR") {
		t.Fatalf("unexpected mermaid behavior: opts=%#v out=%s", seenOpts, out.String())
	}

	// --format svg implicitly enables IncludeTopology and emits SVG XML.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--format", "svg", "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("svg exit=%d stderr=%s", code, errBuf.String())
	}
	if !seenOpts.IncludeTopology || !strings.Contains(out.String(), "<svg ") {
		t.Fatalf("unexpected svg behavior: opts=%#v out=%s", seenOpts, out.String())
	}

	// --json without --show-topology omits topology and topology_edges.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--json", "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("--json exit=%d stderr=%s", code, errBuf.String())
	}
	if seenOpts.IncludeTopology || strings.Contains(out.String(), `"topology_edges"`) {
		t.Fatalf("expected topology omitted for plain --json: opts=%#v out=%s", seenOpts, out.String())
	}

	// --json --format json --show-topology includes topology_edges.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--json", "--format", "json", "--show-topology", "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("--json --format json exit=%d stderr=%s", code, errBuf.String())
	}
	if !seenOpts.IncludeTopology || !strings.Contains(out.String(), `"topology_edges"`) {
		t.Fatalf("expected topology_edges with --show-topology: out=%s", out.String())
	}

	// Conflicting --json and --format tree / svg exits 2.
	for _, conflictFmt := range []string{"tree", "svg"} {
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"--json", "--format", conflictFmt, "/data"}, &out, &errBuf, stub); code != 2 {
			t.Fatalf("expected exit 2 for conflicting --json/--format %s, got %d", conflictFmt, code)
		}
	}

	// Unsupported format exits 2 with supported hint.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--format", "yaml", "/data"}, &out, &errBuf, stub); code != 2 || !strings.Contains(errBuf.String(), "supported formats") {
		t.Fatalf("format yaml: got code=%d stderr=%q", code, errBuf.String())
	}

	// --output writes SVG to file and keeps stdout empty.
	out.Reset()
	errBuf.Reset()
	outFile := filepath.Join(t.TempDir(), "graph.svg")
	if code := run([]string{"--format", "svg", "--output", outFile, "/data"}, &out, &errBuf, stub); code != 0 {
		t.Fatalf("--output exit=%d stderr=%s", code, errBuf.String())
	}
	if out.Len() != 0 {
		t.Fatalf("expected empty stdout when --output is set, got %q", out.String())
	}
	written, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "<svg ") {
		t.Fatalf("expected svg written to %s, got %q", outFile, string(written))
	}
}

func TestRunHelpFlag(t *testing.T) {
	stub := func(context.Context, string, analyzer.Options) (model.AnalysisResult, error) {
		t.Fatal("analyzeFn must not be called for --help")
		return model.AnalysisResult{}, nil
	}
	for _, flagArg := range []string{"--help", "-h"} {
		var out, errBuf bytes.Buffer
		code := run([]string{flagArg}, &out, &errBuf, stub)
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("%s: got code=%d stderr=%q", flagArg, code, errBuf.String())
		}
		helpText := out.String()
		for _, want := range []string{
			"Physical footprint",
			"Backing capacity",
			"DEV_SIZE",
			"FOOTPRINT%",
			"man fsfootprint",
		} {
			if !strings.Contains(helpText, want) {
				t.Fatalf("%s missing %q in help text:\n%s", flagArg, want, helpText)
			}
		}
	}
}

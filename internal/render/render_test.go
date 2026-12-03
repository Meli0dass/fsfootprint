// SPDX-License-Identifier: Apache-2.0
package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func mixedSampleResult() model.AnalysisResult {
	return model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/data",
		FilesystemUsedBytes:    100 << 30,
		ScannedAllocatedBytes:  100 << 30,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/vg-data", Device: "253:0"},
		LogicalAllocatedBytes:  100 << 30,
		PhysicalDataBytes:      100 << 30,
		RedundancyBytes:        70 << 30,
		PhysicalFootprintBytes: 170 << 30,
		PhysicalCapacityBytes:  400 << 30,
		Accuracy:               "full",
		Warnings: []string{
			"filesystem allocated extents mapped through read-only block topology",
			"MD superblock and internal bitmap space are not included",
		},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 70 << 30, RawUsedBytes: 70 << 30, SizeBytes: 100 << 30, DataBytes: 70 << 30},
			{Device: "/dev/sdb", UsedBytes: 70 << 30, RawUsedBytes: 70 << 30, SizeBytes: 100 << 30, MirrorBytes: 70 << 30},
			{Device: "/dev/sdc", UsedBytes: 30 << 30, RawUsedBytes: 30 << 30, SizeBytes: 100 << 30, DataBytes: 30 << 30},
		},
		Topology: []model.BlockDevice{
			{
				ID: "253:0", Name: "dm-0", Path: "/dev/dm-0", Type: model.DeviceDM,
				Children: []model.DeviceID{"9:1", "8:32", "8:48"},
				DM: &model.DMInfo{
					Name: "vg-data",
					Segments: []model.DMSegment{
						{StartBytes: 0, LengthBytes: 100 << 30, Target: "linear", Device: "9:1"},
						{StartBytes: 100 << 30, LengthBytes: 100 << 30, Target: "linear", Device: "8:32"},
						{StartBytes: 200 << 30, LengthBytes: 100 << 30, Target: "linear", Device: "8:48"},
					},
				},
			},
			{
				ID: "9:1", Name: "md1", Path: "/dev/md1", Type: model.DeviceMD,
				Children: []model.DeviceID{"8:0", "8:16"},
				MD: &model.MDInfo{
					Level: "raid1",
					Members: []model.MDMember{
						{Device: "8:0", Slot: 0},
						{Device: "8:16", Slot: 1},
					},
				},
			},
			{ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 100 << 30},
			{ID: "8:16", Name: "sdb", Path: "/dev/sdb", Type: model.DeviceRaw, SizeBytes: 100 << 30},
			{ID: "8:32", Name: "sdc", Path: "/dev/sdc", Type: model.DeviceRaw, SizeBytes: 100 << 30},
			{ID: "8:48", Name: "sdd", Path: "/dev/sdd", Type: model.DeviceRaw, SizeBytes: 100 << 30},
		},
		TopologyEdges: []model.TopologyEdge{
			{From: "253:0", To: "8:32", UsedBytes: 30 << 30, RawUsedBytes: 30 << 30, DataBytes: 30 << 30},
			{From: "253:0", To: "8:48", UsedBytes: 0, RawUsedBytes: 0},
			{From: "253:0", To: "9:1", UsedBytes: 70 << 30, RawUsedBytes: 70 << 30, DataBytes: 70 << 30},
			{From: "9:1", To: "8:0", UsedBytes: 70 << 30, RawUsedBytes: 70 << 30, DataBytes: 70 << 30},
			{From: "9:1", To: "8:16", UsedBytes: 70 << 30, RawUsedBytes: 70 << 30, MirrorBytes: 70 << 30},
		},
	}
}

func TestTreeMixedDMOverRAID1AndIdlePV(t *testing.T) {
	var buf bytes.Buffer
	if err := Tree(&buf, mixedSampleResult(), TreeOptions{}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"Mountpoint:         /data (xfs on /dev/mapper/vg-data)",
		"Physical footprint: 170.00 GiB (primary: 100.00 GiB, mirror: 70.00 GiB)",
		"Backing capacity:   400.00 GiB",
		"/data (xfs)  [100.00 GiB logical -> 170.00 GiB physical footprint]",
		"└── /dev/mapper/vg-data (dm linear)",
		"├── /dev/md1 (md raid1)  70.00 GiB (primary)",
		"│   ├── /dev/sda (raw, 100.00 GiB)  70.00 GiB (primary, 41.2% of footprint)",
		"│   └── /dev/sdb (raw, 100.00 GiB)  70.00 GiB (mirror, 41.2% of footprint)",
		"├── /dev/sdc (raw, 100.00 GiB)  30.00 GiB (primary, 17.6% of footprint)",
		"└── /dev/sdd (raw, 100.00 GiB)  0 B (unallocated, 0.0% of footprint)",
		"Notes:",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in tree output:\n%s", want, out)
		}
	}
}

func TestTreeAndMermaidSingleRawDisk(t *testing.T) {
	res := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/raw",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  8192,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/raw", Type: "ext4", Source: "/dev/sda", Device: "8:0"},
		LogicalAllocatedBytes:  8192,
		PhysicalDataBytes:      8192,
		PhysicalFootprintBytes: 8192,
		PhysicalCapacityBytes:  16384,
		Accuracy:               "full",
		Devices:                []model.DeviceUsage{{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 8192, SizeBytes: 16384, DataBytes: 8192}},
		Topology:               []model.BlockDevice{{ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 16384}},
	}

	var treeBuf bytes.Buffer
	if err := Tree(&treeBuf, res, TreeOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(treeBuf.String(), "└── /dev/sda (raw, 16384 B, id=8:0)  8192 B (primary, raw 8192 B, 100.0% of footprint)") {
		t.Fatalf("unexpected single raw tree output:\n%s", treeBuf.String())
	}

	var mmdBuf bytes.Buffer
	if err := Mermaid(&mmdBuf, res, MermaidOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	mmd := mmdBuf.String()
	for _, want := range []string{
		"flowchart LR",
		`fs_root["/raw<br/>(ext4)<br/>8192 B logical"]:::fs`,
		`dev_8_0["/dev/sda<br/>(raw, 16384 B, id=8:0)"]:::disk`,
		`fs_root -->|"8192 B logical"| dev_8_0`,
	} {
		if !strings.Contains(mmd, want) {
			t.Fatalf("missing %q in single raw mermaid:\n%s", want, mmd)
		}
	}
}

func TestMermaidMixedIdlePVAndRAID10Mixed(t *testing.T) {
	var buf bytes.Buffer
	if err := Mermaid(&buf, mixedSampleResult(), MermaidOptions{}); err != nil {
		t.Fatal(err)
	}
	mmd := buf.String()
	for _, want := range []string{
		"%% fsfootprint topology usage map",
		"%% accounting: unscaled | accuracy: full",
		"physical_footprint=170.00 GiB",
		"backing_capacity=400.00 GiB",
		"dev_8_0[\"/dev/sda<br/>(raw, 100.00 GiB)\"]:::disk",
		"dev_8_16[\"/dev/sdb<br/>(raw, 100.00 GiB)\"]:::mirror",
		"dev_8_48[\"/dev/sdd<br/>(raw, 100.00 GiB)\"]:::unused",
		`dev_253_0 -.->|"0 B (unallocated, 0.0% of footprint)"| dev_8_48`,
		"classDef unused ",
	} {
		if !strings.Contains(mmd, want) {
			t.Fatalf("missing %q in mixed mermaid output:\n%s", want, mmd)
		}
	}

	// RAID10 mixed primary + mirror edge and :::mixed leaf class
	r10 := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/r10",
		FilesystemUsedBytes:    12288,
		ScannedAllocatedBytes:  12288,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/r10", Type: "ext4", Source: "/dev/md10", Device: "9:10"},
		PhysicalDataBytes:      12288,
		RedundancyBytes:        12288,
		PhysicalFootprintBytes: 24576,
		Accuracy:               "full",
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 8192, DataBytes: 4096, MirrorBytes: 4096},
		},
		Topology: []model.BlockDevice{
			{ID: "9:10", Name: "md10", Path: "/dev/md10", Type: model.DeviceMD, MD: &model.MDInfo{Level: "raid10"}},
			{ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw},
		},
		TopologyEdges: []model.TopologyEdge{
			{From: "9:10", To: "8:0", UsedBytes: 8192, RawUsedBytes: 8192, DataBytes: 4096, MirrorBytes: 4096},
		},
	}
	var r10Buf bytes.Buffer
	if err := Mermaid(&r10Buf, r10, MermaidOptions{RawBytes: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r10Buf.String(), `dev_8_0["/dev/sda<br/>(raw)"]:::mixed`) ||
		!strings.Contains(r10Buf.String(), `8192 B (primary 4096 B, mirror 4096 B, 33.3% of footprint)`) {
		t.Fatalf("unexpected RAID10 mixed mermaid output:\n%s", r10Buf.String())
	}
}

func TestTreeAndMermaidDAGSharedSubtreeAndEscaping(t *testing.T) {
	res := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/mnt/\"q\"<tag>\nline",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  10000,
		AccountingMode:         "df-scaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/mnt/\"q\"<tag>\nline", Type: "xfs", Source: "/dev/mapper/top", Device: "253:0"},
		PhysicalDataBytes:      8192,
		PhysicalFootprintBytes: 8192,
		Accuracy:               "full",
		Warnings:               []string{"warn\nnewline <script>"},
		Devices:                []model.DeviceUsage{{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 10000, DataBytes: 8192}},
		Topology: []model.BlockDevice{
			{ID: "253:0", Type: model.DeviceDM, DM: &model.DMInfo{Name: "top", Segments: []model.DMSegment{{Device: "253:1"}, {Device: "253:2"}}}},
			{ID: "253:1", Type: model.DeviceDM, DM: &model.DMInfo{Name: "left"}},
			{ID: "253:2", Type: model.DeviceDM, DM: &model.DMInfo{Name: "right"}},
			{ID: "9:9", Name: "md9", Path: "/dev/md9", Type: model.DeviceMD, MD: &model.MDInfo{Level: "raid0"}},
			{ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw},
		},
		TopologyEdges: []model.TopologyEdge{
			{From: "253:0", To: "253:1", UsedBytes: 4096, RawUsedBytes: 5000, DataBytes: 4096},
			{From: "253:0", To: "253:2", UsedBytes: 4096, RawUsedBytes: 5000, DataBytes: 4096},
			{From: "253:1", To: "9:9", UsedBytes: 4096, RawUsedBytes: 5000, DataBytes: 4096},
			{From: "253:2", To: "9:9", UsedBytes: 4096, RawUsedBytes: 5000, DataBytes: 4096},
			{From: "9:9", To: "8:0", UsedBytes: 8192, RawUsedBytes: 10000, DataBytes: 8192},
		},
	}

	var treeBuf bytes.Buffer
	if err := Tree(&treeBuf, res, TreeOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	treeOut := treeBuf.String()
	if !strings.Contains(treeOut, "[shared node, expanded above]") || !strings.Contains(treeOut, "raw 5000 B") {
		t.Fatalf("expected shared DAG annotation and verbose raw bytes in tree:\n%s", treeOut)
	}

	var mmdBuf bytes.Buffer
	if err := Mermaid(&mmdBuf, res, MermaidOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	mmdOut := mmdBuf.String()
	if strings.Contains(mmdOut, "<script>") || strings.Contains(mmdOut, "<tag>") {
		t.Fatalf("unescaped HTML tag in mermaid output:\n%s", mmdOut)
	}
	if !strings.Contains(mmdOut, "&quot;q&quot;&lt;tag&gt; line") {
		t.Fatalf("expected escaped mountpoint in mermaid output:\n%s", mmdOut)
	}
	if strings.Count(mmdOut, `dev_9_9["`) != 1 {
		t.Fatalf("expected shared DAG node dev_9_9 declared once in mermaid output:\n%s", mmdOut)
	}
}

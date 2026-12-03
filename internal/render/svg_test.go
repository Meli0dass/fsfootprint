// SPDX-License-Identifier: Apache-2.0
package render

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func assertValidXML(t *testing.T, data []byte) {
	t.Helper()
	var doc any
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid SVG XML: %v\n%s", err, string(data))
	}
}

func TestSVGValidMixedStackAndIdlePV(t *testing.T) {
	var buf bytes.Buffer
	if err := SVG(&buf, mixedSampleResult(), SVGOptions{}); err != nil {
		t.Fatal(err)
	}
	assertValidXML(t, buf.Bytes())

	out := buf.String()
	for _, want := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"`,
		`FILESYSTEM USED`,
		`100.00 GiB`,
		`/dev/mapper/vg-data`,
		`/dev/md1`,
		`/dev/sda`,
		`/dev/sdb`,
		`/dev/sdc`,
		`/dev/sdd`,
		`#d2f779`,
		`#ff926f`,
		`stroke-dasharray="6 5"`,
		`0 B unalloc`,
		`unallocated · 0.0% of footprint`,
		`170.00 GiB`,
		`PHYSICAL FOOTPRINT`,
		`100.00 GiB`,
		`backing capacity: 400.00 GiB`,
		`Captured scan · accounting: unscaled · accuracy: full`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in SVG output:\n%s", want, out)
		}
	}
}

func TestSVGSingleRawRAID10DAGAndEscaping(t *testing.T) {
	// 1. Single RAW disk (no TopologyEdges)
	rawRes := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/raw",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  8192,
		AccountingMode:         "unscaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/raw", Type: "ext4", Source: "/dev/sda", Device: "8:0"},
		PhysicalDataBytes:      8192,
		PhysicalFootprintBytes: 8192,
		PhysicalCapacityBytes:  16384,
		Accuracy:               "full",
		Devices:                []model.DeviceUsage{{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 8192, SizeBytes: 16384, DataBytes: 8192}},
		Topology:               []model.BlockDevice{{ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 16384}},
	}
	var rawBuf bytes.Buffer
	if err := SVG(&rawBuf, rawRes, SVGOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	assertValidXML(t, rawBuf.Bytes())
	if !strings.Contains(rawBuf.String(), `8192 B`) || !strings.Contains(rawBuf.String(), `100.0% of footprint`) || !strings.Contains(rawBuf.String(), `id=8:0`) || !strings.Contains(rawBuf.String(), `16384 B`) {
		t.Fatalf("unexpected single raw SVG:\n%s", rawBuf.String())
	}

	// 2. RAID10 3-disk mixed primary + mirror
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
	if err := SVG(&r10Buf, r10, SVGOptions{RawBytes: true}); err != nil {
		t.Fatal(err)
	}
	assertValidXML(t, r10Buf.Bytes())
	if !strings.Contains(r10Buf.String(), `#fbbf24`) || !strings.Contains(r10Buf.String(), `8192 B mixed`) {
		t.Fatalf("expected mixed amber edge and pill in RAID10 SVG:\n%s", r10Buf.String())
	}

	// 3. DAG shared node + XML hostile escaping
	dag := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/mnt/<bad>&\"'\npath",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  10000,
		AccountingMode:         "df-scaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/mnt/<bad>&\"'\npath", Type: "xfs", Source: "/dev/mapper/top", Device: "253:0"},
		PhysicalDataBytes:      8192,
		PhysicalFootprintBytes: 8192,
		Accuracy:               "full",
		Warnings:               []string{"warn <script>alert(1)</script> & note"},
		Devices:                []model.DeviceUsage{{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 10000, DataBytes: 8192}},
		Topology: []model.BlockDevice{
			{ID: "253:0", Type: model.DeviceDM, DM: &model.DMInfo{Name: "top&<x>", Segments: []model.DMSegment{{Device: "253:1"}, {Device: "253:2"}}}},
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
	var dagBuf bytes.Buffer
	if err := SVG(&dagBuf, dag, SVGOptions{RawBytes: true, Verbose: true}); err != nil {
		t.Fatal(err)
	}
	assertValidXML(t, dagBuf.Bytes())
	dagOut := dagBuf.String()
	if strings.Contains(dagOut, "<script>") || strings.Contains(dagOut, "<bad>") {
		t.Fatalf("unescaped XML in SVG:\n%s", dagOut)
	}
	if strings.Count(dagOut, "/dev/md9") < 1 {
		t.Fatalf("expected /dev/md9 in DAG SVG:\n%s", dagOut)
	}
}

// SPDX-License-Identifier: Apache-2.0
package fsfootprint

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/analyzer"
	"github.com/Meli0dass/fsfootprint/internal/mapper"
	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

type fakeMounts struct{ mount topology.Mount }

func (f fakeMounts) Resolve(string) (topology.Mount, error) { return f.mount, nil }

type fakeTopology struct{ topo *topology.Topology }

func (f fakeTopology) Discover(context.Context, model.DeviceID) (*topology.Topology, error) {
	return f.topo, nil
}

type fakeScanner struct {
	extents []model.Extent
	used    uint64
}

func (f fakeScanner) Scan(context.Context, string) ([]model.Extent, error) { return f.extents, nil }
func (f fakeScanner) UsedBytes(context.Context, string) (uint64, error)    { return f.used, nil }

func TestConvertResultMatchesModelJSON(t *testing.T) {
	m := model.AnalysisResult{
		SchemaVersion:          1,
		Mountpoint:             "/data",
		FilesystemUsedBytes:    8192,
		ScannedAllocatedBytes:  10240,
		AccountingMode:         "df-scaled",
		Filesystem:             model.FilesystemInfo{Mountpoint: "/data", Type: "xfs", Source: "/dev/mapper/vg-lv", Device: "253:0"},
		LogicalAllocatedBytes:  8192,
		PhysicalDataBytes:      8192,
		RedundancyBytes:        8192,
		PhysicalFootprintBytes: 16384,
		PhysicalCapacityBytes:  2 << 20,
		Accuracy:               "full",
		Warnings:               []string{"w1"},
		Devices: []model.DeviceUsage{
			{Device: "/dev/sda", UsedBytes: 8192, RawUsedBytes: 10240, SizeBytes: 1 << 20, DataBytes: 4096, MetadataBytes: 4096},
			{Device: "/dev/sdb", UsedBytes: 8192, RawUsedBytes: 10240, SizeBytes: 1 << 20, MirrorBytes: 8192},
		},
		Topology: []model.BlockDevice{
			{
				ID: "253:0", Name: "dm-0", Path: "/dev/dm-0", Type: model.DeviceDM, SizeBytes: 1 << 20, LogicalBlockBytes: 512,
				Children: []model.DeviceID{"9:1"},
				DM: &model.DMInfo{
					Name:     "vg-lv",
					Segments: []model.DMSegment{{StartBytes: 0, LengthBytes: 1 << 20, Target: "linear", Device: "9:1", DeviceStartBytes: 0}},
				},
			},
			{
				ID: "9:1", Name: "md1", Path: "/dev/md1", Type: model.DeviceMD, SizeBytes: 1 << 20, LogicalBlockBytes: 512,
				Children: []model.DeviceID{"8:0", "8:16"},
				MD: &model.MDInfo{
					Level: "raid1", ArrayState: "clean", SyncAction: "idle", ReshapePosition: "none",
					Members: []model.MDMember{
						{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
						{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					},
				},
			},
		},
		TopologyEdges: []model.TopologyEdge{
			{From: "253:0", To: "9:1", UsedBytes: 8192, RawUsedBytes: 10240, DataBytes: 4096, MetadataBytes: 4096},
			{From: "9:1", To: "8:0", UsedBytes: 8192, RawUsedBytes: 10240, DataBytes: 4096, MetadataBytes: 4096},
			{From: "9:1", To: "8:16", UsedBytes: 8192, RawUsedBytes: 10240, MirrorBytes: 8192},
		},
		SourceExtents: []model.Extent{{Device: "253:0", OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData, Owner: "42"}},
	}

	got := convertResult(m)
	wantJSON, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("JSON mismatch:\ngot:  %s\nwant: %s", string(gotJSON), string(wantJSON))
	}

	// Mutating original slices must not affect converted Result.
	m.Warnings[0] = "mutated"
	m.Topology[1].MD.Members[0].States[0] = "faulty"
	if got.Warnings[0] != "w1" || got.Topology[1].MD.Members[0].States[0] != "in_sync" {
		t.Fatalf("converted Result shared mutable slices: %#v", got)
	}
}

func TestAnalyzerOptionsAndOutput(t *testing.T) {
	topo := &topology.Topology{Root: "8:0", Devices: map[model.DeviceID]model.BlockDevice{
		"8:0": {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 1 << 20},
	}}
	a := &Analyzer{
		inner: analyzer.Analyzer{
			Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "8:0", FSType: "ext4", Source: "/dev/sda"}},
			Topology: fakeTopology{topo: topo},
			Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 4096, LengthBytes: 8192, Kind: model.ExtentData}}, used: 8192},
			Resolver: mapper.Resolver{},
		},
	}

	basic, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if basic.SchemaVersion != 1 || basic.Accuracy != "full" || basic.AccountingMode != "unscaled" || basic.ScannedAllocatedBytes != 8192 || len(basic.Topology) != 0 || len(basic.SourceExtents) != 0 {
		t.Fatalf("unexpected basic result: %#v", basic)
	}

	full, err := a.Analyze(context.Background(), "/mnt/data", WithTopology(), WithExtents())
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Topology) != 1 || len(full.SourceExtents) != 1 || len(full.Devices) != 1 || full.Devices[0].UsedBytes != 8192 || full.Devices[0].RawUsedBytes != 8192 {
		t.Fatalf("unexpected full result: %#v", full)
	}
}

// TestV1JSONFieldRegression pins the v1.0.0 field names, types, and value semantics
// while verifying additive accounting fields.
func TestV1JSONFieldRegression(t *testing.T) {
	topo := &topology.Topology{Root: "9:1", Devices: map[model.DeviceID]model.BlockDevice{
		"9:1": {
			ID: "9:1", Name: "md1", Type: model.DeviceMD,
			Children: []model.DeviceID{"8:0", "8:16"},
			MD: &model.MDInfo{
				Level: "raid1", ArrayState: "clean", SyncAction: "idle", ReshapePosition: "none",
				Members: []model.MDMember{
					{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				},
			},
		},
		"8:0":  {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 2 << 20},
		"8:16": {ID: "8:16", Name: "sdb", Path: "/dev/sdb", Type: model.DeviceRaw, SizeBytes: 2 << 20},
	}}
	a := &Analyzer{
		inner: analyzer.Analyzer{
			Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/raid1", Device: "9:1", FSType: "ext4", Source: "/dev/md1"}},
			Topology: fakeTopology{topo: topo},
			Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 1000, Kind: model.ExtentUnknown}}, used: 800},
			Resolver: mapper.Resolver{},
		},
	}

	res, err := a.Analyze(context.Background(), "/mnt/raid1")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	wantScalars := map[string]any{
		"schema_version":           float64(1),
		"mountpoint":               "/mnt/raid1",
		"filesystem_used_bytes":    float64(800),
		"scanned_allocated_bytes":  float64(1000),
		"accounting_mode":          "df-scaled",
		"logical_allocated_bytes":  float64(800),
		"physical_data_bytes":      float64(800),
		"redundancy_bytes":         float64(800),
		"physical_footprint_bytes": float64(1600),
		"physical_capacity_bytes":  float64(4 << 20),
		"accuracy":                 "full",
	}
	for k, want := range wantScalars {
		if gotVal, ok := doc[k]; !ok || gotVal != want {
			t.Fatalf("field %q: got %v (present=%v), want %v\njson: %s", k, gotVal, ok, want, string(raw))
		}
	}
	if _, hasScaleFactor := doc["scale_factor"]; hasScaleFactor {
		t.Fatalf("unexpected scale_factor JSON field: %s", string(raw))
	}
	if _, hasTopoState := doc["topology_state"]; hasTopoState {
		t.Fatalf("unexpected topology_state JSON field: %s", string(raw))
	}
	if _, hasEdges := doc["topology_edges"]; hasEdges {
		t.Fatalf("expected topology_edges omitted when WithTopology is not set: %s", string(raw))
	}

	fsDoc, ok := doc["filesystem"].(map[string]any)
	if !ok || fsDoc["mountpoint"] != "/mnt/raid1" || fsDoc["type"] != "ext4" || fsDoc["source"] != "/dev/md1" || fsDoc["device"] != "9:1" {
		t.Fatalf("unexpected filesystem object: %#v", doc["filesystem"])
	}

	devs, ok := doc["devices"].([]any)
	if !ok || len(devs) != 2 {
		t.Fatalf("unexpected devices array: %#v", doc["devices"])
	}
	dev0 := devs[0].(map[string]any)
	dev1 := devs[1].(map[string]any)
	if dev0["device"] != "/dev/sda" || dev0["used_bytes"] != float64(800) || dev0["raw_used_bytes"] != float64(1000) || dev0["size_bytes"] != float64(2<<20) || dev0["unknown_bytes"] != float64(800) || dev0["mirror_bytes"] != float64(0) {
		t.Fatalf("unexpected primary device JSON: %#v", dev0)
	}
	if dev1["device"] != "/dev/sdb" || dev1["used_bytes"] != float64(800) || dev1["raw_used_bytes"] != float64(1000) || dev1["size_bytes"] != float64(2<<20) || dev1["mirror_bytes"] != float64(800) || dev1["unknown_bytes"] != float64(0) {
		t.Fatalf("unexpected mirror device JSON: %#v", dev1)
	}

	withTopo, err := a.Analyze(context.Background(), "/mnt/raid1", WithTopology())
	if err != nil {
		t.Fatal(err)
	}
	if len(withTopo.TopologyEdges) != 2 {
		t.Fatalf("expected 2 topology edges with WithTopology(), got %#v", withTopo.TopologyEdges)
	}
	if withTopo.TopologyEdges[0].From != "9:1" || withTopo.TopologyEdges[0].To != "8:0" || withTopo.TopologyEdges[0].UsedBytes != 800 || withTopo.TopologyEdges[0].RawUsedBytes != 1000 || withTopo.TopologyEdges[0].UnknownBytes != 800 {
		t.Fatalf("unexpected primary topology edge: %#v", withTopo.TopologyEdges[0])
	}
	if withTopo.TopologyEdges[1].From != "9:1" || withTopo.TopologyEdges[1].To != "8:16" || withTopo.TopologyEdges[1].UsedBytes != 800 || withTopo.TopologyEdges[1].RawUsedBytes != 1000 || withTopo.TopologyEdges[1].MirrorBytes != 800 {
		t.Fatalf("unexpected mirror topology edge: %#v", withTopo.TopologyEdges[1])
	}
}

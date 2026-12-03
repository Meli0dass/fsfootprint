package analyzer

import (
	"context"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

type fakeMounts struct{ mount topology.Mount }

func (f fakeMounts) Resolve(string) (topology.Mount, error) { return f.mount, nil }

type fakeTopology struct{ topo *topology.Topology }

func (f fakeTopology) Discover(context.Context, model.DeviceID) (*topology.Topology, error) {
	return f.topo, nil
}

type fakeScanner struct{ extents []model.Extent }

func (f fakeScanner) Scan(context.Context, string) ([]model.Extent, error) { return f.extents, nil }

type fakeUsageScanner struct {
	fakeScanner
	used uint64
}

func (f fakeUsageScanner) UsedBytes(context.Context, string) (uint64, error) { return f.used, nil }

func TestAnalyzeRAID1MapsMembers(t *testing.T) {
	topo := &topology.Topology{Root: "9:127", Devices: map[model.DeviceID]model.BlockDevice{
		"9:127": {
			ID: "9:127", Name: "md127", Type: model.DeviceMD,
			Children: []model.DeviceID{"8:80", "8:112"},
			MD: &model.MDInfo{Level: "raid1", ArrayState: "clean", SyncAction: "idle", ReshapePosition: "none", Members: []model.MDMember{
				{Device: "8:80", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				{Device: "8:112", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
			}},
		},
		"8:80":  {ID: "8:80", Name: "sdf", Type: model.DeviceRaw},
		"8:112": {ID: "8:112", Name: "sdh", Type: model.DeviceRaw},
	}}
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "9:127", FSType: "ext4", Source: "/dev/md127"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 4096, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.LogicalAllocatedBytes != 8192 || got.PhysicalFootprintBytes != 16384 || got.RedundancyBytes != 8192 {
		t.Fatalf("unexpected result: %#v", got)
	}
	if len(got.Devices) != 2 || got.Devices[0].TotalBytes != 8192 || got.Devices[1].TotalBytes != 8192 {
		t.Fatalf("unexpected member usage: %#v", got.Devices)
	}
	var primary, mirror bool
	for _, device := range got.Devices {
		primary = primary || device.Device == "8:80" && device.DataBytes == 8192
		mirror = mirror || device.Device == "8:112" && device.MirrorBytes == 8192
	}
	if !primary || !mirror {
		t.Fatalf("unexpected member roles: %#v", got.Devices)
	}
	if got.Accuracy != "full" {
		t.Fatalf("expected full accuracy for stable RAID1, got %q", got.Accuracy)
	}
	if got.AccountingMode != "unscaled" || got.ScannedAllocatedBytes != 8192 {
		t.Fatalf("expected unscaled accounting and ScannedAllocatedBytes=8192, got mode=%q scanned=%d", got.AccountingMode, got.ScannedAllocatedBytes)
	}
	if got.Devices[0].RawUsedBytes != 8192 || got.Devices[1].RawUsedBytes != 8192 {
		t.Fatalf("expected RawUsedBytes=8192 on both members, got %#v", got.Devices)
	}
}

func TestAnalyzeUsesFilesystemUsedBytes(t *testing.T) {
	topo := &topology.Topology{Root: "8:80", Devices: map[model.DeviceID]model.BlockDevice{
		"8:80": {ID: "8:80", Name: "sda", Type: model.DeviceRaw, Path: "/dev/sda"},
	}}
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "8:80", FSType: "ext4", Source: "/dev/sda"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeUsageScanner{fakeScanner: fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 100, Kind: model.ExtentData}}}, used: 80},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.FilesystemUsedBytes != 80 || got.ScannedAllocatedBytes != 100 || got.AccountingMode != "df-scaled" {
		t.Fatalf("unexpected df-aligned metadata: %#v", got)
	}
	if len(got.Devices) != 1 || got.Devices[0].UsedBytes != 80 || got.Devices[0].RawUsedBytes != 100 {
		t.Fatalf("unexpected df-aligned result: %#v", got)
	}
}

func TestAnalyzeScalesUpToFilesystemUsedBytes(t *testing.T) {
	topo := &topology.Topology{Root: "8:80", Devices: map[model.DeviceID]model.BlockDevice{
		"8:80": {ID: "8:80", Name: "sda", Type: model.DeviceRaw, Path: "/dev/sda"},
	}}
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "8:80", FSType: "xfs", Source: "/dev/sda"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeUsageScanner{fakeScanner: fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 100, Kind: model.ExtentData}}}, used: 125},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.FilesystemUsedBytes != 125 || got.ScannedAllocatedBytes != 100 || got.AccountingMode != "df-scaled" {
		t.Fatalf("unexpected scaled-up accounting metadata: %#v", got)
	}
	if len(got.Devices) != 1 || got.Devices[0].UsedBytes != 125 || got.Devices[0].RawUsedBytes != 100 {
		t.Fatalf("unexpected df-aligned scaled-up result: %#v", got)
	}
	var hasScaledWarning bool
	for _, w := range got.Warnings {
		if strings.Contains(w, "scaled") {
			hasScaledWarning = true
			break
		}
	}
	if !hasScaledWarning {
		t.Fatalf("expected scaled warning in %#v", got.Warnings)
	}
}

func makeRAID0Topology(arrayState, syncAction, reshapePos string) *topology.Topology {
	return &topology.Topology{Root: "9:127", Devices: map[model.DeviceID]model.BlockDevice{
		"9:127": {
			ID: "9:127", Name: "md127", Type: model.DeviceMD,
			Children: []model.DeviceID{"8:64", "8:96"},
			MD: &model.MDInfo{
				Level: "raid0", ChunkBytes: 4096,
				ArrayState: arrayState, SyncAction: syncAction, ReshapePosition: reshapePos,
				Members: []model.MDMember{
					{Device: "8:64", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					{Device: "8:96", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				},
			},
		},
		"8:64": {ID: "8:64", Name: "sde", Type: model.DeviceRaw},
		"8:96": {ID: "8:96", Name: "sdg", Type: model.DeviceRaw},
	}}
}

func hasWarning(warnings []string, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func TestAnalyzeRAID0StableWithoutSyncAction(t *testing.T) {
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "9:127", FSType: "ext4", Source: "/dev/md127"}},
		Topology: fakeTopology{topo: makeRAID0Topology("clean", "", "none")},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.Accuracy != "full" {
		t.Fatalf("expected full accuracy for idle RAID0 without sync_action, got %q", got.Accuracy)
	}
	if hasWarning(got.Warnings, "MD array is not in a stable clean/idle state") {
		t.Fatalf("unexpected unstable MD warning: %#v", got.Warnings)
	}
}

func TestAnalyzeRAID0UnstableOnReshape(t *testing.T) {
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "9:127", FSType: "ext4", Source: "/dev/md127"}},
		Topology: fakeTopology{topo: makeRAID0Topology("clean", "", "12345")},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.Accuracy != "best-effort" {
		t.Fatalf("expected best-effort accuracy during reshape, got %q", got.Accuracy)
	}
	if !hasWarning(got.Warnings, "active reshape") {
		t.Fatalf("expected active reshape warning, got %#v", got.Warnings)
	}
}

func TestAnalyzeRAID0UnstableWhenSyncActionActive(t *testing.T) {
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "9:127", FSType: "ext4", Source: "/dev/md127"}},
		Topology: fakeTopology{topo: makeRAID0Topology("clean", "reshape", "none")},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.Accuracy != "best-effort" {
		t.Fatalf("expected best-effort accuracy when sync_action=reshape, got %q", got.Accuracy)
	}
	if !hasWarning(got.Warnings, "MD array md127 is not in a stable clean/idle state") {
		t.Fatalf("expected unstable MD warning, got %#v", got.Warnings)
	}
}

func TestAnalyzeRAID1MissingSyncActionNotFull(t *testing.T) {
	topo := &topology.Topology{Root: "9:127", Devices: map[model.DeviceID]model.BlockDevice{
		"9:127": {
			ID: "9:127", Name: "md127", Type: model.DeviceMD,
			Children: []model.DeviceID{"8:80", "8:112"},
			MD: &model.MDInfo{Level: "raid1", ArrayState: "clean", SyncAction: "", ReshapePosition: "none", Members: []model.MDMember{
				{Device: "8:80", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				{Device: "8:112", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
			}},
		},
		"8:80":  {ID: "8:80", Name: "sdf", Type: model.DeviceRaw},
		"8:112": {ID: "8:112", Name: "sdh", Type: model.DeviceRaw},
	}}
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/mnt/data", Device: "9:127", FSType: "ext4", Source: "/dev/md127"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 4096, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/mnt/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.Accuracy != "best-effort" {
		t.Fatalf("expected best-effort accuracy for RAID1 without sync_action, got %q", got.Accuracy)
	}
	if !hasWarning(got.Warnings, "MD array md127 is not in a stable clean/idle state") {
		t.Fatalf("expected unstable MD warning, got %#v", got.Warnings)
	}
}

func TestAnalyzeLVMOverRAID0AndSuspendedDM(t *testing.T) {
	topo := &topology.Topology{Root: "253:0", Devices: map[model.DeviceID]model.BlockDevice{
		"253:0": {
			ID: "253:0", Name: "dm-0", Type: model.DeviceDM, Children: []model.DeviceID{"9:127"},
			DM: &model.DMInfo{
				Name: "vg-lv",
				Segments: []model.DMSegment{
					{StartBytes: 0, LengthBytes: 1 << 20, Target: "linear", Device: "9:127", DeviceStartBytes: 4096},
				},
			},
		},
		"9:127": {
			ID: "9:127", Name: "md127", Type: model.DeviceMD, Children: []model.DeviceID{"8:64", "8:96"},
			MD: &model.MDInfo{
				Level: "raid0", ChunkBytes: 4096, ArrayState: "clean", ReshapePosition: "none",
				Members: []model.MDMember{
					{Device: "8:64", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					{Device: "8:96", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				},
			},
		},
		"8:64": {ID: "8:64", Name: "sde", Path: "/dev/sde", Type: model.DeviceRaw},
		"8:96": {ID: "8:96", Name: "sdg", Path: "/dev/sdg", Type: model.DeviceRaw},
	}}
	a := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/data", Device: "253:0", FSType: "ext4", Source: "/dev/mapper/vg-lv"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData}}},
	}
	got, err := a.Analyze(context.Background(), "/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || got.Accuracy != "full" || got.PhysicalFootprintBytes != 8192 {
		t.Fatalf("unexpected LVM->RAID0 result: %#v", got)
	}
	if len(got.Devices) != 2 || got.Devices[0].UsedBytes != 4096 || got.Devices[1].UsedBytes != 4096 {
		t.Fatalf("unexpected device split: %#v", got.Devices)
	}

	// Mark nested MD as actively reshaping and DM suspended; accuracy must degrade.
	topo.Devices["9:127"].MD.ReshapePosition = "4096"
	topo.Devices["253:0"].DM.Suspended = true
	degraded, err := a.Analyze(context.Background(), "/data")
	if err != nil {
		t.Fatal(err)
	}
	if degraded.Accuracy != "best-effort" || !hasWarning(degraded.Warnings, "active reshape") || !hasWarning(degraded.Warnings, "suspended") {
		t.Fatalf("expected best-effort with reshape and suspended warnings, got accuracy=%q warnings=%#v", degraded.Accuracy, degraded.Warnings)
	}
}

func assertEdgeConservation(t *testing.T, res model.AnalysisResult, topo *topology.Topology) {
	t.Helper()
	devByID := make(map[model.DeviceID]model.BlockDevice, len(res.Topology))
	for _, d := range res.Topology {
		devByID[d.ID] = d
	}
	inRaw := make(map[model.DeviceID]uint64)
	inUsed := make(map[model.DeviceID]uint64)
	inCount := make(map[model.DeviceID]int)
	for _, e := range res.TopologyEdges {
		sumRoles := e.DataBytes + e.MetadataBytes + e.MirrorBytes + e.ParityBytes + e.UnknownBytes
		if e.UsedBytes != sumRoles {
			t.Fatalf("edge %s->%s UsedBytes (%d) != sum of roles (%d): %#v", e.From, e.To, e.UsedBytes, sumRoles, e)
		}
		if res.AccountingMode == "unscaled" && e.UsedBytes != e.RawUsedBytes {
			t.Fatalf("unscaled edge %s->%s UsedBytes (%d) != RawUsedBytes (%d)", e.From, e.To, e.UsedBytes, e.RawUsedBytes)
		}
		inRaw[e.To] += e.RawUsedBytes
		inUsed[e.To] += e.UsedBytes
		inCount[e.To]++
	}
	usageByID := make(map[model.DeviceID]model.DeviceUsage, len(res.Devices))
	for _, u := range res.Devices {
		for _, d := range res.Topology {
			if (d.Path != "" && model.DeviceID(d.Path) == u.Device) || d.ID == u.Device {
				usageByID[d.ID] = u
			}
		}
	}
	for id, dev := range topo.Devices {
		if dev.Type != model.DeviceRaw || id == topo.Root {
			continue
		}
		u := usageByID[id]
		if inRaw[id] != u.RawUsedBytes {
			t.Fatalf("leaf %s incoming raw sum (%d) != DeviceUsage.RawUsedBytes (%d)", id, inRaw[id], u.RawUsedBytes)
		}
		diff := inUsed[id]
		if diff > u.UsedBytes {
			diff -= u.UsedBytes
		} else {
			diff = u.UsedBytes - diff
		}
		bound := uint64(5*len(res.Devices) + 5*inCount[id])
		if diff > bound {
			t.Fatalf("leaf %s scaled inflow (%d) differs from DeviceUsage.UsedBytes (%d) by %d > %d", id, inUsed[id], u.UsedBytes, diff, bound)
		}
	}
}

func TestAnalyzeTopologyEdgesMixedStackAndIdlePV(t *testing.T) {
	// DM linear across: seg0 -> RAID1(sda, sdb), seg1 -> sdc (raw), seg2 -> sdd (idle 0 B)
	topo := &topology.Topology{Root: "253:0", Devices: map[model.DeviceID]model.BlockDevice{
		"253:0": {
			ID: "253:0", Name: "dm-0", Path: "/dev/dm-0", Type: model.DeviceDM, Children: []model.DeviceID{"9:1", "8:32", "8:48"},
			DM: &model.DMInfo{
				Name: "vg-lv",
				Segments: []model.DMSegment{
					{StartBytes: 0, LengthBytes: 10000, Target: "linear", Device: "9:1", DeviceStartBytes: 0},
					{StartBytes: 10000, LengthBytes: 10000, Target: "linear", Device: "8:32", DeviceStartBytes: 0},
					{StartBytes: 20000, LengthBytes: 10000, Target: "linear", Device: "8:48", DeviceStartBytes: 0},
				},
			},
		},
		"9:1": {
			ID: "9:1", Name: "md1", Path: "/dev/md1", Type: model.DeviceMD, Children: []model.DeviceID{"8:0", "8:16"},
			MD: &model.MDInfo{
				Level: "raid1", ArrayState: "clean", SyncAction: "idle", ReshapePosition: "none",
				Members: []model.MDMember{
					{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 10000},
					{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 10000},
				},
			},
		},
		"8:0":  {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw, SizeBytes: 10 << 20},
		"8:16": {ID: "8:16", Name: "sdb", Path: "/dev/sdb", Type: model.DeviceRaw, SizeBytes: 10 << 20},
		"8:32": {ID: "8:32", Name: "sdc", Path: "/dev/sdc", Type: model.DeviceRaw, SizeBytes: 20 << 20},
		"8:48": {ID: "8:48", Name: "sdd", Path: "/dev/sdd", Type: model.DeviceRaw, SizeBytes: 50 << 20},
	}}
	extents := []model.Extent{
		{OffsetBytes: 0, LengthBytes: 6000, Kind: model.ExtentData},
		{OffsetBytes: 10000, LengthBytes: 4000, Kind: model.ExtentMetadata},
	}

	// Default options omit Topology and TopologyEdges.
	baseA := Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/data", Device: "253:0", FSType: "xfs", Source: "/dev/mapper/vg-lv"}},
		Topology: fakeTopology{topo: topo},
		Scanner:  fakeScanner{extents: extents},
	}
	withoutTopo, err := baseA.Analyze(context.Background(), "/data")
	if err != nil {
		t.Fatal(err)
	}
	if withoutTopo.Topology != nil || withoutTopo.TopologyEdges != nil {
		t.Fatalf("expected nil Topology and TopologyEdges by default, got topo=%d edges=%d", len(withoutTopo.Topology), len(withoutTopo.TopologyEdges))
	}

	// Unscaled + df-scaled down + df-scaled up
	for _, tc := range []struct {
		name string
		used uint64
		mode string
	}{
		{name: "unscaled", used: 10000, mode: "unscaled"},
		{name: "scaled-down", used: 8000, mode: "df-scaled"},
		{name: "scaled-up", used: 12500, mode: "df-scaled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := Analyzer{
				Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/data", Device: "253:0", FSType: "xfs", Source: "/dev/mapper/vg-lv"}},
				Topology: fakeTopology{topo: topo},
				Scanner:  fakeUsageScanner{fakeScanner: fakeScanner{extents: extents}, used: tc.used},
			}
			got, err := a.AnalyzeWithOptions(context.Background(), "/data", Options{IncludeTopology: true})
			if err != nil {
				t.Fatal(err)
			}
			if got.AccountingMode != tc.mode {
				t.Fatalf("mode = %q, want %q", got.AccountingMode, tc.mode)
			}
			// Result.Devices must still exclude the 0-byte idle PV (8:48 / /dev/sdd) while
			// PhysicalCapacityBytes counts all 4 leaf backing disks (including 0-byte 8:48).
			if len(got.Devices) != 3 {
				t.Fatalf("expected 3 allocated devices in Result.Devices, got %#v", got.Devices)
			}
			if got.PhysicalCapacityBytes != 90<<20 {
				t.Fatalf("PhysicalCapacityBytes = %d, want %d (sum of all 4 backing leaves)", got.PhysicalCapacityBytes, uint64(90<<20))
			}
			if got.Devices[0].SizeBytes != 10<<20 || got.Devices[2].SizeBytes != 20<<20 {
				t.Fatalf("unexpected per-device SizeBytes: %#v", got.Devices)
			}
			// TopologyEdges must have 5 directed edges including 253:0 -> 8:48 (0 B).
			if len(got.TopologyEdges) != 5 {
				t.Fatalf("expected 5 topology edges, got %#v", got.TopologyEdges)
			}
			var foundIdle bool
			for _, e := range got.TopologyEdges {
				if e.From == "253:0" && e.To == "8:48" {
					foundIdle = true
					if e.UsedBytes != 0 || e.RawUsedBytes != 0 {
						t.Fatalf("expected 0 B on idle PV edge, got %#v", e)
					}
				}
			}
			if !foundIdle {
				t.Fatalf("missing idle PV edge 253:0->8:48 in %#v", got.TopologyEdges)
			}
			assertEdgeConservation(t, got, topo)
		})
	}
}

func TestAnalyzeTopologyEdgesSingleRawRAID10AndDAG(t *testing.T) {
	// 1. Single RAW disk has 1 Topology node and 0 TopologyEdges.
	rawTopo := &topology.Topology{Root: "8:0", Devices: map[model.DeviceID]model.BlockDevice{
		"8:0": {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw},
	}}
	rawRes, err := (Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/raw", Device: "8:0", FSType: "ext4", Source: "/dev/sda"}},
		Topology: fakeTopology{topo: rawTopo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 4096, Kind: model.ExtentData}}},
	}).AnalyzeWithOptions(context.Background(), "/raw", Options{IncludeTopology: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rawRes.Topology) != 1 || len(rawRes.TopologyEdges) != 0 {
		t.Fatalf("expected 1 topology node and 0 edges for single RAW, got nodes=%d edges=%d", len(rawRes.Topology), len(rawRes.TopologyEdges))
	}

	// 2. 3-disk RAID10 n2 yields mixed Data+Mirror on the same edge.
	r10Topo := &topology.Topology{Root: "9:10", Devices: map[model.DeviceID]model.BlockDevice{
		"9:10": {
			ID: "9:10", Name: "md10", Type: model.DeviceMD, Children: []model.DeviceID{"8:0", "8:16", "8:32"},
			MD: &model.MDInfo{
				Level: "raid10", Layout: 2 | (1 << 8), ChunkBytes: 4096, RaidDisks: 3, ArrayState: "clean", SyncAction: "idle", ReshapePosition: "none",
				Members: []model.MDMember{
					{Device: "8:0", Slot: 0, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					{Device: "8:16", Slot: 1, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
					{Device: "8:32", Slot: 2, States: []string{"in_sync"}, DataSizeBytes: 1 << 20},
				},
			},
		},
		"8:0":  {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw},
		"8:16": {ID: "8:16", Name: "sdb", Path: "/dev/sdb", Type: model.DeviceRaw},
		"8:32": {ID: "8:32", Name: "sdc", Path: "/dev/sdc", Type: model.DeviceRaw},
	}}
	r10Res, err := (Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/r10", Device: "9:10", FSType: "ext4", Source: "/dev/md10"}},
		Topology: fakeTopology{topo: r10Topo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 12288, Kind: model.ExtentData}}},
	}).AnalyzeWithOptions(context.Background(), "/r10", Options{IncludeTopology: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r10Res.TopologyEdges) != 3 {
		t.Fatalf("expected 3 RAID10 edges, got %#v", r10Res.TopologyEdges)
	}
	for _, e := range r10Res.TopologyEdges {
		if e.DataBytes != 4096 || e.MirrorBytes != 4096 || e.UsedBytes != 8192 {
			t.Fatalf("expected mixed 4096 data + 4096 mirror on RAID10 edge %#v", e)
		}
	}
	assertEdgeConservation(t, r10Res, r10Topo)

	// 3. DAG topology: top DM splits into two intermediate DM slices sharing one underlying RAW disk.
	dagTopo := &topology.Topology{Root: "253:0", Devices: map[model.DeviceID]model.BlockDevice{
		"253:0": {
			ID: "253:0", Name: "dm-0", Type: model.DeviceDM, Children: []model.DeviceID{"253:1", "253:2"},
			DM: &model.DMInfo{
				Name: "top",
				Segments: []model.DMSegment{
					{StartBytes: 0, LengthBytes: 4096, Target: "linear", Device: "253:1", DeviceStartBytes: 0},
					{StartBytes: 4096, LengthBytes: 4096, Target: "linear", Device: "253:2", DeviceStartBytes: 0},
				},
			},
		},
		"253:1": {
			ID: "253:1", Name: "dm-1", Type: model.DeviceDM, Children: []model.DeviceID{"8:0"},
			DM: &model.DMInfo{Name: "left", Segments: []model.DMSegment{{StartBytes: 0, LengthBytes: 4096, Target: "linear", Device: "8:0", DeviceStartBytes: 0}}},
		},
		"253:2": {
			ID: "253:2", Name: "dm-2", Type: model.DeviceDM, Children: []model.DeviceID{"8:0"},
			DM: &model.DMInfo{Name: "right", Segments: []model.DMSegment{{StartBytes: 0, LengthBytes: 4096, Target: "linear", Device: "8:0", DeviceStartBytes: 8192}}},
		},
		"8:0": {ID: "8:0", Name: "sda", Path: "/dev/sda", Type: model.DeviceRaw},
	}}
	dagRes, err := (Analyzer{
		Mounts:   fakeMounts{mount: topology.Mount{MountPoint: "/dag", Device: "253:0", FSType: "xfs", Source: "/dev/mapper/top"}},
		Topology: fakeTopology{topo: dagTopo},
		Scanner:  fakeScanner{extents: []model.Extent{{OffsetBytes: 0, LengthBytes: 8192, Kind: model.ExtentData}}},
	}).AnalyzeWithOptions(context.Background(), "/dag", Options{IncludeTopology: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(dagRes.TopologyEdges) != 4 || len(dagRes.Devices) != 1 || dagRes.Devices[0].UsedBytes != 8192 {
		t.Fatalf("unexpected DAG result: devices=%#v edges=%#v", dagRes.Devices, dagRes.TopologyEdges)
	}
	assertEdgeConservation(t, dagRes, dagTopo)
}

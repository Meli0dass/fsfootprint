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
	if got.LogicalAllocatedBytes != 8192 || got.PhysicalTotalBytes != 16384 || got.RedundancyBytes != 8192 {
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
	if got.SchemaVersion != 1 || got.Accuracy != "full" || got.PhysicalTotalBytes != 8192 {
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

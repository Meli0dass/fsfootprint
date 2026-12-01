//go:build linux && integration

// SPDX-License-Identifier: Apache-2.0
package integration

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Meli0dass/fsfootprint/internal/analyzer"
	"github.com/Meli0dass/fsfootprint/internal/filesystem/getfsmap"
	"github.com/Meli0dass/fsfootprint/internal/mapper"
	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/topology"
)

func requireRootAndTools(t *testing.T, tools ...string) {
	t.Helper()
	strict := os.Getenv("FSFOOTPRINT_STRICT_INTEGRATION") == "1"
	if os.Geteuid() != 0 {
		if strict {
			t.Fatal("integration tests require root when FSFOOTPRINT_STRICT_INTEGRATION=1")
		}
		t.Skip("integration tests require root")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			if strict {
				t.Fatalf("required tool %q not found under strict mode: %v", tool, err)
			}
			t.Skipf("required tool %q not found: %v", tool, err)
		}
	}
}

func assertAccountingFields(t *testing.T, res model.AnalysisResult) {
	t.Helper()
	if res.ScannedAllocatedBytes == 0 {
		t.Fatalf("expected positive ScannedAllocatedBytes, got %#v", res)
	}
	if res.AccountingMode != "unscaled" && res.AccountingMode != "df-scaled" {
		t.Fatalf("unexpected AccountingMode %q", res.AccountingMode)
	}
	for _, d := range res.Devices {
		if d.RawUsedBytes == 0 {
			t.Fatalf("expected positive RawUsedBytes on %s: %#v", d.Device, d)
		}
	}
}

func TestIntegrationEnvironmentFingerprint(t *testing.T) {
	requireRootAndTools(t, "losetup", "mdadm", "dmsetup", "mkfs.ext4", "mkfs.xfs")
	t.Logf("kernel=%s", runCmd(t, "uname", "-r"))
	for _, cmdArgs := range [][]string{
		{"mdadm", "--version"},
		{"dmsetup", "--version"},
		{"mkfs.xfs", "-V"},
		{"mkfs.ext4", "-V"},
	} {
		out, err := exec.Command(cmdArgs[0], cmdArgs[1:]...).CombinedOutput()
		if err != nil {
			t.Logf("%s: error=%v", cmdArgs[0], err)
			continue
		}
		t.Logf("%s: %s", cmdArgs[0], strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", " | "))
	}
}

func runCmd(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("command %s %v failed: %v\n%s", name, args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func createSparseLoop(t *testing.T, dir, name string, sizeBytes int64) (imgPath, loopDev string) {
	t.Helper()
	imgPath = filepath.Join(dir, name)
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(sizeBytes); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	loopDev = runCmd(t, "losetup", "-f", "--show", imgPath)
	t.Cleanup(func() {
		for i := 0; i < 5; i++ {
			if exec.Command("losetup", "-d", loopDev).Run() == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Errorf("failed to detach loop device %s", loopDev)
	})
	return imgPath, loopDev
}

func mountFS(t *testing.T, dev, mp string) {
	t.Helper()
	if err := os.MkdirAll(mp, 0o755); err != nil {
		t.Fatal(err)
	}
	runCmd(t, "mount", dev, mp)
	t.Cleanup(func() {
		for i := 0; i < 5; i++ {
			if exec.Command("umount", mp).Run() == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Errorf("failed to unmount %s", mp)
	})
}

func createMD(t *testing.T, level string, chunkKiB int, layout string, devs ...string) string {
	t.Helper()
	// Pick a free md minor well above typical md0..md127.
	mdPath := ""
	for idx := 220; idx < 240; idx++ {
		candidate := fmt.Sprintf("/dev/md%d", idx)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			mdPath = candidate
			break
		}
	}
	if mdPath == "" {
		t.Fatal("no free /dev/md220..239 slot available")
	}
	args := []string{
		"--create", mdPath,
		"--run", "--quiet",
		"--assume-clean",
		"--metadata=1.2",
		"--level=" + level,
		fmt.Sprintf("--raid-devices=%d", len(devs)),
	}
	if chunkKiB > 0 {
		args = append(args, fmt.Sprintf("--chunk=%d", chunkKiB))
	}
	if layout != "" {
		args = append(args, "--layout="+layout)
	}
	args = append(args, devs...)
	runCmd(t, "mdadm", args...)
	t.Cleanup(func() {
		_ = exec.Command("udevadm", "settle").Run()
		for i := 0; i < 5; i++ {
			if exec.Command("mdadm", "--stop", mdPath).Run() == nil {
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Errorf("failed to stop MD array %s", mdPath)
	})
	return mdPath
}

func createDM(t *testing.T, name, table string) string {
	t.Helper()
	cmd := exec.Command("dmsetup", "create", name)
	cmd.Stdin = strings.NewReader(table)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dmsetup create %s failed: %v\n%s\ntable:\n%s", name, err, string(out), table)
	}
	devPath := "/dev/mapper/" + name
	t.Cleanup(func() {
		_ = exec.Command("udevadm", "settle").Run()
		for i := 0; i < 5; i++ {
			if exec.Command("dmsetup", "remove", name).Run() == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Errorf("failed to remove DM device %s", name)
	})
	return devPath
}

func statfsUsedBytes(t *testing.T, path string) uint64 {
	t.Helper()
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		t.Fatal(err)
	}
	bs := st.Frsize
	if bs <= 0 {
		bs = st.Bsize
	}
	return (st.Blocks - st.Bfree) * uint64(bs)
}

func sumDeviceUsed(devices []model.DeviceUsage) uint64 {
	var total uint64
	for _, d := range devices {
		total += d.UsedBytes
	}
	return total
}

// writePatternFile writes blocks filled with a unique 4KiB header magic so we can
// verify mapped physical offsets directly against the backing loop image files.
func writePatternFile(t *testing.T, path string, sizeBytes int, tag string) []byte {
	t.Helper()
	const block = 4096
	buf := make([]byte, sizeBytes)
	for off := 0; off < sizeBytes; off += block {
		copy(buf[off:], fmt.Sprintf("FSFP:%s:%08x:", tag, off))
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Sync()
	_ = f.Close()
	runCmd(t, "sync")
	return buf[:block]
}

// firstFileExtentFSOffset uses FIEMAP (or filefrag fallback via python/xfs_io) wait:
// we can query FS_IOC_FIEMAP directly using syscall!
func firstFilePhysicalOffset(t *testing.T, filePath string) uint64 {
	t.Helper()
	// Use filefrag -v -e -b1 or parse FS_IOC_FIEMAP directly; let's use FS_IOC_FIEMAP in pure Go.
	f, err := os.Open(filePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const (
		fiemapHeaderSize = 32
		fiemapExtentSize = 56
		fsIocFiemap      = uintptr(0xC020660B) // _IOWR('f', 11, struct fiemap)
	)
	buf := make([]byte, fiemapHeaderSize+fiemapExtentSize)
	binary.LittleEndian.PutUint64(buf[8:16], ^uint64(0)) // fm_length
	binary.LittleEndian.PutUint32(buf[16:20], 1)         // fm_flags = FIEMAP_FLAG_SYNC
	binary.LittleEndian.PutUint32(buf[24:28], 1)         // fm_extent_count
	if err := ioctlFiemap(f.Fd(), fsIocFiemap, buf); err != nil {
		t.Fatal(err)
	}
	mapped := binary.LittleEndian.Uint32(buf[20:24]) // fm_mapped_extents
	if mapped == 0 {
		t.Fatalf("file %s has 0 FIEMAP extents", filePath)
	}
	return binary.LittleEndian.Uint64(buf[fiemapHeaderSize+8 : fiemapHeaderSize+16])
}

// verifyOracleAcrossMapped verifies that mapping a file's physical FS offset through
// topology+mapper lands on underlying loop image files containing the exact magic bytes.
func verifyOracleMagic(t *testing.T, fsRoot, filePath string, magic []byte, loopToImg map[string]string, expectCopies int) {
	t.Helper()
	fsPhysOff := firstFilePhysicalOffset(t, filePath)
	mount, err := (topology.MountResolver{}).Resolve(fsRoot)
	if err != nil {
		t.Fatal(err)
	}
	topo, err := (topology.SysfsDiscoverer{}).Discover(context.Background(), mount.Device)
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := (mapper.Resolver{}).Resolve(context.Background(), topo, model.MapRequest{
		Device:      mount.Device,
		OffsetBytes: fsPhysOff,
		LengthBytes: uint64(len(magic)),
		Role:        model.RoleData,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(mapped) != expectCopies {
		t.Fatalf("expected %d mapped extents for %s at fs_off=%d, got %d: %#v", expectCopies, filePath, fsPhysOff, len(mapped), mapped)
	}
	for _, m := range mapped {
		dev, ok := topo.Device(m.Device)
		if !ok {
			t.Fatalf("mapped device %s missing from topology", m.Device)
		}
		imgPath, ok := loopToImg[dev.Path]
		if !ok {
			t.Fatalf("unexpected backing device %s (want one of %v)", dev.Path, loopToImg)
		}
		f, err := os.Open(imgPath)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]byte, len(magic))
		_, readErr := f.ReadAt(got, int64(m.OffsetBytes))
		_ = f.Close()
		if readErr != nil {
			t.Fatalf("read oracle %s at %d: %v", imgPath, m.OffsetBytes, readErr)
		}
		if !bytes.Equal(got, magic) {
			t.Fatalf("oracle mismatch on %s (%s) at offset %d: got %q, want %q", dev.Path, imgPath, m.OffsetBytes, string(got[:32]), string(magic[:32]))
		}
	}
}

func TestIntegrationRawExt4AndXFSReflink(t *testing.T) {
	requireRootAndTools(t, "losetup", "mkfs.ext4", "mkfs.xfs", "mount", "umount", "cp")
	dir := t.TempDir()

	// 1. RAW + ext4
	imgExt4, loopExt4 := createSparseLoop(t, dir, "raw-ext4.img", 128<<20)
	runCmd(t, "mkfs.ext4", "-q", "-F", loopExt4)
	mpExt4 := filepath.Join(dir, "mp-ext4")
	mountFS(t, loopExt4, mpExt4)
	magic := writePatternFile(t, filepath.Join(mpExt4, "probe.bin"), 64*1024, "RAWEXT4")

	a := analyzer.New()
	res, err := a.Analyze(context.Background(), mpExt4)
	if err != nil {
		t.Fatal(err)
	}
	dfUsed := statfsUsedBytes(t, mpExt4)
	if res.Accuracy != "full" || res.FilesystemUsedBytes != dfUsed || sumDeviceUsed(res.Devices) != dfUsed {
		t.Fatalf("unexpected RAW ext4 result: accuracy=%s fsUsed=%d df=%d devSum=%d", res.Accuracy, res.FilesystemUsedBytes, dfUsed, sumDeviceUsed(res.Devices))
	}
	verifyOracleMagic(t, mpExt4, filepath.Join(mpExt4, "probe.bin"), magic, map[string]string{loopExt4: imgExt4}, 1)

	// 2. RAW + XFS with rmapbt=1 and reflink deduplication
	_, loopXFS := createSparseLoop(t, dir, "raw-xfs.img", 300<<20)
	runCmd(t, "mkfs.xfs", "-f", "-q", "-m", "rmapbt=1,reflink=1", loopXFS)
	mpXFS := filepath.Join(dir, "mp-xfs")
	mountFS(t, loopXFS, mpXFS)
	srcFile := filepath.Join(mpXFS, "base.bin")
	writePatternFile(t, srcFile, 8<<20, "XFSREFLINK")

	scanTotal := func() uint64 {
		rawExtents, err := (getfsmap.Scanner{}).Scan(context.Background(), mpXFS)
		if err != nil {
			t.Fatal(err)
		}
		var total uint64
		for _, e := range rawExtents {
			total += e.LengthBytes
		}
		return total
	}

	scannedBefore := scanTotal()
	if scannedBefore < 8<<20 {
		t.Fatalf("expected at least 8 MiB scanned before reflink clones, got %d bytes", scannedBefore)
	}
	for i := 0; i < 3; i++ {
		runCmd(t, "cp", "--reflink=always", srcFile, fmt.Sprintf("%s/clone-%d.bin", mpXFS, i))
	}
	runCmd(t, "sync")

	scannedAfter := scanTotal()
	// Cloning 8 MiB 3 times shares data blocks; only minor metadata/log delta is expected.
	if scannedAfter > scannedBefore && scannedAfter-scannedBefore > 2<<20 {
		t.Fatalf("reflink clones appear double-counted: before=%d after=%d delta=%d bytes",
			scannedBefore, scannedAfter, scannedAfter-scannedBefore)
	}
	xfsRes, err := a.Analyze(context.Background(), mpXFS)
	if err != nil {
		t.Fatal(err)
	}
	xfsDF := statfsUsedBytes(t, mpXFS)
	if xfsRes.Accuracy != "full" || xfsRes.FilesystemUsedBytes != xfsDF || sumDeviceUsed(xfsRes.Devices) != xfsDF {
		t.Fatalf("unexpected XFS result: %#v (df=%d)", xfsRes, xfsDF)
	}
	assertAccountingFields(t, xfsRes)
}

func TestIntegrationMDRAID0EqualAndUnequalWithOracle(t *testing.T) {
	requireRootAndTools(t, "losetup", "mdadm", "mkfs.ext4", "mount", "umount")
	dir := t.TempDir()

	// Unequal 3-disk RAID0 (64M, 96M, 128M) forces multi-zone layout.
	img0, l0 := createSparseLoop(t, dir, "r0-a.img", 64<<20)
	img1, l1 := createSparseLoop(t, dir, "r0-b.img", 96<<20)
	img2, l2 := createSparseLoop(t, dir, "r0-c.img", 128<<20)
	mdDev := createMD(t, "raid0", 512, "", l0, l1, l2)
	runCmd(t, "mkfs.ext4", "-q", "-F", mdDev)
	mp := filepath.Join(dir, "mp-r0")
	mountFS(t, mdDev, mp)

	// Write enough data across zones so all 3 disks and upper zones are exercised.
	writePatternFile(t, filepath.Join(mp, "fill-1.bin"), 90<<20, "ZONE1")
	magic2 := writePatternFile(t, filepath.Join(mp, "fill-2.bin"), 90<<20, "ZONE2")

	res, err := analyzer.New().Analyze(context.Background(), mp)
	if err != nil {
		t.Fatal(err)
	}
	dfUsed := statfsUsedBytes(t, mp)
	if res.Accuracy != "full" || res.FilesystemUsedBytes != dfUsed || sumDeviceUsed(res.Devices) != dfUsed {
		t.Fatalf("unexpected RAID0 result: accuracy=%s fs=%d df=%d sum=%d", res.Accuracy, res.FilesystemUsedBytes, dfUsed, sumDeviceUsed(res.Devices))
	}
	assertAccountingFields(t, res)
	if len(res.Devices) != 3 {
		t.Fatalf("expected 3 devices in unequal RAID0 usage, got %#v", res.Devices)
	}
	loopMap := map[string]string{l0: img0, l1: img1, l2: img2}
	verifyOracleMagic(t, mp, filepath.Join(mp, "fill-2.bin"), magic2, loopMap, 1)

	// Also verify resolving by block device path directly.
	byDev, err := analyzer.New().Analyze(context.Background(), mdDev)
	if err != nil {
		t.Fatal(err)
	}
	if byDev.Mountpoint != mp || sumDeviceUsed(byDev.Devices) != dfUsed {
		t.Fatalf("device path lookup mismatch: %#v", byDev)
	}
}

func TestIntegrationMDRAID1WithOracle(t *testing.T) {
	requireRootAndTools(t, "losetup", "mdadm", "mkfs.ext4", "mount", "umount")
	dir := t.TempDir()

	img0, l0 := createSparseLoop(t, dir, "r1-a.img", 64<<20)
	img1, l1 := createSparseLoop(t, dir, "r1-b.img", 64<<20)
	mdDev := createMD(t, "raid1", 0, "", l0, l1)
	runCmd(t, "mkfs.ext4", "-q", "-F", mdDev)
	mp := filepath.Join(dir, "mp-r1")
	mountFS(t, mdDev, mp)

	magic := writePatternFile(t, filepath.Join(mp, "mirror.bin"), 2<<20, "RAID1")
	res, err := analyzer.New().Analyze(context.Background(), mp)
	if err != nil {
		t.Fatal(err)
	}
	dfUsed := statfsUsedBytes(t, mp)
	if len(res.Devices) != 2 || res.Devices[0].UsedBytes != dfUsed || res.Devices[1].UsedBytes != dfUsed {
		t.Fatalf("expected both RAID1 members == dfUsed (%d), got %#v", dfUsed, res.Devices)
	}
	if res.RedundancyBytes != dfUsed || res.PhysicalTotalBytes != 2*dfUsed {
		t.Fatalf("unexpected RAID1 redundancy summary: %#v", res)
	}
	assertAccountingFields(t, res)
	verifyOracleMagic(t, mp, filepath.Join(mp, "mirror.bin"), magic, map[string]string{l0: img0, l1: img1}, 2)
}

func TestIntegrationMDRAID10Near3And4DisksWithOracle(t *testing.T) {
	requireRootAndTools(t, "losetup", "mdadm", "mkfs.ext4", "mount", "umount")
	for _, nDisks := range []int{3, 4} {
		nDisks := nDisks
		t.Run(fmt.Sprintf("%ddisks-n2", nDisks), func(t *testing.T) {
			dir := t.TempDir()
			loopMap := make(map[string]string, nDisks)
			var loops []string
			for i := 0; i < nDisks; i++ {
				img, l := createSparseLoop(t, dir, fmt.Sprintf("r10-%d.img", i), 64<<20)
				loopMap[l] = img
				loops = append(loops, l)
			}
			mdDev := createMD(t, "raid10", 512, "n2", loops...)
			runCmd(t, "mkfs.ext4", "-q", "-F", mdDev)
			mp := filepath.Join(dir, "mp-r10")
			mountFS(t, mdDev, mp)

			magic := writePatternFile(t, filepath.Join(mp, "r10.bin"), 4<<20, fmt.Sprintf("R10D%d", nDisks))
			res, err := analyzer.New().Analyze(context.Background(), mp)
			if err != nil {
				t.Fatal(err)
			}
			dfUsed := statfsUsedBytes(t, mp)
			diff := res.RedundancyBytes
			if diff > dfUsed {
				diff -= dfUsed
			} else {
				diff = dfUsed - diff
			}
			if res.FilesystemUsedBytes != dfUsed || res.PhysicalTotalBytes != 2*dfUsed || diff > uint64(len(res.Devices)) {
				t.Fatalf("unexpected RAID10 n2 accounting (df=%d): %#v", dfUsed, res)
			}
			assertAccountingFields(t, res)
			verifyOracleMagic(t, mp, filepath.Join(mp, "r10.bin"), magic, loopMap, 2)
		})
	}
}

func TestIntegrationDMLinearAndStackedOverRAID0WithOracle(t *testing.T) {
	requireRootAndTools(t, "losetup", "mdadm", "dmsetup", "mkfs.ext4", "mount", "umount")
	dir := t.TempDir()

	// 1. Multi-segment DM linear across two loop devices
	imgA, lA := createSparseLoop(t, dir, "dm-a.img", 64<<20)
	imgB, lB := createSparseLoop(t, dir, "dm-b.img", 64<<20)
	const sectors = (64 << 20) / 512
	dmName1 := fmt.Sprintf("fsfp-lin-%d", os.Getpid())
	table1 := fmt.Sprintf("0 %d linear %s 0\n%d %d linear %s 0\n", sectors, lA, sectors, sectors, lB)
	dmDev1 := createDM(t, dmName1, table1)
	runCmd(t, "mkfs.ext4", "-q", "-F", dmDev1)
	mp1 := filepath.Join(dir, "mp-dm-lin")
	mountFS(t, dmDev1, mp1)
	magic1 := writePatternFile(t, filepath.Join(mp1, "dm-lin.bin"), 2<<20, "DMLIN")
	res1, err := analyzer.New().Analyze(context.Background(), dmDev1)
	if err != nil {
		t.Fatal(err)
	}
	df1 := statfsUsedBytes(t, mp1)
	if res1.Accuracy != "full" || sumDeviceUsed(res1.Devices) != df1 {
		t.Fatalf("unexpected DM linear result (df=%d): %#v", df1, res1)
	}
	verifyOracleMagic(t, mp1, filepath.Join(mp1, "dm-lin.bin"), magic1, map[string]string{lA: imgA, lB: imgB}, 1)

	// 2. Stacked DM linear on top of MD RAID0
	imgR0, lR0 := createSparseLoop(t, dir, "stack-0.img", 64<<20)
	imgR1, lR1 := createSparseLoop(t, dir, "stack-1.img", 64<<20)
	mdDev := createMD(t, "raid0", 512, "", lR0, lR1)
	mdSectorsStr := runCmd(t, "blockdev", "--getsz", mdDev)
	dmName2 := fmt.Sprintf("fsfp-stack-%d", os.Getpid())
	table2 := fmt.Sprintf("0 %s linear %s 0\n", mdSectorsStr, mdDev)
	dmDev2 := createDM(t, dmName2, table2)
	runCmd(t, "mkfs.ext4", "-q", "-F", dmDev2)
	mp2 := filepath.Join(dir, "mp-dm-r0")
	mountFS(t, dmDev2, mp2)
	magic2 := writePatternFile(t, filepath.Join(mp2, "stacked.bin"), 4<<20, "DMOVERRAID0")
	res2, err := analyzer.New().Analyze(context.Background(), mp2)
	if err != nil {
		t.Fatal(err)
	}
	df2 := statfsUsedBytes(t, mp2)
	if res2.Accuracy != "full" || sumDeviceUsed(res2.Devices) != df2 || len(res2.Devices) != 2 {
		t.Fatalf("unexpected stacked DM->RAID0 result (df=%d): %#v", df2, res2)
	}
	assertAccountingFields(t, res1)
	assertAccountingFields(t, res2)
	verifyOracleMagic(t, mp2, filepath.Join(mp2, "stacked.bin"), magic2, map[string]string{lR0: imgR0, lR1: imgR1}, 1)
}

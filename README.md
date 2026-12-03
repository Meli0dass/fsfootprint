<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/logo.svg">
    <img alt="fsfootprint" src="assets/logo.svg" width="480">
  </picture>

  <p><strong>See the disks behind your filesystem.</strong></p>

  <p>
    <a href="https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml"><img src="https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="https://pkg.go.dev/github.com/Meli0dass/fsfootprint"><img src="https://pkg.go.dev/badge/github.com/Meli0dass/fsfootprint.svg" alt="Go Reference"></a>
    <img src="https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white" alt="Go 1.23+">
    <img src="https://img.shields.io/badge/Platform-Linux-FCC624?logo=linux&logoColor=black" alt="Linux">
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License: Apache-2.0"></a>
  </p>

  <p><strong>English</strong> | <a href="README.zh-CN.md">简体中文</a></p>
</div>

One mountpoint can hide several devices, logical volumes, and RAID mirrors. `fsfootprint` follows a mounted filesystem's allocated space through that stack and reports **which leaf devices carry it, and how much the mirrors add**.

![An illustrative LVM and RAID1 stack: 100 GiB of filesystem usage maps to 70, 70, and 30 GiB on three leaf devices, totaling 170 GiB including the mirror.](assets/usage-map.svg)

*Illustrative values, not a captured scan. Here, 70 GiB of the filesystem's usage maps through a two-member mirror and 30 GiB maps directly: the total is 170 GiB. These are `df`-aligned attributions; MD metadata is excluded.*

## When would I use this?

| Your situation | What to run | What the result tells you |
| :--- | :--- | :--- |
| **You extended an LVM volume onto another PV.** How much of this filesystem's allocated space is on each backing device now? | `sudo fsfootprint -v --show-topology /data` | Per-device allocation before and after `df` alignment, plus the linear/RAID mapping. Use it to inspect the distribution after expansion. |
| **You need to explain the capacity cost of a layered storage stack.** Which portion is mirrored, and where are the copies? | `sudo fsfootprint --show-topology /data` | Primary and mirror footprint, attributed to the leaf devices. Use it to document capacity overhead in a storage review. |
| **You made XFS reflink clones.** Did the filesystem allocate another full set of data blocks? | Save `sudo fsfootprint --json /data` before and after your clone operation. | Compare `scanned_allocated_bytes` and per-device `raw_used_bytes`; shared physical intervals are counted once. Observe a quiet filesystem so unrelated writes do not obscure the comparison. |

**How it fits your toolbox:** `df` reports filesystem usage; `lsblk` describes the device stack; `fsfootprint` attributes that usage through supported layers to individual backing devices. It inspects the current allocation—it does not rebalance a volume or measure I/O load, and its report is not a disk-removal safety check.

**Try it on a mounted `ext4` or `XFS` filesystem backed by supported RAW, LVM linear, or MD RAID0/1/10-near layers:**

```bash
sudo fsfootprint -v --show-topology /data
```

<details>
<summary>Example terminal output and accounting notes</summary>

The following illustrative output shows a simpler two-member RAID1. Run without `-v --show-topology` for this compact table:

```text
Mountpoint:         /mnt/data (ext4 on /dev/md127)
Filesystem used:    10.00 GiB (df -B1)
Scanned allocated:  10.12 GiB (accounting: df-scaled, ~0.99x)
Physical footprint: 20.00 GiB (primary: 10.00 GiB, mirror: 10.00 GiB)
Backing capacity:   100.00 GiB
Accuracy:           full

DEVICE    USED       DEV_SIZE   DATA+META  UNKNOWN    MIRROR     FOOTPRINT%
/dev/sde  10.00 GiB  50.00 GiB  64.00 MiB  9.94 GiB   0 B        50.0%
/dev/sdg  10.00 GiB  50.00 GiB  0 B        0 B        10.00 GiB  50.0%

Notes:
  - filesystem allocated extents mapped through read-only block topology
  - device usage scaled from 10866267914 scanned allocated bytes to 10737418240 statfs used bytes
  - MD superblock and internal bitmap space are not included
```

- **How to read it**: `10.00 GiB` of filesystem usage is attributed to **`20.00 GiB` across the two leaf devices** (`10.00 GiB` primary + `10.00 GiB` mirror), using the `df`-aligned accounting basis.
- **Why `UNKNOWN` appears**: `ext4` `FS_IOC_GETFSMAP` reports regular file extents without inode owners, so `fsfootprint` keeps them conservatively in `UNKNOWN` instead of guessing.
- **Why `df-scaled` appears**: `df` and `GETFSMAP` count filesystem overhead differently; `fsfootprint` records both raw scanned bytes (`raw_used_bytes`) and `df`-normalized bytes (`used_bytes`).

</details>

---

## Quick Start (Download → Verify → Install → Run)

Copy and run on any `x86_64` (`amd64`) or `arm64` Linux host:

```bash
VERSION=v1.0.0
ARCH=amd64   # Change to arm64 on ARM64 servers

curl -fsSLO "https://github.com/Meli0dass/fsfootprint/releases/download/${VERSION}/fsfootprint-${VERSION}-linux-${ARCH}"
curl -fsSLO "https://github.com/Meli0dass/fsfootprint/releases/download/${VERSION}/SHA256SUMS"
sha256sum -c --ignore-missing SHA256SUMS
sudo install -m 0755 "fsfootprint-${VERSION}-linux-${ARCH}" /usr/local/bin/fsfootprint

fsfootprint --version
sudo fsfootprint /data
```

> **Scope note**: Passing a subdirectory (for example `sudo fsfootprint /data/logs`) analyzes the **entire mounted filesystem** containing that path (`/data`), not just that subdirectory. You can also pass a block device path directly (such as `sudo fsfootprint /dev/mapper/vg-data` or `sudo fsfootprint /dev/md127`).

### Alternative Install Options

- **Go toolchain (`Go 1.23+`)**:
  ```bash
  go install github.com/Meli0dass/fsfootprint/cmd/fsfootprint@v1.0.0
  ```
- **Build from source**:
  ```bash
  git clone https://github.com/Meli0dass/fsfootprint.git
  cd fsfootprint
  make build
  sudo make install          # Installs to /usr/local/bin/fsfootprint (override with PREFIX=/usr)
  ```
- **Offline / minimal containers**: Release binaries are statically linked (`CGO_ENABLED=0`) and invoke no external tools (`dmsetup`/`mdadm` are not required at runtime).

---

## V1 Support Matrix

- **Filesystems**: `ext4`, `XFS` (via `FS_IOC_GETFSMAP` physical extent scanning, with `reflink` shared-extent deduplication and `FMH_OF_DEV_T` device filtering)
- **Block Device Layers** (arbitrary recursive stacking, read-only):
  - `RAW` physical disks and partitions
  - `DM linear` / `LVM linear` (single-segment and multi-PV spanned tables via `/dev/mapper/control` `DM_TABLE_STATUS`; fails closed on non-`linear` targets without echoing target parameters)
  - `MD RAID0` (equal-size and unequal-size strip-zone mapping, `original` / `alternate` layouts)
  - `MD RAID1` (separates primary data from `mirror` replicas)
  - `MD RAID10 near` (`far_copies=1`, `far_offset=0`, supporting even/odd member counts and degraded arrays)
- **Verification Evidence**: See [Verification Matrix](docs/verification-matrix.md) and [GitHub Actions CI](https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml) (`integration` job runs strict loop-device tests with `FSFOOTPRINT_STRICT_INTEGRATION=1` and backing-image magic-byte oracle checks on every push to `main`).

### Requirements & Least-Privilege Execution

- **OS & Kernel**: Linux with `FS_IOC_GETFSMAP` support on the target filesystem.
- **Privileges**: `root` or `CAP_SYS_ADMIN` (for read-only `FS_IOC_GETFSMAP` and `/dev/mapper/control` queries). To grant `CAP_SYS_ADMIN` without full `sudo` (still a privileged Linux capability; restrict executable access to trusted operators):
  ```bash
  sudo setcap cap_sys_admin+ep /usr/local/bin/fsfootprint
  ```

---

## Accounting Model: Raw Scan vs. `df`-Aligned

`fsfootprint` distinguishes two numbers rather than hiding the gap:

| Concept | Field (`--json`) | Source |
| :--- | :--- | :--- |
| **Filesystem used** | `filesystem_used_bytes` | `statfs` (`blocks - bfree`, exact `df -B1` `Used`) |
| **Scanned allocated** | `scanned_allocated_bytes` | Union of non-free extents from `FS_IOC_GETFSMAP` |
| **Raw per-disk mapping** | `devices[].raw_used_bytes` | Physical mapping before `df` alignment |
| **Aligned per-disk share** | `devices[].used_bytes` | Proportionally scaled (`accounting_mode`: `unscaled` or `df-scaled`) |

### Worked Examples (Why Scaling Happens in Both Directions)

1. **`ext4` (typically scaled down, `accounting_mode: df-scaled`)**:
   - `GETFSMAP` includes filesystem internal metadata blocks that `statfs`/`df` excludes.
   - Suppose `GETFSMAP` scans `100 MiB` (`60 MiB` on `sda`, `40 MiB` on `sdb`) while `df -B1` reports `80 MiB` used.
   - `raw_used_bytes` preserves `60 MiB` / `40 MiB`; `used_bytes` scales proportionally (`× 80/100`) to `48 MiB` / `32 MiB` so primary totals match `df -B1`.
2. **`XFS` (often scaled up, `accounting_mode: df-scaled`)**:
   - `XFS` `statfs` excludes the internal log from `blocks`, while deducting in-kernel reserved blocks (reserve pool, per-AG reservations) from `bfree`—so `df` `Used` can exceed raw `GETFSMAP` allocated extents.
   - Suppose `GETFSMAP` scans `200 MiB` on `sda8` (via LVM `linear`) while `df -B1` reports `220 MiB` used.
   - `raw_used_bytes` preserves `200 MiB`; `used_bytes` scales proportionally (`× 220/200`) to `220 MiB` so reserved pool space is attributed across devices.

### What Questions `fsfootprint` Answers (and Doesn't)

- **Good fit**: Explaining which physical disks hold a filesystem's allocated space, how uneven/multi-zone RAID0 or multi-PV LVM distributes usage, and how much extra capacity RAID1/RAID10 mirrors consume.
- **Not designed for**: Historical cumulative disk writes (`iostat`/SMART wear), deleted-but-untrimmed stale disk sectors, MD superblock/bitmap overhead, or unsupported layers (`dm-crypt`, `dm-thin`, LVM `striped`, RAID10 `far`/`offset`, RAID4/5/6—all fail closed with an explicit error).

---

## CLI Options & Automation Contract

> **Automation policy**: Default human-readable text output is designed for terminal reading and sharing. `--bytes` switches text numbers back to raw bytes (`<n> B`) but does not freeze text layout. **Use `--json` (`schema_version: 1`) for all scripts and operators.**

```bash
sudo fsfootprint /data                       # Human-readable summary + table + notes
sudo fsfootprint --format tree /data         # Unicode block-topology usage tree (includes 0 B idle PVs)
sudo fsfootprint --format mermaid /data --output topology.mmd  # Mermaid flowchart LR with usage edges
sudo fsfootprint --format svg /data --output topology.svg      # Standalone dark-forest SVG topology map
sudo fsfootprint -v /data                    # Also show RAW_USED (pre-alignment) and device IDs
sudo fsfootprint --bytes /data               # Raw byte counts in table/tree/mermaid/svg output
sudo fsfootprint --show-topology /data       # Include topology nodes and topology_edges
sudo fsfootprint --show-extents /data        # Include scanned filesystem extents
sudo fsfootprint --json /data                # Stable JSON contract (alias for --format json, schema_version: 1)
sudo fsfootprint --help                      # Show detailed field glossary and examples
man fsfootprint                              # View full manual page after `make install`
```

- **`FOOTPRINT%` column / `of footprint` suffix**: `used_bytes / physical_footprint_bytes × 100%` (denominator is total physical footprint across all leaf devices, not backing capacity and not `reflink` deduplication ratio).
- **`DEV_SIZE` & `Backing capacity`**: Shows the sysfs block capacity of each leaf disk/partition and the sum across all discovered leaf devices (including `0 B` idle PVs).
- **JSON `topology_edges`**: Returned when `--show-topology` (or `fsfootprint.WithTopology()` in Go) is passed; omitted (`omitempty`) by default to keep plain `--json` compact.

<details>
<summary>Example: <code>sudo fsfootprint --format tree /data</code> (mixed LVM over RAID1 + raw + idle PV)</summary>

```text
Mountpoint:         /data (xfs on /dev/mapper/vg-data)
Filesystem used:    100.00 GiB (df -B1)
Scanned allocated:  100.00 GiB (accounting: unscaled)
Physical footprint: 170.00 GiB (primary: 100.00 GiB, mirror: 70.00 GiB)
Backing capacity:   400.00 GiB
Accuracy:           full

/data (xfs)  [100.00 GiB logical -> 170.00 GiB physical footprint]
└── /dev/mapper/vg-data (dm linear)
    ├── /dev/md1 (md raid1)  70.00 GiB (primary)
    │   ├── /dev/sda (raw, 100.00 GiB)  70.00 GiB (primary, 41.2% of footprint)
    │   └── /dev/sdb (raw, 100.00 GiB)  70.00 GiB (mirror, 41.2% of footprint)
    ├── /dev/sdc (raw, 100.00 GiB)  30.00 GiB (primary, 17.6% of footprint)
    └── /dev/sdd (raw, 100.00 GiB)  0 B (unallocated, 0.0% of footprint)
```

</details>

<details>
<summary>Example: <code>sudo fsfootprint --json /mnt/data</code> (<code>schema_version: 1</code>)</summary>

```json
{
  "schema_version": 1,
  "mountpoint": "/mnt/data",
  "filesystem_used_bytes": 409600,
  "scanned_allocated_bytes": 491520,
  "accounting_mode": "df-scaled",
  "filesystem": {
    "mountpoint": "/mnt/data",
    "type": "ext4",
    "source": "/dev/md127",
    "device": "9:127"
  },
  "logical_allocated_bytes": 409600,
  "physical_data_bytes": 409600,
  "redundancy_bytes": 409600,
  "physical_footprint_bytes": 819200,
  "physical_capacity_bytes": 107374182400,
  "accuracy": "full",
  "warnings": [
    "filesystem allocated extents mapped through read-only block topology",
    "device usage scaled from 491520 scanned allocated bytes to 409600 statfs used bytes",
    "MD superblock and internal bitmap space are not included"
  ],
  "devices": [
    {
      "device": "/dev/sde",
      "used_bytes": 409600,
      "raw_used_bytes": 491520,
      "size_bytes": 53687091200,
      "data_bytes": 0,
      "metadata_bytes": 40960,
      "mirror_bytes": 0,
      "parity_bytes": 0,
      "unknown_bytes": 368640
    },
    {
      "device": "/dev/sdg",
      "used_bytes": 409600,
      "raw_used_bytes": 491520,
      "size_bytes": 53687091200,
      "data_bytes": 0,
      "metadata_bytes": 0,
      "mirror_bytes": 409600,
      "parity_bytes": 0,
      "unknown_bytes": 0
    }
  ]
}
```

</details>

---

## Usage as a Go Library

The root package `github.com/Meli0dass/fsfootprint` exposes a stable, read-only Go API without leaking `internal/` packages:

```bash
go get github.com/Meli0dass/fsfootprint@v1.0.0
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/Meli0dass/fsfootprint"
)

func main() {
	res, err := fsfootprint.Analyze(
		context.Background(),
		"/mnt/data", // Accepts a mountpoint, nested path, or block device (e.g. /dev/md127)
		fsfootprint.WithTopology(),
		fsfootprint.WithExtents(),
	)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("mount=%s df=%d scanned=%d (%s) footprint=%d capacity=%d accuracy=%s\n",
		res.Mountpoint, res.FilesystemUsedBytes, res.ScannedAllocatedBytes,
		res.AccountingMode, res.PhysicalFootprintBytes, res.PhysicalCapacityBytes, res.Accuracy)
	for _, dev := range res.Devices {
		fmt.Printf("  %s: used=%d raw=%d size=%d mirror=%d unknown=%d\n",
			dev.Device, dev.UsedBytes, dev.RawUsedBytes, dev.SizeBytes, dev.MirrorBytes, dev.UnknownBytes)
	}
}
```

---

## Development & Testing

```bash
make help                                 # List all build and debug targets
make check                                # Format check + host/Linux go vet + unit tests
make build                                # Build binary for the current host into bin/
make build-linux VERSION=v1.0.0           # Cross-compile Linux binary into dist/ (set ARCH=arm64 if needed)
make build-linux-debug                    # Cross-compile unoptimized Linux binary for debugging
```

Run privileged loop-device integration tests on a Linux `root` host (uses temporary sparse files only; never touches real disks):

```bash
FSFOOTPRINT_STRICT_INTEGRATION=1 go test -tags integration -v ./test/integration/...
```

Licensed under Apache-2.0. Contributions follow DCO (see [CONTRIBUTING.md](CONTRIBUTING.md)).

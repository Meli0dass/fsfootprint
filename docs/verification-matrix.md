# Verification Matrix

`fsfootprint` verifies block mapping accuracy against live Linux kernels—not mocks alone—using temporary sparse loop devices and direct backing-image magic-byte oracle checks (`FS_IOC_FIEMAP` physical offset -> `fsfootprint` recursive mapper -> `pread` verification on the underlying loop image file).

## Strict Integration Policy

- In CI (`integration` job in [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)), privileged tests run only on trusted `push` to `main` and manual `workflow_dispatch` triggers (never on pull requests).
- `FSFOOTPRINT_STRICT_INTEGRATION=1` is enforced in CI so missing root privileges or required storage tools fail the run rather than silently skipping scenarios.
- All loop tests isolate themselves in temporary sparse files and tear down mounts, DM tables, MD arrays, and loop attachments in `t.Cleanup`.

## Verified Scenario Matrix

| Scenario | Filesystem | Block Stack | Verification Oracle | Status |
| :--- | :--- | :--- | :--- | :--- |
| `TestIntegrationRawExt4AndXFSReflink` (ext4) | `ext4` | `RAW` loop disk | `df -B1` alignment + `FIEMAP` backing magic | Required, Executed |
| `TestIntegrationRawExt4AndXFSReflink` (XFS reflink) | `XFS` (`rmapbt=1, reflink=1`) | `RAW` loop disk | Differential shared-extent dedup (<=2 MiB delta for 3x8 MiB clones) + `df -B1` | Required, Executed |
| `TestIntegrationMDRAID0EqualAndUnequalWithOracle` | `ext4` | `MD RAID0` 3-disk unequal (`64M/96M/128M`, 512K chunk) + device-path lookup | Multi-zone `df -B1` sum + `FIEMAP` backing magic | Required, Executed |
| `TestIntegrationMDRAID1WithOracle` | `ext4` | `MD RAID1` 2-disk mirror | `RedundancyBytes == dfUsed`, `PhysicalTotalBytes == 2*dfUsed` + 2-copy `FIEMAP` magic | Required, Executed |
| `TestIntegrationMDRAID10Near3And4DisksWithOracle` | `ext4` | `MD RAID10` `n2` (3-disk odd & 4-disk even) | `PhysicalTotalBytes == 2*dfUsed` + 2-copy `FIEMAP` magic | Required, Executed |
| `TestIntegrationDMLinearAndStackedOverRAID0WithOracle` (multi-PV) | `ext4` | `DM linear` (2 segments across 2 loops) + device-path lookup | `df -B1` sum + `FIEMAP` backing magic | Required, Executed |
| `TestIntegrationDMLinearAndStackedOverRAID0WithOracle` (stacked) | `ext4` | `DM linear` over `MD RAID0` | Recursive mapping, `df -B1` sum + `FIEMAP` backing magic | Required, Executed |

## Observed Environments

### 1. GitHub Actions CI (`ubuntu-latest`)

- Automated on every `push` to `main`: [GitHub Actions CI](https://github.com/Meli0dass/fsfootprint/actions/workflows/ci.yml)
- Observed runner fingerprint: `Linux 7.0.0-1018-aws x86_64`, `mdadm 4.5`, `dmsetup 1.02.205 / driver 4.50.0`, `xfsprogs 6.18.0`, `e2fsprogs 1.47.2`.
- Runs `gofmt -l .`, `go test -race ./...`, `go vet ./...`, `linux/amd64` & `linux/arm64` builds, and `FSFOOTPRINT_STRICT_INTEGRATION=1` loop integration tests (`TestIntegrationEnvironmentFingerprint` logs exact `uname -r`, `mdadm`, `dmsetup`, `mkfs.xfs`, and `mkfs.ext4` versions on each run).

### 2. Sanitized Candidate Linux Host (Read-only & Isolated Loop Validation)

- **Kernel**: `Linux 5.15.x x86_64` (`xfsprogs 5.14.2`, `device-mapper 1.02.185 / driver 4.45.0`)
- **Read-only host inspections**:
  - `LVM linear` (`dm-0` -> partition) + `XFS` (`accounting_mode: df-scaled`, upward scaling for XFS reserved blocks)
  - `RAW` partitions + `XFS` (`rmapbt=0`, `reflink=1`)
  - `MD RAID0` 4-disk + `ext4` (`sync_action` absent when idle)
- **Isolated loop suite**: All 5 integration test groups (`FSFOOTPRINT_STRICT_INTEGRATION=1`) executed and passed on sparse loop files without touching host disks.

## Not Yet Covered

- `linux/arm64` runtime execution on real ARM64 Linux hardware (currently cross-compiled and vetted only).
- `XFS` external log/realtime devices on live mounts.
- Unsupported layers that fail closed by design in V1: `MD RAID4/5/6`, `RAID10 far/offset`, `LVM striped`, `dm-crypt`, `dm-thin`, `Btrfs`, `F2FS`.

## Reproducing Locally

On a Linux `root` host with `Go 1.23+`, `losetup`, `mdadm`, `dmsetup`, `e2fsprogs`, and `xfsprogs`:

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -tags integration -c -o /tmp/integration.test ./test/integration
sudo FSFOOTPRINT_STRICT_INTEGRATION=1 /tmp/integration.test -test.v
```

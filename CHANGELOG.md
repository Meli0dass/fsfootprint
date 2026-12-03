# Changelog

## v1.0.0 (2026-12-01)

### Features
- **DM / LVM linear**: Read-only `/dev/mapper/control` `DM_TABLE_STATUS` ioctl parsing for single-segment and multi-PV spanned `linear` tables with arbitrary recursive stacking over MD/RAW; fails closed on non-`linear` targets without exposing target parameters.
- **MD RAID10 near**: Full `near_copies` mapping (supporting both even and odd member counts and degraded arrays), preserving `sysfs` `layout` bit encoding and rejecting `far`/`offset` layouts.
- **XFS enhancements**: Physical interval deduplication (`reflink` shared extents counted once), `FMH_OF_DEV_T` primary data device filtering, and bidirectional proportional `statfs` alignment.
- **Transparent accounting**: Exposes `scanned_allocated_bytes`, `accounting_mode` (`unscaled` / `df-scaled`), and per-device `raw_used_bytes` alongside `df`-aligned `used_bytes`.
- **Human-readable CLI & stable JSON/SDK**: Default unit-formatted summary (`Physical footprint`, `Backing capacity`) and device table (`DEVICE`, `USED`, `DEV_SIZE`, `DATA+META`, `UNKNOWN`, `MIRROR`, `FOOTPRINT%`) plus `Notes`; `--format table|tree|json|mermaid|svg` and `--output`; `--bytes` for raw byte text values; `--json` (`schema_version: 1`) for automation; detailed `--help` and `man/fsfootprint.1`; block device path resolution (`/dev/md127`, `/dev/mapper/...`); public root Go package `github.com/Meli0dass/fsfootprint`.
- **Strict CI & loop integration tests**: Loop-device integration suite in `test/integration` with underlying loop-image magic-byte oracle verification, enforced in CI (`FSFOOTPRINT_STRICT_INTEGRATION=1`) on `main` pushes; multi-arch (`linux/amd64`, `linux/arm64`) release workflow.

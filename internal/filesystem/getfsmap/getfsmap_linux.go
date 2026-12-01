//go:build linux

// SPDX-License-Identifier: Apache-2.0
package getfsmap

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

const (
	// FS_IOC_GETFSMAP is _IOWR('X', 59, struct fsmap_head).
	fsIocGetFsMap     = uintptr((3 << 30) | ('X' << 8) | (59 << 0) | (fsmapHeadSize << 16))
	fmhOfDevT         = uint32(0x1)
	fmrOfSpecialOwner = uint32(0x10)
	fmrOfLast         = uint32(0x20)
	fmrOwnFree        = uint64(0x0000000000000001) // FMR_OWNER(0, 1)
	fmrOwnUnknown     = uint64(0x0000000000000002) // FMR_OWNER(0, 2)
	fmrOwnMeta        = uint64(0x0000000000000003) // FMR_OWNER(0, 3)
)

type Scanner struct{}

func (Scanner) UsedBytes(ctx context.Context, path string) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, fmt.Errorf("stat filesystem %q: %w", path, err)
	}
	if stat.Blocks < stat.Bfree {
		return 0, fmt.Errorf("filesystem statistics for %q have free blocks greater than total blocks", path)
	}
	blockSize := stat.Frsize
	if blockSize <= 0 {
		blockSize = stat.Bsize
	}
	if blockSize <= 0 {
		return 0, fmt.Errorf("filesystem statistics for %q have invalid block size %d", path, blockSize)
	}
	usedBlocks := stat.Blocks - stat.Bfree
	if usedBlocks > ^uint64(0)/uint64(blockSize) {
		return 0, fmt.Errorf("filesystem used byte count overflows for %q", path)
	}
	return usedBlocks * uint64(blockSize), nil
}

func (Scanner) Scan(ctx context.Context, path string) ([]model.Extent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open filesystem %q: %w", path, err)
	}
	defer f.Close()
	var st syscall.Stat_t
	var targetDevID model.DeviceID
	if err := syscall.Stat(path, &st); err == nil {
		targetDevID = decodeDevT(uint32(st.Dev))
	}

	var result []model.Extent
	lowKey := make([]byte, fsmapRecordSize)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buf := newQueryBuffer(lowKey)
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), fsIocGetFsMap, uintptr(unsafe.Pointer(&buf[0])))
		if errno != 0 {
			return nil, fmt.Errorf("FS_IOC_GETFSMAP %q: %w", path, errno)
		}
		oflags := binary.LittleEndian.Uint32(buf[4:8])
		count := int(binary.LittleEndian.Uint32(buf[12:16])) // fmh_entries
		if count > maxRecords {
			return nil, fmt.Errorf("kernel returned invalid fsmap count %d", count)
		}
		for i := 0; i < count; i++ {
			base := fsmapHeadSize + i*fsmapRecordSize
			devNum := binary.LittleEndian.Uint32(buf[base : base+4])
			flags := binary.LittleEndian.Uint32(buf[base+4 : base+8])
			physical := binary.LittleEndian.Uint64(buf[base+8 : base+16])
			owner := binary.LittleEndian.Uint64(buf[base+16 : base+24])
			length := binary.LittleEndian.Uint64(buf[base+32 : base+40])
			copy(lowKey, buf[base:base+fsmapRecordSize])
			if oflags&fmhOfDevT != 0 && targetDevID != "" && devNum != 0 && decodeDevT(devNum) != targetDevID {
				if flags&fmrOfLast != 0 {
					return normalizeExtents(result), nil
				}
				continue
			}
			if length == 0 || owner == fmrOwnFree {
				if flags&fmrOfLast != 0 {
					return normalizeExtents(result), nil
				}
				continue
			}
			var kind model.ExtentKind
			if flags&fmrOfSpecialOwner != 0 {
				switch owner {
				case fmrOwnMeta:
					kind = model.ExtentMetadata
				case fmrOwnUnknown:
					kind = model.ExtentUnknown
				default:
					kind = model.ExtentMetadata
				}
			} else {
				kind = model.ExtentData
			}
			result = append(result, model.Extent{Device: model.DeviceID(path), OffsetBytes: physical, LengthBytes: length, Kind: kind, Owner: fmt.Sprintf("%d", owner)})
			if flags&fmrOfLast != 0 {
				return normalizeExtents(result), nil
			}
		}
		if count == 0 || count < maxRecords {
			break
		}
	}
	return normalizeExtents(result), nil
}

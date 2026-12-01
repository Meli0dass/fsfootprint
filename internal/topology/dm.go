// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

const (
	dmIoctlSize          = 312
	dmTargetSpecSize     = 40
	dmFlagSuspend        = uint32(1 << 1)
	dmFlagStatusTable    = uint32(1 << 4)
	dmFlagActivePresent  = uint32(1 << 5)
	dmFlagBufferFull     = uint32(1 << 8)
	dmFlagNoFlush        = uint32(1 << 11)
	dmTableStatusIoctl   = uintptr((3 << 30) | (dmIoctlSize << 16) | (0xfd << 8) | 12)
	dmInitialBufferBytes = 16384
	dmMaxBufferBytes     = 4 << 20
)

func hugeEncodeDev(major, minor uint32) uint64 {
	return uint64(minor&0xff) | (uint64(major&0xfff) << 8) | (uint64(minor&^uint32(0xff)) << 12)
}

func parseMajorMinor(id model.DeviceID) (uint32, uint32, error) {
	parts := strings.Split(string(id), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid device id %q", id)
	}
	maj, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid major in %q: %w", id, err)
	}
	min, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid minor in %q: %w", id, err)
	}
	return uint32(maj), uint32(min), nil
}

// decodeDMTableStatus parses a DM_TABLE_STATUS response buffer. Non-linear targets
// stop before reading parameter strings to avoid exposing sensitive parameters.
func decodeDMTableStatus(buf []byte, resolveDev func(string) (model.DeviceID, error)) ([]model.DMSegment, bool, error) {
	if len(buf) < dmIoctlSize {
		return nil, false, fmt.Errorf("short DM ioctl buffer (%d bytes)", len(buf))
	}
	dataSize := int(binary.LittleEndian.Uint32(buf[12:16]))
	dataStart := int(binary.LittleEndian.Uint32(buf[16:20]))
	targetCount := int(binary.LittleEndian.Uint32(buf[20:24]))
	flags := binary.LittleEndian.Uint32(buf[28:32])
	suspended := flags&dmFlagSuspend != 0
	if flags&dmFlagActivePresent == 0 || targetCount == 0 {
		return nil, suspended, nil
	}
	if dataSize > len(buf) || dataStart < dmIoctlSize || dataStart > dataSize {
		return nil, suspended, fmt.Errorf("invalid DM table bounds (data_start=%d data_size=%d)", dataStart, dataSize)
	}

	segments := make([]model.DMSegment, 0, targetCount)
	offset := dataStart
	for i := 0; i < targetCount; i++ {
		if offset < dataStart || offset+dmTargetSpecSize > dataSize {
			return nil, suspended, fmt.Errorf("invalid DM target spec offset %d", offset)
		}
		sectorStart := binary.LittleEndian.Uint64(buf[offset : offset+8])
		sectorLen := binary.LittleEndian.Uint64(buf[offset+8 : offset+16])
		nextOffset := binary.LittleEndian.Uint32(buf[offset+20 : offset+24])
		targetType := cString(buf[offset+24 : offset+40])
		if sectorStart > ^uint64(0)/512 || sectorLen > ^uint64(0)/512 {
			return nil, suspended, fmt.Errorf("DM segment overflows bytes")
		}
		seg := model.DMSegment{
			StartBytes:  sectorStart * 512,
			LengthBytes: sectorLen * 512,
			Target:      targetType,
		}
		if targetType == "linear" {
			paramStart := offset + dmTargetSpecSize
			paramEnd := dataSize
			if i+1 < targetCount {
				nextAbs := dataStart + int(nextOffset)
				if nextAbs <= offset || nextAbs > dataSize {
					return nil, suspended, fmt.Errorf("invalid next DM target offset %d", nextOffset)
				}
				paramEnd = nextAbs
			}
			if paramStart > paramEnd {
				return nil, suspended, fmt.Errorf("invalid DM linear parameter bounds")
			}
			params := cString(buf[paramStart:paramEnd])
			devID, devStartBytes, err := parseLinearParams(params, resolveDev)
			if err != nil {
				return nil, suspended, err
			}
			seg.Device = devID
			seg.DeviceStartBytes = devStartBytes
		}
		segments = append(segments, seg)
		if i+1 < targetCount {
			nextAbs := dataStart + int(nextOffset)
			if nextAbs <= offset || nextAbs > dataSize {
				return nil, suspended, fmt.Errorf("invalid next DM target offset %d", nextOffset)
			}
			offset = nextAbs
		}
	}
	return segments, suspended, nil
}

func parseLinearParams(params string, resolveDev func(string) (model.DeviceID, error)) (model.DeviceID, uint64, error) {
	fields := strings.Fields(params)
	if len(fields) < 2 {
		return "", 0, fmt.Errorf("invalid DM linear parameters")
	}
	devToken := fields[0]
	startSector, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("invalid DM linear start sector: %w", err)
	}
	if startSector > ^uint64(0)/512 {
		return "", 0, fmt.Errorf("DM linear start sector overflows bytes")
	}
	var devID model.DeviceID
	if strings.Contains(devToken, ":") && !strings.Contains(devToken, "/") {
		if _, _, err := parseMajorMinor(model.DeviceID(devToken)); err != nil {
			return "", 0, err
		}
		devID = model.DeviceID(devToken)
	} else if resolveDev != nil {
		devID, err = resolveDev(devToken)
		if err != nil {
			return "", 0, err
		}
	} else {
		return "", 0, fmt.Errorf("cannot resolve DM linear device %q", devToken)
	}
	return devID, startSector * 512, nil
}

func cString(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}

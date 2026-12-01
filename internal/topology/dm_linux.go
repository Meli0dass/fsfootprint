//go:build linux

// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func (d SysfsDiscoverer) readDM(id model.DeviceID, dmBase string) (*model.DMInfo, error) {
	name, _ := readText(filepath.Join(dmBase, "name"))
	uuid, _ := readText(filepath.Join(dmBase, "uuid"))
	suspendedVal, _ := readText(filepath.Join(dmBase, "suspended"))
	segments, suspended, err := readDMTable(id)
	if err != nil {
		return nil, fmt.Errorf("read DM table for %s (%s): %w", id, name, err)
	}
	return &model.DMInfo{
		Name:      name,
		UUID:      uuid,
		Suspended: suspended || suspendedVal == "1",
		Segments:  segments,
	}, nil
}

func readDMTable(id model.DeviceID) ([]model.DMSegment, bool, error) {
	maj, min, err := parseMajorMinor(id)
	if err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile("/dev/mapper/control", os.O_RDWR, 0)
	if err != nil {
		return nil, false, fmt.Errorf("open /dev/mapper/control: %w", err)
	}
	defer f.Close()

	devNum := hugeEncodeDev(maj, min)
	bufSize := dmInitialBufferBytes
	for bufSize <= dmMaxBufferBytes {
		buf := make([]byte, bufSize)
		binary.LittleEndian.PutUint32(buf[0:4], 4)
		binary.LittleEndian.PutUint32(buf[4:8], 0)
		binary.LittleEndian.PutUint32(buf[8:12], 0)
		binary.LittleEndian.PutUint32(buf[12:16], uint32(bufSize))
		binary.LittleEndian.PutUint32(buf[16:20], dmIoctlSize)
		binary.LittleEndian.PutUint32(buf[28:32], dmFlagStatusTable|dmFlagNoFlush)
		binary.LittleEndian.PutUint64(buf[40:48], devNum)

		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), dmTableStatusIoctl, uintptr(unsafe.Pointer(&buf[0])))
		if errno != 0 {
			clear(buf)
			return nil, false, fmt.Errorf("DM_TABLE_STATUS %s: %w", id, errno)
		}
		flags := binary.LittleEndian.Uint32(buf[28:32])
		if flags&dmFlagBufferFull != 0 {
			clear(buf)
			bufSize *= 2
			continue
		}
		segments, suspended, parseErr := decodeDMTableStatus(buf, deviceIDForPath)
		clear(buf)
		return segments, suspended, parseErr
	}
	return nil, false, fmt.Errorf("DM_TABLE_STATUS buffer exceeded %d bytes for %s", dmMaxBufferBytes, id)
}

func deviceIDForPath(path string) (model.DeviceID, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return "", fmt.Errorf("stat device %q: %w", path, err)
	}
	rdev := uint64(st.Rdev)
	maj := (rdev >> 8) & 0xfff
	min := (rdev & 0xff) | ((rdev >> 12) & 0xfff00)
	return model.DeviceID(fmt.Sprintf("%d:%d", maj, min)), nil
}

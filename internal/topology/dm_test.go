// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

func buildTestDMStatusBuffer(flags uint32, specs []struct {
	start  uint64
	length uint64
	target string
	params string
}) []byte {
	const dataStart = dmIoctlSize
	buf := make([]byte, 4096)
	binary.LittleEndian.PutUint32(buf[0:4], 4)
	binary.LittleEndian.PutUint32(buf[16:20], dataStart)
	binary.LittleEndian.PutUint32(buf[20:24], uint32(len(specs)))
	binary.LittleEndian.PutUint32(buf[28:32], flags)

	cursor := dataStart
	for i, s := range specs {
		binary.LittleEndian.PutUint64(buf[cursor:cursor+8], s.start)
		binary.LittleEndian.PutUint64(buf[cursor+8:cursor+16], s.length)
		copy(buf[cursor+24:cursor+40], s.target)
		pStart := cursor + dmTargetSpecSize
		copy(buf[pStart:], s.params)
		pEnd := pStart + len(s.params) + 1
		alignedEnd := (pEnd + 7) &^ 7
		if i+1 < len(specs) {
			// next is relative to dataStart in DM_TABLE_STATUS.
			binary.LittleEndian.PutUint32(buf[cursor+20:cursor+24], uint32(alignedEnd-dataStart))
		}
		cursor = alignedEnd
	}
	binary.LittleEndian.PutUint32(buf[12:16], uint32(cursor))
	return buf[:cursor]
}

func TestDecodeDMTableStatusMultiLinear(t *testing.T) {
	buf := buildTestDMStatusBuffer(dmFlagActivePresent, []struct {
		start  uint64
		length uint64
		target string
		params string
	}{
		{start: 0, length: 1024, target: "linear", params: "8:8 2048"},
		{start: 1024, length: 2048, target: "linear", params: "/dev/sdb1 4096"},
	})
	segs, suspended, err := decodeDMTableStatus(buf, func(p string) (model.DeviceID, error) {
		if p == "/dev/sdb1" {
			return "8:17", nil
		}
		return "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if suspended {
		t.Fatal("expected suspended=false")
	}
	if len(segs) != 2 {
		t.Fatalf("got %d segments, want 2", len(segs))
	}
	if segs[0].Device != "8:8" || segs[0].StartBytes != 0 || segs[0].LengthBytes != 1024*512 || segs[0].DeviceStartBytes != 2048*512 {
		t.Fatalf("unexpected seg[0]: %#v", segs[0])
	}
	if segs[1].Device != "8:17" || segs[1].StartBytes != 1024*512 || segs[1].LengthBytes != 2048*512 || segs[1].DeviceStartBytes != 4096*512 {
		t.Fatalf("unexpected seg[1]: %#v", segs[1])
	}
}

func TestDecodeDMTableStatusSkipsNonLinearParams(t *testing.T) {
	secret := "SUPER_SECRET_HEX_KEY_DO_NOT_LEAK"
	buf := buildTestDMStatusBuffer(dmFlagActivePresent|dmFlagSuspend, []struct {
		start  uint64
		length uint64
		target string
		params string
	}{
		{start: 0, length: 512, target: "crypt", params: "aes-xts-plain64 " + secret + " 0 8:8 4096"},
	})
	segs, suspended, err := decodeDMTableStatus(buf, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !suspended {
		t.Fatal("expected suspended=true")
	}
	if len(segs) != 1 || segs[0].Target != "crypt" || segs[0].Device != "" {
		t.Fatalf("unexpected non-linear segment: %#v", segs)
	}
	if strings.Contains(segs[0].Target, secret) || string(segs[0].Device) == secret {
		t.Fatal("crypt parameters leaked into segment")
	}
}

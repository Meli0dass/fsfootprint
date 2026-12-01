// SPDX-License-Identifier: Apache-2.0
package getfsmap

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestNewQueryBufferKeepsReservedInputFieldsZero(t *testing.T) {
	lowKey := bytes.Repeat([]byte{0x5a}, fsmapRecordSize)
	buf := newQueryBuffer(lowKey)

	if got, want := len(buf), fsmapHeadSize+maxRecords*fsmapRecordSize; got != want {
		t.Fatalf("buffer length = %d, want %d", got, want)
	}
	if got := binary.LittleEndian.Uint32(buf[8:12]); got != maxRecords {
		t.Fatalf("fmh_count = %d, want %d", got, maxRecords)
	}
	if !bytes.Equal(buf[64:128], lowKey) {
		t.Fatal("low key was not copied")
	}

	highKey := buf[128:192]
	if got := binary.LittleEndian.Uint32(highKey[0:4]); got != ^uint32(0) {
		t.Fatalf("high key device = %#x, want max uint32", got)
	}
	for _, field := range []struct {
		name       string
		start, end int
	}{
		{name: "physical", start: 8, end: 16},
		{name: "owner", start: 16, end: 24},
		{name: "offset", start: 24, end: 32},
	} {
		if got := binary.LittleEndian.Uint64(highKey[field.start:field.end]); got != ^uint64(0) {
			t.Fatalf("high key %s = %#x, want max uint64", field.name, got)
		}
	}
	if !bytes.Equal(highKey[4:8], make([]byte, 4)) {
		t.Fatal("high key flags must be zero")
	}
	if !bytes.Equal(highKey[32:64], make([]byte, 32)) {
		t.Fatal("high key length and reserved fields must be zero")
	}
}

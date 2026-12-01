// SPDX-License-Identifier: Apache-2.0
package getfsmap

import "encoding/binary"

const (
	fsmapRecordSize = 64
	fsmapHeadSize   = 192 // scalar header (64) + two fsmap keys (2*64)
	maxRecords      = 256
)

func newQueryBuffer(lowKey []byte) []byte {
	buf := make([]byte, fsmapHeadSize+maxRecords*fsmapRecordSize)
	binary.LittleEndian.PutUint32(buf[8:12], maxRecords) // fmh_count
	copy(buf[64:128], lowKey)                            // low key

	// A maximum high key consists only of the fields used to order mappings.
	// fmr_flags, fmr_length, and fmr_reserved must remain zero for input.
	highKey := buf[128:192]
	binary.LittleEndian.PutUint32(highKey[0:4], ^uint32(0))   // fmr_device
	binary.LittleEndian.PutUint64(highKey[8:16], ^uint64(0))  // fmr_physical
	binary.LittleEndian.PutUint64(highKey[16:24], ^uint64(0)) // fmr_owner
	binary.LittleEndian.PutUint64(highKey[24:32], ^uint64(0)) // fmr_offset
	return buf
}

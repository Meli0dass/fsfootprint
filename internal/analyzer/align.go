// SPDX-License-Identifier: Apache-2.0
package analyzer

import (
	"fmt"
	"math/big"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// alignUsage scales physical mappings to the filesystem-level used byte count.
// The two views can differ in both directions: GETFSMAP may include metadata
// that statfs/df does not count as used (ext4 overhead, the XFS internal log),
// while XFS statfs also counts in-kernel reserved blocks (reserve pool, per-AG
// reservations) that GETFSMAP reports as free. Scaling keeps the block-topology
// distribution while making the public device totals add up to df exactly.
func alignUsage(usage []model.DeviceUsage, scanned, filesystemUsed uint64) ([]model.DeviceUsage, error) {
	result := make([]model.DeviceUsage, len(usage))
	copy(result, usage)
	for i := range result {
		result[i].RawUsedBytes = usage[i].TotalBytes
	}
	if scanned == 0 {
		if filesystemUsed != 0 {
			return nil, fmt.Errorf("filesystem reports %d used bytes but no allocated extents were scanned", filesystemUsed)
		}
		return result, nil
	}
	if filesystemUsed == scanned {
		return result, nil
	}

	for i := range result {
		result[i].DataBytes = scale(result[i].DataBytes, filesystemUsed, scanned)
		result[i].MetadataBytes = scale(result[i].MetadataBytes, filesystemUsed, scanned)
		result[i].MirrorBytes = scale(result[i].MirrorBytes, filesystemUsed, scanned)
		result[i].ParityBytes = scale(result[i].ParityBytes, filesystemUsed, scanned)
		result[i].UnknownBytes = scale(result[i].UnknownBytes, filesystemUsed, scanned)
		result[i].TotalBytes = result[i].DataBytes + result[i].MetadataBytes + result[i].MirrorBytes + result[i].ParityBytes + result[i].UnknownBytes
		result[i].UsedBytes = result[i].TotalBytes
	}

	desiredTotal := scale(sumUsage(usage), filesystemUsed, scanned)
	var actualTotal uint64
	for _, item := range result {
		if ^uint64(0)-actualTotal < item.TotalBytes {
			return nil, fmt.Errorf("aligned device usage overflows")
		}
		actualTotal += item.TotalBytes
	}
	if desiredTotal > actualTotal && len(result) > 0 {
		result[0].UnknownBytes += desiredTotal - actualTotal
		result[0].TotalBytes = desiredTotal - (actualTotal - result[0].TotalBytes)
		result[0].UsedBytes = result[0].TotalBytes
	} else if desiredTotal != actualTotal {
		delta := desiredTotal - actualTotal
		if actualTotal > desiredTotal {
			delta = actualTotal - desiredTotal
		}
		return nil, fmt.Errorf("aligned device usage differs by %d bytes", delta)
	}
	return result, nil
}

// alignEdges mirrors alignUsage's proportional df-scaling per topology hop while
// preserving RawUsedBytes. Unlike leaf DeviceUsage, remainder bytes are not
// injected into an arbitrary edge because edges span multiple topology layers.
func alignEdges(edges []model.TopologyEdge, scanned, filesystemUsed uint64) []model.TopologyEdge {
	if len(edges) == 0 {
		return nil
	}
	result := make([]model.TopologyEdge, len(edges))
	copy(result, edges)
	for i := range result {
		result[i].RawUsedBytes = edges[i].UsedBytes
	}
	if scanned == 0 || filesystemUsed == scanned {
		return result
	}
	for i := range result {
		result[i].DataBytes = scale(result[i].DataBytes, filesystemUsed, scanned)
		result[i].MetadataBytes = scale(result[i].MetadataBytes, filesystemUsed, scanned)
		result[i].MirrorBytes = scale(result[i].MirrorBytes, filesystemUsed, scanned)
		result[i].ParityBytes = scale(result[i].ParityBytes, filesystemUsed, scanned)
		result[i].UnknownBytes = scale(result[i].UnknownBytes, filesystemUsed, scanned)
		result[i].UsedBytes = result[i].DataBytes + result[i].MetadataBytes + result[i].MirrorBytes + result[i].ParityBytes + result[i].UnknownBytes
	}
	return result
}

func sumUsage(usage []model.DeviceUsage) uint64 {
	var total uint64
	for _, item := range usage {
		total += item.TotalBytes
	}
	return total
}

func scale(value, numerator, denominator uint64) uint64 {
	if value == 0 || numerator == 0 {
		return 0
	}
	var product big.Int
	product.SetUint64(value)
	product.Mul(&product, new(big.Int).SetUint64(numerator))
	product.Quo(&product, new(big.Int).SetUint64(denominator))
	if !product.IsUint64() {
		return ^uint64(0)
	}
	return product.Uint64()
}

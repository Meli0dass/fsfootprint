// SPDX-License-Identifier: Apache-2.0
package model

// DeviceID identifies a block device by a stable topology-local identifier.
type DeviceID string

type DeviceType string

const (
	DeviceRaw DeviceType = "raw"
	DeviceMD  DeviceType = "md"
	DeviceDM  DeviceType = "dm"
)

type ExtentKind string

const (
	ExtentData     ExtentKind = "data"
	ExtentMetadata ExtentKind = "metadata"
	ExtentUnknown  ExtentKind = "unknown"
)

// Extent uses byte offsets throughout the pipeline. For filesystem scanners,
// OffsetBytes is the physical offset reported by the filesystem UAPI.
type Extent struct {
	Device      DeviceID   `json:"device"`
	OffsetBytes uint64     `json:"offset_bytes"`
	LengthBytes uint64     `json:"length_bytes"`
	Kind        ExtentKind `json:"kind"`
	Owner       string     `json:"owner,omitempty"`
}

type PhysicalRole string

const (
	RoleData     PhysicalRole = "data"
	RoleMirror   PhysicalRole = "mirror"
	RoleParity   PhysicalRole = "parity"
	RoleMetadata PhysicalRole = "metadata"
	RoleUnknown  PhysicalRole = "unknown"
)

type MappedExtent struct {
	Device      DeviceID     `json:"device"`
	OffsetBytes uint64       `json:"offset_bytes"`
	LengthBytes uint64       `json:"length_bytes"`
	Role        PhysicalRole `json:"role"`
}

type MapRequest struct {
	Device      DeviceID
	OffsetBytes uint64
	LengthBytes uint64
	Role        PhysicalRole
}

type MDMember struct {
	Device          DeviceID `json:"device"`
	Slot            int      `json:"slot"`
	States          []string `json:"states,omitempty"`
	DataOffsetBytes uint64   `json:"data_offset_bytes"`
	DataSizeBytes   uint64   `json:"data_size_bytes"`
}

type MDInfo struct {
	Level           string     `json:"level"`
	Layout          int        `json:"layout,omitempty"`
	ChunkBytes      uint64     `json:"chunk_bytes,omitempty"`
	RaidDisks       int        `json:"raid_disks"`
	ArrayState      string     `json:"array_state,omitempty"`
	SyncAction      string     `json:"sync_action,omitempty"`
	ReshapePosition string     `json:"reshape_position,omitempty"`
	Members         []MDMember `json:"members,omitempty"`
}

type DMSegment struct {
	StartBytes       uint64   `json:"start_bytes"`
	LengthBytes      uint64   `json:"length_bytes"`
	Target           string   `json:"target"`
	Device           DeviceID `json:"device,omitempty"`
	DeviceStartBytes uint64   `json:"device_start_bytes,omitempty"`
}

type DMInfo struct {
	Name      string      `json:"name,omitempty"`
	UUID      string      `json:"uuid,omitempty"`
	Suspended bool        `json:"suspended,omitempty"`
	Segments  []DMSegment `json:"segments,omitempty"`
}

type BlockDevice struct {
	ID                DeviceID   `json:"id"`
	Name              string     `json:"name"`
	Path              string     `json:"path"`
	Type              DeviceType `json:"type"`
	SizeBytes         uint64     `json:"size_bytes"`
	LogicalBlockBytes uint64     `json:"logical_block_bytes"`
	Children          []DeviceID `json:"children,omitempty"`
	MD                *MDInfo    `json:"md,omitempty"`
	DM                *DMInfo    `json:"dm,omitempty"`
}

type FilesystemInfo struct {
	Mountpoint string   `json:"mountpoint"`
	Type       string   `json:"type"`
	Source     string   `json:"source"`
	Device     DeviceID `json:"device"`
}

type DeviceUsage struct {
	Device        DeviceID `json:"device"`
	UsedBytes     uint64   `json:"used_bytes"`
	RawUsedBytes  uint64   `json:"raw_used_bytes"`
	SizeBytes     uint64   `json:"size_bytes"`
	DataBytes     uint64   `json:"data_bytes"`
	MetadataBytes uint64   `json:"metadata_bytes"`
	MirrorBytes   uint64   `json:"mirror_bytes"`
	ParityBytes   uint64   `json:"parity_bytes"`
	UnknownBytes  uint64   `json:"unknown_bytes"`
	TotalBytes    uint64   `json:"-"`
}

type AnalysisResult struct {
	SchemaVersion          int            `json:"schema_version"`
	Mountpoint             string         `json:"mountpoint"`
	FilesystemUsedBytes    uint64         `json:"filesystem_used_bytes"`
	ScannedAllocatedBytes  uint64         `json:"scanned_allocated_bytes"`
	AccountingMode         string         `json:"accounting_mode"`
	Filesystem             FilesystemInfo `json:"filesystem"`
	LogicalAllocatedBytes  uint64         `json:"logical_allocated_bytes"`
	PhysicalDataBytes      uint64         `json:"physical_data_bytes"`
	RedundancyBytes        uint64         `json:"redundancy_bytes"`
	PhysicalFootprintBytes uint64         `json:"physical_footprint_bytes"`
	PhysicalCapacityBytes  uint64         `json:"physical_capacity_bytes"`
	Accuracy               string         `json:"accuracy"`
	Warnings               []string       `json:"warnings,omitempty"`
	Devices                []DeviceUsage  `json:"devices"`
	Topology               []BlockDevice  `json:"topology,omitempty"`
	TopologyEdges          []TopologyEdge `json:"topology_edges,omitempty"`
	SourceExtents          []Extent       `json:"source_extents,omitempty"`
	Target                 string         `json:"-"`
}

// TopologyEdge records byte-granular usage flowing along one directed parent->child
// block topology hop (both From and To match BlockDevice.ID values in Topology).
type TopologyEdge struct {
	From          DeviceID `json:"from"`
	To            DeviceID `json:"to"`
	UsedBytes     uint64   `json:"used_bytes"`
	RawUsedBytes  uint64   `json:"raw_used_bytes"`
	DataBytes     uint64   `json:"data_bytes"`
	MetadataBytes uint64   `json:"metadata_bytes"`
	MirrorBytes   uint64   `json:"mirror_bytes"`
	ParityBytes   uint64   `json:"parity_bytes"`
	UnknownBytes  uint64   `json:"unknown_bytes"`
}

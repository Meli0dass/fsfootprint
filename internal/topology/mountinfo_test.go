// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"strings"
	"testing"
)

func TestMountInfoEscapesAndLongestMatch(t *testing.T) {
	input := strings.NewReader("12 1 9:127 / /mnt rw,relatime shared:1 - ext4 /dev/md127 rw\n" +
		"13 12 9:127 /sub /mnt/share\\040storage rw - ext4 /dev/md127 rw\n")
	mounts, err := ParseMountInfo(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := FindMountForPath(mounts, "/mnt/share storage/data")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 13 || got.MountPoint != "/mnt/share storage" || got.Root != "/sub" {
		t.Fatalf("unexpected mount: %#v", got)
	}
}

func TestFindMountRejectsPrefixCollision(t *testing.T) {
	mounts := []Mount{{MountPoint: "/data", Device: "1:1"}}
	if _, err := FindMountForPath(mounts, "/database/file"); err == nil {
		t.Fatal("expected no matching mount")
	}
}

func TestFindMountForDevice(t *testing.T) {
	mounts := []Mount{
		{ID: 1, Device: "9:127", Root: "/", MountPoint: "/mnt/raid", Source: "/dev/md127"},
		{ID: 2, Device: "253:0", Root: "/", MountPoint: "/data", Source: "/dev/mapper/cclinux-data"},
	}
	got, err := FindMountForDevice(mounts, "/dev/md127", "/dev/md127", "9:127")
	if err != nil || got.MountPoint != "/mnt/raid" {
		t.Fatalf("unexpected mount by dev id: %#v, %v", got, err)
	}
	got2, err := FindMountForDevice(mounts, "/dev/mapper/cclinux-data", "/dev/dm-0", "")
	if err != nil || got2.MountPoint != "/data" {
		t.Fatalf("unexpected mount by source path: %#v, %v", got2, err)
	}
	if _, err := FindMountForDevice(mounts, "/dev/sdf", "/dev/sdf", "8:80"); err == nil {
		t.Fatal("expected error for unmounted device")
	}
}

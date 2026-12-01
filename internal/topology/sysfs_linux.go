//go:build linux

// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

type SysfsDiscoverer struct {
	SysRoot string
}

func (d SysfsDiscoverer) Discover(ctx context.Context, root model.DeviceID) (*Topology, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sysRoot := d.SysRoot
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	t := &Topology{Root: root, Devices: make(map[model.DeviceID]model.BlockDevice)}
	if err := d.load(ctx, sysRoot, root, t, map[model.DeviceID]bool{}); err != nil {
		return nil, err
	}
	return t, t.Validate()
}

func (d SysfsDiscoverer) load(ctx context.Context, sysRoot string, id model.DeviceID, t *Topology, stack map[model.DeviceID]bool) error {
	if stack[id] {
		return fmt.Errorf("block topology cycle at %s", id)
	}
	if _, ok := t.Devices[id]; ok {
		return nil
	}
	stack[id] = true
	defer delete(stack, id)
	name, err := d.deviceName(sysRoot, id)
	if err != nil {
		return err
	}
	base := filepath.Join(sysRoot, "class", "block", name)
	size, err := readUint(filepath.Join(base, "size"))
	if err != nil {
		return fmt.Errorf("read %s size: %w", id, err)
	}
	logical := uint64(512)
	if value, err := readUint(filepath.Join(base, "queue", "logical_block_size")); err == nil && value != 0 {
		logical = value
	}
	dev := model.BlockDevice{ID: id, Name: name, Path: "/dev/" + name, Type: model.DeviceRaw, SizeBytes: size * 512, LogicalBlockBytes: logical}
	mdBase := filepath.Join(base, "md")
	if info, ok, err := d.readMD(sysRoot, mdBase); err != nil {
		return err
	} else if ok {
		dev.Type = model.DeviceMD
		dev.MD = info
		for _, member := range info.Members {
			dev.Children = append(dev.Children, member.Device)
		}
	} else {
		dmBase := filepath.Join(base, "dm")
		if _, err := os.Stat(dmBase); err == nil {
			dev.Type = model.DeviceDM
			dmInfo, err := d.readDM(id, dmBase)
			if err != nil {
				return err
			}
			dev.DM = dmInfo
		}
		seen := make(map[model.DeviceID]bool)
		entries, err := os.ReadDir(filepath.Join(base, "slaves"))
		if err == nil {
			for _, entry := range entries {
				childID, err := readDeviceID(filepath.Join(base, "slaves", entry.Name(), "dev"))
				if err != nil {
					return fmt.Errorf("read slave %s: %w", entry.Name(), err)
				}
				if !seen[childID] {
					seen[childID] = true
					dev.Children = append(dev.Children, childID)
				}
			}
		}
		if dev.DM != nil {
			for _, seg := range dev.DM.Segments {
				if seg.Device != "" && !seen[seg.Device] {
					seen[seg.Device] = true
					dev.Children = append(dev.Children, seg.Device)
				}
			}
		}
		sort.Slice(dev.Children, func(i, j int) bool { return dev.Children[i] < dev.Children[j] })
	}
	t.Devices[id] = dev
	for _, child := range dev.Children {
		if err := d.load(ctx, sysRoot, child, t, stack); err != nil {
			return err
		}
	}
	return nil
}

func (d SysfsDiscoverer) deviceName(sysRoot string, id model.DeviceID) (string, error) {
	link := filepath.Join(sysRoot, "dev", "block", string(id))
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		return "", fmt.Errorf("resolve sysfs device %s: %w", id, err)
	}
	return filepath.Base(resolved), nil
}

func (d SysfsDiscoverer) readMD(sysRoot, base string) (*model.MDInfo, bool, error) {
	if _, err := os.Stat(filepath.Join(base, "level")); err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	level, err := readText(filepath.Join(base, "level"))
	if err != nil {
		return nil, true, err
	}
	info := &model.MDInfo{Level: strings.TrimSpace(level)}
	info.Layout = readLayout(filepath.Join(base, "layout"))
	info.ChunkBytes, _ = readUint(filepath.Join(base, "chunk_size"))
	info.RaidDisks, _ = readInt(filepath.Join(base, "raid_disks"))
	info.ArrayState, _ = readText(filepath.Join(base, "array_state"))
	info.SyncAction, _ = readText(filepath.Join(base, "sync_action"))
	info.ReshapePosition, _ = readText(filepath.Join(base, "reshape_position"))
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, true, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "dev-") {
			continue
		}
		memberBase := filepath.Join(base, entry.Name())
		memberID, err := readDeviceID(filepath.Join(memberBase, "block", "dev"))
		if err != nil {
			return nil, true, fmt.Errorf("read MD member %s: %w", entry.Name(), err)
		}
		slot, err := readInt(filepath.Join(memberBase, "slot"))
		if err != nil {
			return nil, true, fmt.Errorf("read MD member %s slot: %w", entry.Name(), err)
		}
		states, err := readStates(filepath.Join(memberBase, "state"))
		if err != nil {
			return nil, true, err
		}
		offset, err := readUint(filepath.Join(memberBase, "offset"))
		if err != nil {
			return nil, true, err
		}
		sizeKiB, err := readUint(filepath.Join(memberBase, "size"))
		if err != nil {
			return nil, true, err
		}
		if offset > ^uint64(0)/512 || sizeKiB > ^uint64(0)/1024 {
			return nil, true, fmt.Errorf("MD member %s size overflows bytes", memberID)
		}
		info.Members = append(info.Members, model.MDMember{
			Device: memberID, Slot: slot, States: states,
			DataOffsetBytes: offset * 512, DataSizeBytes: sizeKiB * 1024,
		})
	}
	sort.Slice(info.Members, func(i, j int) bool { return info.Members[i].Slot < info.Members[j].Slot })
	return info, true, nil
}

func readText(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func readUint(path string) (uint64, error) {
	value, err := readText(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(value, 10, 64)
}

func readInt(path string) (int, error) {
	value, err := readText(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(value)
}

func readDeviceID(path string) (model.DeviceID, error) {
	value, err := readText(path)
	if err != nil {
		return "", err
	}
	if !strings.Contains(value, ":") {
		return "", fmt.Errorf("invalid device id %q", value)
	}
	return model.DeviceID(value), nil
}

func readStates(path string) ([]string, error) {
	value, err := readText(path)
	if err != nil {
		return nil, err
	}
	return strings.Split(value, ","), nil
}

func readLayout(path string) int {
	value, err := readText(path)
	if err != nil {
		return 0
	}
	switch strings.TrimSpace(value) {
	case "original":
		return 1
	case "alternate":
		return 2
	default:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return 0
		}
		return n
	}
}

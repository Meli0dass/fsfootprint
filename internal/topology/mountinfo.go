// SPDX-License-Identifier: Apache-2.0
package topology

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

type Mount struct {
	ID         int
	ParentID   int
	Device     model.DeviceID
	Root       string
	MountPoint string
	FSType     string
	Source     string
	Options    []string
}

type MountResolver struct {
	Path string
}

func (r MountResolver) Resolve(target string) (Mount, error) {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return Mount{}, fmt.Errorf("resolve target %q: %w", target, err)
	}
	path := r.Path
	if path == "" {
		path = "/proc/self/mountinfo"
	}
	f, err := os.Open(path)
	if err != nil {
		return Mount{}, fmt.Errorf("open mountinfo %q: %w", path, err)
	}
	defer f.Close()
	mounts, err := ParseMountInfo(f)
	if err != nil {
		return Mount{}, err
	}
	if fi, statErr := os.Stat(absTarget); statErr == nil && fi.Mode()&os.ModeDevice != 0 && fi.Mode()&os.ModeCharDevice == 0 {
		var devID model.DeviceID
		if id, err := deviceIDForPath(absTarget); err == nil {
			devID = id
		}
		resolved := absTarget
		if sym, err := filepath.EvalSymlinks(absTarget); err == nil {
			resolved = sym
		}
		return FindMountForDevice(mounts, absTarget, resolved, devID)
	}
	return FindMountForPath(mounts, absTarget)
}

func ParseMountInfo(r io.Reader) ([]Mount, error) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 1024*1024)
	var mounts []Mount
	for lineNo := 1; s.Scan(); lineNo++ {
		mount, err := parseMountInfoLine(s.Text())
		if err != nil {
			return nil, fmt.Errorf("mountinfo line %d: %w", lineNo, err)
		}
		mounts = append(mounts, mount)
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("read mountinfo: %w", err)
	}
	return mounts, nil
}

func FindMountForPath(mounts []Mount, target string) (Mount, error) {
	target = filepath.Clean(target)
	best := Mount{}
	bestLen := -1
	for _, mount := range mounts {
		point := filepath.Clean(mount.MountPoint)
		matches := point == "/" && strings.HasPrefix(target, "/")
		if point != "/" {
			matches = target == point || strings.HasPrefix(target, point+string(filepath.Separator))
		}
		if matches && len(point) > bestLen {
			best = mount
			bestLen = len(point)
		}
	}
	if bestLen < 0 {
		return Mount{}, fmt.Errorf("no mount contains %q", target)
	}
	return best, nil
}

// FindMountForDevice finds the mounted filesystem backed by a block device path or major:minor ID.
func FindMountForDevice(mounts []Mount, target, resolved string, devID model.DeviceID) (Mount, error) {
	cleanTarget := filepath.Clean(target)
	cleanResolved := filepath.Clean(resolved)
	for _, mount := range mounts {
		if devID != "" && mount.Device == devID && (mount.Root == "/" || mount.Root == "") {
			return mount, nil
		}
		cleanSource := filepath.Clean(mount.Source)
		if cleanSource == cleanTarget || (cleanResolved != "" && cleanSource == cleanResolved) {
			return mount, nil
		}
	}
	if devID != "" {
		for _, mount := range mounts {
			if mount.Device == devID {
				return mount, nil
			}
		}
	}
	return Mount{}, fmt.Errorf("block device %q is not mounted", target)
}

func parseMountInfoLine(line string) (Mount, error) {
	parts := strings.SplitN(line, " - ", 2)
	if len(parts) != 2 {
		return Mount{}, fmt.Errorf("missing separator")
	}
	left := strings.Fields(parts[0])
	right := strings.Fields(parts[1])
	if len(left) < 6 || len(right) < 3 {
		return Mount{}, fmt.Errorf("not enough fields")
	}
	id, err := strconv.Atoi(left[0])
	if err != nil {
		return Mount{}, fmt.Errorf("invalid mount id: %w", err)
	}
	parent, err := strconv.Atoi(left[1])
	if err != nil {
		return Mount{}, fmt.Errorf("invalid parent id: %w", err)
	}
	if !strings.Contains(left[2], ":") {
		return Mount{}, fmt.Errorf("invalid device %q", left[2])
	}
	options := strings.Split(left[5], ",")
	return Mount{
		ID:         id,
		ParentID:   parent,
		Device:     model.DeviceID(left[2]),
		Root:       unescapeMountField(left[3]),
		MountPoint: unescapeMountField(left[4]),
		Options:    options,
		FSType:     right[0],
		Source:     unescapeMountField(right[1]),
	}, nil
}

func unescapeMountField(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+3 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		v, err := strconv.ParseUint(s[i+1:i+4], 8, 8)
		if err != nil {
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(byte(v))
		i += 3
	}
	return b.String()
}

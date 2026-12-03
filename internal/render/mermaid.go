// SPDX-License-Identifier: Apache-2.0
package render

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// MermaidOptions configures Mermaid flowchart LR rendering.
type MermaidOptions struct {
	RawBytes bool
	Verbose  bool
}

// Mermaid renders the analysis result as a Mermaid flowchart LR diagram with
// metadata/methodology comments, per-hop edge usage labels, and class styling.
func Mermaid(w io.Writer, result model.AnalysisResult, opts MermaidOptions) error {
	var totalMirror, totalParity uint64
	for _, d := range result.Devices {
		totalMirror += d.MirrorBytes
		totalParity += d.ParityBytes
	}

	if err := writeMermaidComments(w, result, totalMirror, totalParity, opts.RawBytes); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "flowchart LR"); err != nil {
		return err
	}

	g := buildGraph(result)
	nodeIDs := assignMermaidNodeIDs(result, g)

	fsLabel := fmt.Sprintf("%s<br/>(%s)<br/>%s logical",
		escapeMermaid(result.Mountpoint),
		escapeMermaid(result.Filesystem.Type),
		escapeMermaid(FormatBytes(result.FilesystemUsedBytes, opts.RawBytes)),
	)
	if _, err := fmt.Fprintf(w, "  fs_root[\"%s\"]:::fs\n", fsLabel); err != nil {
		return err
	}

	orderedIDs := orderedTopologyNodeIDs(result, g)
	for _, devID := range orderedIDs {
		dev, ok := g.devByID[devID]
		if !ok {
			dev = model.BlockDevice{ID: devID, Type: model.DeviceRaw}
		}
		className := mermaidNodeClass(devID, g, result.Filesystem.Device)
		var leafSize uint64
		if len(g.outEdges[devID]) == 0 {
			leafSize = dev.SizeBytes
			if leafSize == 0 {
				leafSize = g.usageByID[devID].SizeBytes
			}
		}
		label := fmt.Sprintf("%s<br/>(%s)",
			escapeMermaid(deviceDisplayName(dev, devID)),
			escapeMermaid(deviceTagWithSize(dev, devID, opts.Verbose, opts.RawBytes, leafSize)),
		)
		if _, err := fmt.Fprintf(w, "  %s[\"%s\"]:::%s\n", nodeIDs[devID], label, className); err != nil {
			return err
		}
	}

	rootID := result.Filesystem.Device
	rootNodeID := nodeIDs[rootID]
	if rootNodeID != "" {
		rootEdgeLabel := FormatBytes(result.FilesystemUsedBytes, opts.RawBytes) + " logical"
		if opts.Verbose && result.ScannedAllocatedBytes != result.FilesystemUsedBytes {
			rootEdgeLabel += " (scanned " + FormatBytes(result.ScannedAllocatedBytes, opts.RawBytes) + ")"
		}
		if _, err := fmt.Fprintf(w, "  fs_root -->|\"%s\"| %s\n", escapeMermaid(rootEdgeLabel), rootNodeID); err != nil {
			return err
		}
	}

	edges := orderedMermaidEdges(result.Filesystem.Device, g, result.TopologyEdges)
	for _, e := range edges {
		fromID := nodeIDs[e.From]
		toID := nodeIDs[e.To]
		if fromID == "" || toID == "" {
			continue
		}
		isLeaf := len(g.outEdges[e.To]) == 0
		edgeLabel := formatEdgeMetrics(e, opts.RawBytes, opts.Verbose, isLeaf, result.PhysicalFootprintBytes)
		arrow := "-->"
		if e.UsedBytes == 0 && e.RawUsedBytes == 0 {
			arrow = "-.->"
		}
		if _, err := fmt.Fprintf(w, "  %s %s|\"%s\"| %s\n", fromID, arrow, escapeMermaid(edgeLabel), toID); err != nil {
			return err
		}
	}

	for _, decl := range []string{
		"  classDef fs fill:#0D261F,color:#FFFFFF,stroke:#0D261F,stroke-width:2px",
		"  classDef layer fill:#EEF2F6,color:#0D261F,stroke:#64748B,stroke-width:1.5px",
		"  classDef disk fill:#C8F169,color:#0D261F,stroke:#1B4332,stroke-width:1.5px",
		"  classDef mirror fill:#F47B68,color:#0D261F,stroke:#9B2C2C,stroke-width:1.5px",
		"  classDef mixed fill:#FFF3E0,color:#0D261F,stroke:#D97706,stroke-width:1.5px",
		"  classDef unused fill:#F3F4F6,color:#6B7280,stroke:#9CA3AF,stroke-dasharray: 4 3",
	} {
		if _, err := fmt.Fprintln(w, decl); err != nil {
			return err
		}
	}
	return nil
}

func writeMermaidComments(w io.Writer, result model.AnalysisResult, totalMirror, totalParity uint64, rawBytes bool) error {
	capText := "n/a"
	if result.PhysicalCapacityBytes > 0 {
		capText = FormatBytes(result.PhysicalCapacityBytes, rawBytes)
	}
	lines := []string{
		"%% fsfootprint topology usage map",
		"%% " + fmt.Sprintf("mountpoint: %s (%s on %s)", sanitizeComment(result.Mountpoint), sanitizeComment(result.Filesystem.Type), sanitizeComment(result.Filesystem.Source)),
		"%% " + fmt.Sprintf("%s | accuracy: %s", sanitizeComment(AccountingSummary(result)), sanitizeComment(result.Accuracy)),
		"%% " + fmt.Sprintf("totals: fs_used=%s, scanned=%s, physical_footprint=%s (primary=%s, mirror=%s, parity=%s), backing_capacity=%s",
			FormatBytes(result.FilesystemUsedBytes, rawBytes),
			FormatBytes(result.ScannedAllocatedBytes, rawBytes),
			FormatBytes(result.PhysicalFootprintBytes, rawBytes),
			FormatBytes(result.PhysicalDataBytes, rawBytes),
			FormatBytes(totalMirror, rawBytes),
			FormatBytes(totalParity, rawBytes),
			capText,
		),
	}
	for _, warn := range result.Warnings {
		lines = append(lines, "%% note: "+sanitizeComment(warn))
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}

func assignMermaidNodeIDs(result model.AnalysisResult, g graphIndex) map[model.DeviceID]string {
	ids := orderedTopologyNodeIDs(result, g)
	out := make(map[model.DeviceID]string, len(ids))
	used := map[string]bool{"fs_root": true}
	for _, devID := range ids {
		base := "dev_" + sanitizeNodeID(string(devID))
		candidate := base
		for suffix := 2; used[candidate]; suffix++ {
			candidate = fmt.Sprintf("%s_%d", base, suffix)
		}
		used[candidate] = true
		out[devID] = candidate
	}
	return out
}

func orderedTopologyNodeIDs(result model.AnalysisResult, g graphIndex) []model.DeviceID {
	seen := make(map[model.DeviceID]bool)
	var out []model.DeviceID
	add := func(id model.DeviceID) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	// BFS from filesystem root device so Mermaid renders left-to-right deterministically.
	queue := []model.DeviceID{result.Filesystem.Device}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == "" || seen[cur] {
			continue
		}
		add(cur)
		for _, e := range g.outEdges[cur] {
			if !seen[e.To] {
				queue = append(queue, e.To)
			}
		}
	}
	var extra []model.DeviceID
	for id := range g.devByID {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	for _, e := range result.TopologyEdges {
		if !seen[e.From] {
			extra = append(extra, e.From)
		}
		if !seen[e.To] {
			extra = append(extra, e.To)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] })
	for _, id := range extra {
		add(id)
	}
	return out
}

func orderedMermaidEdges(root model.DeviceID, g graphIndex, raw []model.TopologyEdge) []model.TopologyEdge {
	var out []model.TopologyEdge
	type edgeKey struct {
		from, to model.DeviceID
	}
	seenEdges := make(map[edgeKey]bool, len(raw))
	visitedNodes := make(map[model.DeviceID]bool)
	queue := []model.DeviceID{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == "" || visitedNodes[cur] {
			continue
		}
		visitedNodes[cur] = true
		for _, e := range g.outEdges[cur] {
			k := edgeKey{from: e.From, to: e.To}
			if !seenEdges[k] {
				seenEdges[k] = true
				out = append(out, e)
			}
			if !visitedNodes[e.To] {
				queue = append(queue, e.To)
			}
		}
	}
	for _, e := range raw {
		k := edgeKey{from: e.From, to: e.To}
		if !seenEdges[k] {
			seenEdges[k] = true
			out = append(out, e)
		}
	}
	return out
}

func mermaidNodeClass(id model.DeviceID, g graphIndex, root model.DeviceID) string {
	if len(g.outEdges[id]) > 0 {
		return "layer"
	}
	var used, rawUsed, primary, mirror uint64
	if edges := g.inEdges[id]; len(edges) > 0 {
		for _, e := range edges {
			used += e.UsedBytes
			rawUsed += e.RawUsedBytes
			primary += e.DataBytes + e.MetadataBytes + e.UnknownBytes
			mirror += e.MirrorBytes
		}
	} else if id == root {
		u := g.usageByID[id]
		used = u.UsedBytes
		rawUsed = u.RawUsedBytes
		primary = u.DataBytes + u.MetadataBytes + u.UnknownBytes
		mirror = u.MirrorBytes
	}
	switch {
	case used == 0 && rawUsed == 0:
		return "unused"
	case mirror > 0 && primary > 0:
		return "mixed"
	case mirror > 0 && primary == 0:
		return "mirror"
	default:
		return "disk"
	}
}

func sanitizeNodeID(s string) string {
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func sanitizeComment(s string) string {
	return strings.TrimSpace(escapeMermaid(s))
}

func escapeMermaid(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"`", "&#96;",
		"\r", " ",
		"\n", " ",
	)
	return r.Replace(s)
}

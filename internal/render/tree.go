// SPDX-License-Identifier: Apache-2.0
package render

import (
	"fmt"
	"io"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// TreeOptions configures terminal Unicode tree rendering.
type TreeOptions struct {
	RawBytes bool
	Verbose  bool
}

// Tree renders the analysis result as a summary header followed by a Unicode
// device topology tree showing per-hop usage and alignment notes.
func Tree(w io.Writer, result model.AnalysisResult, opts TreeOptions) error {
	if err := WriteSummaryHeader(w, result, opts.Verbose, opts.RawBytes); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "\n%s (%s)  [%s logical -> %s physical]\n",
		result.Mountpoint,
		result.Filesystem.Type,
		FormatBytes(result.FilesystemUsedBytes, opts.RawBytes),
		FormatBytes(result.PhysicalTotalBytes, opts.RawBytes),
	); err != nil {
		return err
	}

	g := buildGraph(result)
	rootID := result.Filesystem.Device
	rootDev, ok := g.devByID[rootID]
	if !ok {
		rootDev = model.BlockDevice{
			ID:   rootID,
			Path: result.Filesystem.Source,
			Type: model.DeviceRaw,
		}
	}
	rootName := deviceDisplayName(rootDev, rootID)
	rootRole := deviceRoleTag(rootDev, rootID, opts.Verbose)

	children := g.outEdges[rootID]
	if len(children) == 0 {
		u := g.usageByID[rootID]
		edge := model.TopologyEdge{
			To:            rootID,
			UsedBytes:     u.UsedBytes,
			RawUsedBytes:  u.RawUsedBytes,
			DataBytes:     u.DataBytes,
			MetadataBytes: u.MetadataBytes,
			MirrorBytes:   u.MirrorBytes,
			ParityBytes:   u.ParityBytes,
			UnknownBytes:  u.UnknownBytes,
		}
		if _, err := fmt.Fprintf(w, "└── %s (%s)  %s\n",
			rootName, rootRole, formatEdgeMetrics(edge, opts.RawBytes, opts.Verbose, true, result.PhysicalTotalBytes)); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(w, "└── %s (%s)\n", rootName, rootRole); err != nil {
			return err
		}
		expanded := make(map[model.DeviceID]bool)
		visiting := map[model.DeviceID]bool{rootID: true}
		if err := writeTreeChildren(w, "    ", children, g, result.PhysicalTotalBytes, opts, expanded, visiting); err != nil {
			return err
		}
	}

	if len(result.Warnings) > 0 {
		if _, err := fmt.Fprintln(w, "\nNotes:"); err != nil {
			return err
		}
		for _, warn := range result.Warnings {
			if _, err := fmt.Fprintf(w, "  - %s\n", warn); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeTreeChildren(
	w io.Writer,
	prefix string,
	edges []model.TopologyEdge,
	g graphIndex,
	physTotal uint64,
	opts TreeOptions,
	expanded map[model.DeviceID]bool,
	visiting map[model.DeviceID]bool,
) error {
	for i, e := range edges {
		isLast := i == len(edges)-1
		connector := "├── "
		childPrefix := prefix + "│   "
		if isLast {
			connector = "└── "
			childPrefix = prefix + "    "
		}

		childDev, ok := g.devByID[e.To]
		if !ok {
			childDev = model.BlockDevice{ID: e.To, Type: model.DeviceRaw}
		}
		subEdges := g.outEdges[e.To]
		isLeaf := len(subEdges) == 0
		label := fmt.Sprintf("%s (%s)", deviceDisplayName(childDev, e.To), deviceRoleTag(childDev, e.To, opts.Verbose))
		metrics := formatEdgeMetrics(e, opts.RawBytes, opts.Verbose, isLeaf, physTotal)

		var annotation string
		shouldRecurse := !isLeaf
		switch {
		case visiting[e.To]:
			annotation = " [cycle skipped]"
			shouldRecurse = false
		case g.inDegree[e.To] > 1 && expanded[e.To]:
			if isLeaf {
				annotation = " [shared leaf]"
			} else {
				annotation = " [shared node, expanded above]"
			}
			shouldRecurse = false
		}

		if _, err := fmt.Fprintf(w, "%s%s%s  %s%s\n", prefix, connector, label, metrics, annotation); err != nil {
			return err
		}
		if g.inDegree[e.To] > 1 {
			expanded[e.To] = true
		}
		if shouldRecurse {
			visiting[e.To] = true
			if err := writeTreeChildren(w, childPrefix, subEdges, g, physTotal, opts, expanded, visiting); err != nil {
				return err
			}
			delete(visiting, e.To)
		}
	}
	return nil
}

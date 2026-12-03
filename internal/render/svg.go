// SPDX-License-Identifier: Apache-2.0
package render

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/Meli0dass/fsfootprint/internal/model"
)

// SVGOptions configures standalone SVG topology usage map rendering.
type SVGOptions struct {
	RawBytes bool
	Verbose  bool
}

type svgPoint struct {
	x float64
	y float64
	w float64
	h float64
}

func (p svgPoint) rightCenter() (float64, float64) {
	return p.x + p.w, p.y + p.h/2
}

func (p svgPoint) leftCenter() (float64, float64) {
	return p.x, p.y + p.h/2
}

func (p svgPoint) centerY() float64 {
	return p.y + p.h/2
}

// SVG renders a self-contained dark-forest SVG diagram showing allocated space
// flowing from the mounted filesystem through block layers down to leaf disks.
func SVG(w io.Writer, result model.AnalysisResult, opts SVGOptions) error {
	const (
		padX     = 48.0
		padY     = 42.0
		headerH  = 108.0
		cardW    = 264.0
		cardH    = 96.0
		fsCardH  = 152.0
		colGap   = 144.0
		rowGap   = 24.0
		summaryH = 94.0
		footH    = 48.0
		minWidth = 940.0
	)

	g := buildGraph(result)
	rootID := result.Filesystem.Device
	if rootID == "" && len(result.Topology) > 0 {
		rootID = result.Topology[0].ID
	}
	if _, ok := g.devByID[rootID]; !ok && rootID != "" {
		g.devByID[rootID] = model.BlockDevice{
			ID:   rootID,
			Path: result.Filesystem.Source,
			Type: model.DeviceRaw,
		}
	}

	layers, maxLayer := computeNodeLayers(rootID, g, result.TopologyEdges)
	dfsRank := computeDFSOrder(rootID, g)

	cols := make([][]model.DeviceID, maxLayer+1)
	for id, col := range layers {
		if col >= 1 && col <= maxLayer {
			cols[col] = append(cols[col], id)
		}
	}
	maxRows := 1
	for c := 1; c <= maxLayer; c++ {
		sort.Slice(cols[c], func(i, j int) bool {
			ri, oki := dfsRank[cols[c][i]]
			rj, okj := dfsRank[cols[c][j]]
			if oki && okj && ri != rj {
				return ri < rj
			}
			if oki != okj {
				return oki
			}
			return cols[c][i] < cols[c][j]
		})
		if len(cols[c]) > maxRows {
			maxRows = len(cols[c])
		}
	}

	graphH := float64(maxRows)*cardH + float64(maxRows-1)*rowGap
	if graphH < fsCardH {
		graphH = fsCardH
	}
	graphTop := padY + headerH

	numCols := maxLayer + 1
	contentW := float64(numCols)*cardW + float64(numCols-1)*colGap
	canvasW := padX*2 + contentW
	if canvasW < minWidth {
		canvasW = minWidth
		contentW = canvasW - padX*2
	}
	actualColGap := colGap
	if numCols > 1 {
		actualColGap = (contentW - float64(numCols)*cardW) / float64(numCols-1)
	}
	colX := func(col int) float64 {
		return padX + float64(col)*(cardW+actualColGap)
	}

	pos := make(map[model.DeviceID]svgPoint, len(layers))
	// Layout columns right-to-left so parent cards center relative to positioned children.
	for c := maxLayer; c >= 1; c-- {
		nodes := cols[c]
		if len(nodes) == 0 {
			continue
		}
		x := colX(c)
		n := len(nodes)
		totalH := float64(n)*cardH + float64(n-1)*rowGap
		startY := graphTop + (graphH-totalH)/2
		if c == maxLayer || n == maxRows {
			for i, id := range nodes {
				pos[id] = svgPoint{x: x, y: startY + float64(i)*(cardH+rowGap), w: cardW, h: cardH}
			}
			continue
		}

		ys := make([]float64, n)
		for i, id := range nodes {
			var sumY float64
			var cnt int
			for _, e := range g.outEdges[id] {
				if cp, ok := pos[e.To]; ok {
					sumY += cp.centerY()
					cnt++
				}
			}
			if cnt > 0 {
				ys[i] = (sumY / float64(cnt)) - cardH/2
			} else {
				ys[i] = startY + float64(i)*(cardH+rowGap)
			}
		}
		// Clamp within [graphTop, graphTop+graphH] and prevent overlap.
		minY := graphTop
		for i := range ys {
			if ys[i] < minY {
				ys[i] = minY
			}
			minY = ys[i] + cardH + rowGap
		}
		maxAllowedBottom := graphTop + graphH
		for i := n - 1; i >= 0; i-- {
			if ys[i]+cardH > maxAllowedBottom {
				ys[i] = maxAllowedBottom - cardH
			}
			maxAllowedBottom = ys[i] - rowGap
		}
		for i, id := range nodes {
			if ys[i] < graphTop {
				ys[i] = graphTop + float64(i)*(cardH+rowGap)
			}
			pos[id] = svgPoint{x: x, y: ys[i], w: cardW, h: cardH}
		}
	}

	fsPoint := svgPoint{
		x: colX(0),
		y: graphTop + (graphH-fsCardH)/2,
		w: cardW,
		h: fsCardH,
	}

	summaryTop := graphTop + graphH + 34.0
	footTop := summaryTop + summaryH + 26.0
	canvasH := footTop + footH + padY

	var totalMirror, totalParity uint64
	for _, d := range result.Devices {
		totalMirror += d.MirrorBytes
		totalParity += d.ParityBytes
	}

	titleText := fmt.Sprintf("%s (%s) · %s -> %s footprint",
		result.Mountpoint,
		result.Filesystem.Type,
		FormatBytes(result.FilesystemUsedBytes, opts.RawBytes),
		FormatBytes(result.PhysicalFootprintBytes, opts.RawBytes),
	)
	descText := fmt.Sprintf("%s on %s: %s, accuracy %s, primary %s, mirror %s, physical footprint %s, backing capacity %s.",
		result.Mountpoint,
		result.Filesystem.Source,
		AccountingSummary(result),
		result.Accuracy,
		FormatBytes(result.PhysicalDataBytes, opts.RawBytes),
		FormatBytes(totalMirror, opts.RawBytes),
		FormatBytes(result.PhysicalFootprintBytes, opts.RawBytes),
		FormatBytes(result.PhysicalCapacityBytes, opts.RawBytes),
	)
	subtitleText := fmt.Sprintf("Source: %s · %s · accuracy: %s",
		result.Filesystem.Source,
		AccountingSummary(result),
		result.Accuracy,
	)
	if result.PhysicalCapacityBytes > 0 {
		subtitleText += " · backing capacity: " + FormatBytes(result.PhysicalCapacityBytes, opts.RawBytes)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-labelledby="title desc">`,
		int(math.Ceil(canvasW)), int(math.Ceil(canvasH)), int(math.Ceil(canvasW)), int(math.Ceil(canvasH)))
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<title id="title">%s</title><desc id="desc">%s</desc>`, escapeXML(titleText), escapeXML(descText))
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect width="%d" height="%d" rx="24" fill="#102f28"/>`, int(math.Ceil(canvasW)), int(math.Ceil(canvasH)))
	b.WriteByte('\n')
	b.WriteString(`<g font-family="'Segoe UI','Microsoft YaHei',system-ui,-apple-system,Arial,sans-serif">`)
	b.WriteByte('\n')

	// Header
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="12" fill="#b6cebd" font-weight="600" letter-spacing="2">FSFOOTPRINT / LIVE TOPOLOGY USAGE MAP</text>`+"\n", padX, padY+14)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="28" fill="#f4f7ee" font-weight="700" letter-spacing="-0.5">%s</text>`+"\n",
		padX, padY+52, escapeXML(truncateText(titleText, 64)))
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="14" fill="#b6cebd" font-weight="400">%s</text>`+"\n",
		padX, padY+78, escapeXML(truncateText(subtitleText, 108)))

	// Edges first (underneath cards)
	if rp, ok := pos[rootID]; ok {
		x1, y1 := fsPoint.rightCenter()
		x2, y2 := rp.leftCenter()
		writeSVGEdge(&b, x1, y1, x2, y2, "#d2f779", false,
			FormatBytes(result.FilesystemUsedBytes, opts.RawBytes),
			FormatBytes(result.FilesystemUsedBytes, opts.RawBytes)+" logical",
			actualColGap, 0)
	}

	// Track multi-incoming edges to the same target (DAG) so pill labels stagger cleanly.
	seenIn := make(map[model.DeviceID]int)
	for _, e := range orderedMermaidEdges(rootID, g, result.TopologyEdges) {
		fp, ok1 := pos[e.From]
		tp, ok2 := pos[e.To]
		if !ok1 || !ok2 {
			continue
		}
		x1, y1 := fp.rightCenter()
		x2, y2 := tp.leftCenter()
		stroke, dashed := svgEdgeStyle(e)
		idxIn := seenIn[e.To]
		seenIn[e.To]++
		totalIn := g.inDegree[e.To]
		yOffset := 0.0
		if totalIn > 1 {
			yOffset = (float64(idxIn) - float64(totalIn-1)/2.0) * 26.0
		}
		pill := formatSVGPill(e, opts.RawBytes, opts.Verbose)
		isLeaf := len(g.outEdges[e.To]) == 0
		fullDesc := formatEdgeMetrics(e, opts.RawBytes, opts.Verbose, isLeaf, result.PhysicalFootprintBytes)
		writeSVGEdge(&b, x1, y1, x2, y2, stroke, dashed, pill, fullDesc, actualColGap, yOffset)
	}

	// Filesystem root card (column 0)
	fsMeta := fmt.Sprintf("%s · %s", strings.ToUpper(result.Filesystem.Type), deviceDisplayName(g.devByID[rootID], rootID))
	fmt.Fprintf(&b, `  <g><title>%s</title>`, escapeXML(result.Mountpoint+" ("+result.Filesystem.Type+" on "+result.Filesystem.Source+")"))
	fmt.Fprintf(&b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="18" fill="#d2f779"/>`, fsPoint.x, fsPoint.y, fsPoint.w, fsPoint.h)
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="12" fill="#385940" font-weight="600" letter-spacing="1">FILESYSTEM USED</text>`, fsPoint.x+20, fsPoint.y+30)
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="32" fill="#153b32" font-weight="700" letter-spacing="-0.5">%s</text>`, fsPoint.x+20, fsPoint.y+72, escapeXML(FormatBytes(result.FilesystemUsedBytes, opts.RawBytes)))
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="20" fill="#153b32" font-weight="600">%s</text>`, fsPoint.x+20, fsPoint.y+104, escapeXML(truncateText(result.Mountpoint, 20)))
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" font-size="13" fill="#385940" font-weight="400">%s</text></g>`+"\n", fsPoint.x+20, fsPoint.y+130, escapeXML(truncateText(fsMeta, 28)))

	// Device cards
	for c := 1; c <= maxLayer; c++ {
		for _, id := range cols[c] {
			p, ok := pos[id]
			if !ok {
				continue
			}
			dev := g.devByID[id]
			isLeaf := len(g.outEdges[id]) == 0
			writeSVGDeviceCard(&b, p, dev, id, isLeaf, rootID, g, result, opts)
		}
	}

	// Bottom summary bar
	sumW := contentW
	fmt.Fprintf(&b, `  <rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="16" fill="#244a3b"/>`+"\n", padX, summaryTop, sumW, summaryH)
	c1x := padX + 26
	plusX := padX + sumW*0.30
	c2x := padX + sumW*0.35
	eqX := padX + sumW*0.64
	c3x := padX + sumW*0.69

	mirrorLabel := "MIRROR OVERHEAD"
	redundancyVal := result.RedundancyBytes
	if totalParity > 0 && totalMirror == 0 {
		mirrorLabel = "PARITY OVERHEAD"
	} else if totalParity > 0 {
		mirrorLabel = "MIRROR + PARITY"
	}
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="12" fill="#b6cebd" font-weight="600" letter-spacing="1">PRIMARY FOOTPRINT</text>`+"\n", c1x, summaryTop+28)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="28" fill="#eef5e9" font-weight="700">%s</text>`+"\n", c1x, summaryTop+68, escapeXML(FormatBytes(result.PhysicalDataBytes, opts.RawBytes)))
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="28" fill="#b6cebd" font-weight="400">+</text>`+"\n", plusX, summaryTop+66)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="12" fill="#b6cebd" font-weight="600" letter-spacing="1">%s</text>`+"\n", c2x, summaryTop+28, mirrorLabel)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="28" fill="#ff926f" font-weight="700">%s</text>`+"\n", c2x, summaryTop+68, escapeXML(FormatBytes(redundancyVal, opts.RawBytes)))
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="28" fill="#b6cebd" font-weight="400">=</text>`+"\n", eqX, summaryTop+66)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="12" fill="#cde6ae" font-weight="600" letter-spacing="1">PHYSICAL FOOTPRINT</text>`+"\n", c3x, summaryTop+28)
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="32" fill="#d2f779" font-weight="700" letter-spacing="-0.5">%s</text>`+"\n", c3x, summaryTop+68, escapeXML(FormatBytes(result.PhysicalFootprintBytes, opts.RawBytes)))

	// Mandatory accounting footnote
	footLine1 := fmt.Sprintf("Captured scan · %s · accuracy: %s · scanned: %s · df -B1: %s",
		AccountingSummary(result),
		result.Accuracy,
		FormatBytes(result.ScannedAllocatedBytes, opts.RawBytes),
		FormatBytes(result.FilesystemUsedBytes, opts.RawBytes),
	)
	if result.PhysicalCapacityBytes > 0 {
		footLine1 += " · backing capacity: " + FormatBytes(result.PhysicalCapacityBytes, opts.RawBytes)
	}
	fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="13" fill="#b6cebd" font-weight="400">%s</text>`+"\n",
		padX, footTop+14, escapeXML(truncateText(footLine1, 128)))
	if len(result.Warnings) > 0 {
		footLine2 := "Notes: " + summarizeWarnings(result.Warnings)
		fmt.Fprintf(&b, `  <text x="%.0f" y="%.0f" font-size="12" fill="#92b39f" font-weight="400">%s</text>`+"\n",
			padX, footTop+36, escapeXML(truncateText(footLine2, 136)))
	}

	b.WriteString("</g>\n</svg>\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func computeNodeLayers(root model.DeviceID, g graphIndex, edges []model.TopologyEdge) (map[model.DeviceID]int, int) {
	layers := make(map[model.DeviceID]int)
	if root != "" {
		layers[root] = 1
	}
	n := len(g.devByID)
	if n < len(edges)+1 {
		n = len(edges) + 1
	}
	for pass := 0; pass < n; pass++ {
		changed := false
		for _, e := range edges {
			if e.From == e.To {
				continue
			}
			fl := layers[e.From]
			if fl > 0 && fl+1 > layers[e.To] {
				layers[e.To] = fl + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	// Ensure any disconnected device nodes are still laid out cleanly.
	var extra []model.DeviceID
	for id := range g.devByID {
		if layers[id] == 0 {
			extra = append(extra, id)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] })
	for _, id := range extra {
		layers[id] = 1
	}

	maxLayer := 1
	for _, l := range layers {
		if l > maxLayer {
			maxLayer = l
		}
	}
	// Align all physical leaves on the right-most column when stack depth > 1.
	if maxLayer > 1 {
		for id := range layers {
			if id != root && len(g.outEdges[id]) == 0 {
				layers[id] = maxLayer
			}
		}
	}
	return layers, maxLayer
}

func computeDFSOrder(root model.DeviceID, g graphIndex) map[model.DeviceID]int {
	order := make(map[model.DeviceID]int)
	next := 0
	var dfs func(model.DeviceID)
	dfs = func(id model.DeviceID) {
		if id == "" {
			return
		}
		if _, seen := order[id]; seen {
			return
		}
		order[id] = next
		next++
		for _, e := range g.outEdges[id] {
			dfs(e.To)
		}
	}
	dfs(root)
	return order
}

func svgEdgeStyle(e model.TopologyEdge) (string, bool) {
	if e.UsedBytes == 0 && e.RawUsedBytes == 0 {
		return "#7f998d", true
	}
	primary := e.DataBytes + e.MetadataBytes + e.UnknownBytes
	switch {
	case e.MirrorBytes > 0 && primary > 0:
		return "#fbbf24", false
	case e.MirrorBytes > 0:
		return "#ff926f", false
	case e.ParityBytes > 0 && primary == 0:
		return "#60a5fa", false
	default:
		return "#d2f779", false
	}
}

func formatSVGPill(e model.TopologyEdge, rawBytes, verbose bool) string {
	if e.UsedBytes == 0 && e.RawUsedBytes == 0 {
		return "0 B unalloc"
	}
	primary := e.DataBytes + e.MetadataBytes + e.UnknownBytes
	role := "primary"
	switch {
	case e.MirrorBytes > 0 && primary > 0:
		role = "mixed"
	case e.MirrorBytes > 0:
		role = "mirror"
	case e.ParityBytes > 0 && primary == 0:
		role = "parity"
	}
	base := FormatBytes(e.UsedBytes, rawBytes) + " " + role
	if verbose {
		base += " (raw " + FormatBytes(e.RawUsedBytes, rawBytes) + ")"
	}
	return base
}

func writeSVGEdge(b *strings.Builder, x1, y1, x2, y2 float64, stroke string, dashed bool, pill, title string, colGap, yOffset float64) {
	cx1 := x1 + (x2-x1)*0.48
	cx2 := x2 - (x2-x1)*0.48
	dashAttr := ""
	if dashed {
		dashAttr = ` stroke-dasharray="6 5"`
	}
	fmt.Fprintf(b, `  <g><title>%s</title>`, escapeXML(title))
	fmt.Fprintf(b, `<path d="M%.1f %.1f C%.1f %.1f %.1f %.1f %.1f %.1f" fill="none" stroke="%s" stroke-width="2.5"%s/>`,
		x1, y1, cx1, y1, cx2, y2, x2, y2, stroke, dashAttr)
	fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="3.5" fill="%s"/>`, x2, y2, stroke)

	if pill != "" {
		px := x2 - colGap*0.5
		py := y1*0.16 + y2*0.84 + yOffset
		disp := truncateText(pill, 22)
		pw := float64(len(disp))*6.6 + 16.0
		if pw > colGap-10 {
			pw = colGap - 10
		}
		if pw < 58 {
			pw = 58
		}
		ph := 22.0
		fmt.Fprintf(b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="11" fill="#13382e" stroke="%s" stroke-opacity="0.7" stroke-width="1"/>`,
			px-pw/2, py-ph/2, pw, ph, stroke)
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-size="11" fill="#eef5e9" text-anchor="middle" font-weight="500">%s</text>`,
			px, py+3.5, escapeXML(disp))
	}
	b.WriteString("</g>\n")
}

func writeSVGDeviceCard(
	b *strings.Builder,
	p svgPoint,
	dev model.BlockDevice,
	id model.DeviceID,
	isLeaf bool,
	rootID model.DeviceID,
	g graphIndex,
	result model.AnalysisResult,
	opts SVGOptions,
) {
	name := deviceDisplayName(dev, id)
	roleTag := deviceRoleTag(dev, id, opts.Verbose)

	var agg model.TopologyEdge
	if edges := g.inEdges[id]; len(edges) > 0 {
		for _, e := range edges {
			agg.UsedBytes += e.UsedBytes
			agg.RawUsedBytes += e.RawUsedBytes
			agg.DataBytes += e.DataBytes
			agg.MetadataBytes += e.MetadataBytes
			agg.MirrorBytes += e.MirrorBytes
			agg.ParityBytes += e.ParityBytes
			agg.UnknownBytes += e.UnknownBytes
		}
	} else if id == rootID {
		if len(g.outEdges[id]) == 0 {
			u := g.usageByID[id]
			agg.UsedBytes = u.UsedBytes
			agg.RawUsedBytes = u.RawUsedBytes
			agg.DataBytes = u.DataBytes
			agg.MetadataBytes = u.MetadataBytes
			agg.MirrorBytes = u.MirrorBytes
			agg.ParityBytes = u.ParityBytes
			agg.UnknownBytes = u.UnknownBytes
		} else {
			agg.UsedBytes = result.FilesystemUsedBytes
			agg.RawUsedBytes = result.ScannedAllocatedBytes
			agg.DataBytes = result.FilesystemUsedBytes
		}
	}

	if !isLeaf {
		amount := FormatBytes(agg.UsedBytes, opts.RawBytes)
		sub := roleTag
		if opts.Verbose && agg.RawUsedBytes > 0 {
			sub += " · raw " + FormatBytes(agg.RawUsedBytes, opts.RawBytes)
		}
		fmt.Fprintf(b, `  <g><title>%s (%s) · %s</title>`, escapeXML(name), escapeXML(roleTag), escapeXML(amount))
		fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="15" fill="#214a3d" stroke="#4a6c54" stroke-width="1.5"/>`,
			p.x, p.y, p.w, p.h)
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="16" fill="#eef5e9" font-weight="600">%s</text>`,
			p.x+18, p.y+30, escapeXML(truncateText(name, 26)))
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="22" fill="#d2f779" font-weight="700">%s</text>`,
			p.x+18, p.y+60, escapeXML(amount))
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="12" fill="#b6cebd" font-weight="400">%s</text></g>`+"\n",
			p.x+18, p.y+82, escapeXML(truncateText(sub, 34)))
		return
	}

	// Leaf physical device card
	u, hasUsage := g.usageByID[id]
	if hasUsage {
		agg.UsedBytes = u.UsedBytes
		agg.RawUsedBytes = u.RawUsedBytes
		agg.DataBytes = u.DataBytes
		agg.MetadataBytes = u.MetadataBytes
		agg.MirrorBytes = u.MirrorBytes
		agg.ParityBytes = u.ParityBytes
		agg.UnknownBytes = u.UnknownBytes
	}

	accent := "#d2f779"
	stroke := "#42634d"
	dash := ""
	roleSummary := "primary"
	primary := agg.DataBytes + agg.MetadataBytes + agg.UnknownBytes

	switch {
	case agg.UsedBytes == 0 && agg.RawUsedBytes == 0:
		accent = "#6e857a"
		stroke = "#547063"
		dash = ` stroke-dasharray="5 4"`
		roleSummary = "unallocated"
	case agg.MirrorBytes > 0 && primary > 0:
		accent = "#fbbf24"
		roleSummary = fmt.Sprintf("pri %s + mir %s", FormatBytes(primary, opts.RawBytes), FormatBytes(agg.MirrorBytes, opts.RawBytes))
	case agg.MirrorBytes > 0:
		accent = "#ff926f"
		roleSummary = "mirror copy"
	case agg.ParityBytes > 0 && primary == 0:
		accent = "#60a5fa"
		roleSummary = "parity"
	}

	pct := FormatPercent(agg.UsedBytes, result.PhysicalFootprintBytes)
	sub := fmt.Sprintf("%s · %s of footprint", roleSummary, pct)
	if opts.Verbose {
		if id != "" {
			sub += fmt.Sprintf(" · id=%s", id)
		}
		if agg.RawUsedBytes > 0 {
			sub += " · raw " + FormatBytes(agg.RawUsedBytes, opts.RawBytes)
		}
	}

	leafSize := dev.SizeBytes
	if leafSize == 0 && hasUsage {
		leafSize = u.SizeBytes
	}
	amount := FormatBytes(agg.UsedBytes, opts.RawBytes)
	titleStr := fmt.Sprintf("%s (%s) · %s · %s", name, roleTag, amount, sub)
	if leafSize > 0 {
		titleStr += " · cap " + FormatBytes(leafSize, opts.RawBytes)
	}
	fmt.Fprintf(b, `  <g><title>%s</title>`, escapeXML(titleStr))
	fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="15" fill="#193e33" stroke="%s" stroke-width="1.5"%s/>`,
		p.x, p.y, p.w, p.h, stroke, dash)
	fmt.Fprintf(b, `<rect x="%.0f" y="%.0f" width="4" height="%.0f" rx="2" fill="%s"/>`,
		p.x, p.y+21, p.h-42, accent)
	nameMax := 26
	if leafSize > 0 {
		nameMax = 18
	}
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="16" fill="#d6e2d2" font-weight="600">%s</text>`,
		p.x+18, p.y+30, escapeXML(truncateText(name, nameMax)))
	if leafSize > 0 {
		fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="12" fill="#92b39f" text-anchor="end" font-weight="500">%s</text>`,
			p.x+p.w-16, p.y+29, escapeXML(FormatBytes(leafSize, opts.RawBytes)))
	}
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="22" fill="%s" font-weight="700">%s</text>`,
		p.x+18, p.y+60, accent, escapeXML(amount))
	fmt.Fprintf(b, `<text x="%.0f" y="%.0f" font-size="12" fill="#b6cebd" font-weight="400">%s</text></g>`+"\n",
		p.x+18, p.y+82, escapeXML(truncateText(sub, 34)))
}

func summarizeWarnings(warnings []string) string {
	cleaned := make([]string, 0, 2)
	for _, w := range warnings {
		s := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(w))
		if s == "" {
			continue
		}
		if len(cleaned) < 2 {
			cleaned = append(cleaned, s)
		}
	}
	out := strings.Join(cleaned, "; ")
	if len(warnings) > 2 {
		out += fmt.Sprintf(" (+%d more)", len(warnings)-2)
	}
	return out
}

func truncateText(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes || maxRunes < 4 {
		return s
	}
	return string(r[:maxRunes-3]) + "..."
}

func escapeXML(s string) string {
	normalized := strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(normalized))
	return buf.String()
}

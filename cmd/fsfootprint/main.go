// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/Meli0dass/fsfootprint/internal/analyzer"
	"github.com/Meli0dass/fsfootprint/internal/model"
	"github.com/Meli0dass/fsfootprint/internal/render"
	"github.com/Meli0dass/fsfootprint/internal/version"
)

const usageLine = "Usage: fsfootprint [--format table|tree|json|mermaid|svg] [--output <path>] [--json] [--bytes] [--show-topology] [--show-extents] [-v] [--version] <mountpoint|block-device>"

type analyzeFunc func(context.Context, string, analyzer.Options) (model.AnalysisResult, error)

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr, func(ctx context.Context, target string, opts analyzer.Options) (model.AnalysisResult, error) {
		return analyzer.New().AnalyzeWithOptions(ctx, target, opts)
	})
	if code != 0 {
		os.Exit(code)
	}
}

func run(args []string, stdout, stderr io.Writer, analyzeFn analyzeFunc) int {
	fs := flag.NewFlagSet("fsfootprint", flag.ContinueOnError)
	fs.SetOutput(stderr)

	format := fs.String("format", "table", "output format: table, tree, json, mermaid, svg")
	jsonOutput := fs.Bool("json", false, "output result as JSON (alias for --format json)")
	outputPath := fs.String("output", "", "write output to file path instead of stdout")
	rawBytes := fs.Bool("bytes", false, "print raw byte counts instead of human-readable units (non-JSON modes)")
	showExtents := fs.Bool("show-extents", false, "include scanned filesystem extents")
	showTopology := fs.Bool("show-topology", false, "include discovered block device topology")
	verbose := fs.Bool("v", false, "verbose output (include pre-alignment RAW_USED/raw bytes and device IDs)")
	showVersion := fs.Bool("version", false, "print version information and exit")
	fs.Usage = func() {
		fmt.Fprintln(stderr, usageLine)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, version.String())
		return 0
	}

	var formatExplicit bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "format" {
			formatExplicit = true
		}
	})
	formatVal := strings.ToLower(strings.TrimSpace(*format))
	if *jsonOutput {
		if formatExplicit && formatVal != "json" {
			fmt.Fprintf(stderr, "conflicting flags: --json cannot be combined with --format %s\n", *format)
			return 2
		}
		formatVal = "json"
	}
	switch formatVal {
	case "table", "tree", "json", "mermaid", "svg":
	default:
		fmt.Fprintf(stderr, "invalid --format %q: supported formats are table, tree, json, mermaid, svg\n", *format)
		return 2
	}

	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, usageLine)
		return 2
	}
	target := fs.Arg(0)
	includeTopology := *showTopology || formatVal == "tree" || formatVal == "mermaid" || formatVal == "svg"
	result, err := analyzeFn(context.Background(), target, analyzer.Options{
		IncludeExtents:  *showExtents,
		IncludeTopology: includeTopology,
	})
	if err != nil {
		fmt.Fprintln(stderr, formatAnalyzeError(err))
		return 1
	}

	var buf bytes.Buffer
	var renderErr error
	switch formatVal {
	case "json":
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		renderErr = enc.Encode(result)
	case "tree":
		renderErr = render.Tree(&buf, result, render.TreeOptions{RawBytes: *rawBytes, Verbose: *verbose})
	case "mermaid":
		renderErr = render.Mermaid(&buf, result, render.MermaidOptions{RawBytes: *rawBytes, Verbose: *verbose})
	case "svg":
		renderErr = render.SVG(&buf, result, render.SVGOptions{RawBytes: *rawBytes, Verbose: *verbose})
	default:
		renderText(&buf, result, *showTopology, *showExtents, *verbose, *rawBytes)
	}
	if renderErr != nil {
		fmt.Fprintf(stderr, "render %s output: %v\n", formatVal, renderErr)
		return 1
	}

	if *outputPath != "" {
		if err := os.WriteFile(*outputPath, buf.Bytes(), 0o644); err != nil {
			fmt.Fprintf(stderr, "write output %s: %v\n", *outputPath, err)
			return 1
		}
		return 0
	}
	if _, err := buf.WriteTo(stdout); err != nil {
		fmt.Fprintf(stderr, "write output: %v\n", err)
		return 1
	}
	return 0
}

func formatAnalyzeError(err error) string {
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted"):
		return msg + "\nHint: run as root or grant CAP_SYS_ADMIN for read-only FS_IOC_GETFSMAP and DM table queries."
	case strings.Contains(lower, "unsupported"):
		return msg + "\nHint: fsfootprint fails closed on unsupported targets (e.g. dm-crypt, dm-thin, LVM striped, RAID5/6)."
	default:
		return msg
	}
}

func formatBytes(n uint64, rawBytes bool) string {
	return render.FormatBytes(n, rawBytes)
}

func accountingSummary(result model.AnalysisResult) string {
	return render.AccountingSummary(result)
}

func renderText(w io.Writer, result model.AnalysisResult, showTopology, showExtents, verbose, rawBytes bool) {
	_ = render.WriteSummaryHeader(w, result, verbose, rawBytes)

	if showTopology {
		fmt.Fprintln(w, "\nBlock topology:")
		for _, d := range result.Topology {
			fmt.Fprintf(w, "  %s %s %s size=%s children=%v\n",
				d.ID, d.Name, d.Type, formatBytes(d.SizeBytes, rawBytes), d.Children)
			if d.MD != nil {
				fmt.Fprintf(w, "    md level=%s layout=%d chunk=%s state=%s sync=%s\n",
					d.MD.Level, d.MD.Layout, formatBytes(d.MD.ChunkBytes, rawBytes), d.MD.ArrayState, d.MD.SyncAction)
				for _, m := range d.MD.Members {
					fmt.Fprintf(w, "    member slot=%d device=%s state=%v offset=%s size=%s\n",
						m.Slot, m.Device, m.States, formatBytes(m.DataOffsetBytes, rawBytes), formatBytes(m.DataSizeBytes, rawBytes))
				}
			}
			if d.DM != nil {
				fmt.Fprintf(w, "    dm name=%s suspended=%v segments=%d\n", d.DM.Name, d.DM.Suspended, len(d.DM.Segments))
				for _, s := range d.DM.Segments {
					if s.Target == "linear" {
						fmt.Fprintf(w, "    segment target=linear start=%s length=%s device=%s device_start=%s\n",
							formatBytes(s.StartBytes, rawBytes), formatBytes(s.LengthBytes, rawBytes), s.Device, formatBytes(s.DeviceStartBytes, rawBytes))
					} else {
						fmt.Fprintf(w, "    segment target=%s start=%s length=%s\n",
							s.Target, formatBytes(s.StartBytes, rawBytes), formatBytes(s.LengthBytes, rawBytes))
					}
				}
			}
		}
	}

	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if verbose {
		fmt.Fprintln(tw, "DEVICE\tUSED\tRAW_USED\tDATA+META\tUNKNOWN\tMIRROR\t% OF PHYS")
	} else {
		fmt.Fprintln(tw, "DEVICE\tUSED\tDATA+META\tUNKNOWN\tMIRROR\t% OF PHYS")
	}
	for _, u := range result.Devices {
		pct := "0.0%"
		if result.PhysicalTotalBytes > 0 {
			pct = fmt.Sprintf("%.1f%%", float64(u.UsedBytes)*100.0/float64(result.PhysicalTotalBytes))
		}
		dataMeta := u.DataBytes + u.MetadataBytes
		if verbose {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				u.Device,
				formatBytes(u.UsedBytes, rawBytes),
				formatBytes(u.RawUsedBytes, rawBytes),
				formatBytes(dataMeta, rawBytes),
				formatBytes(u.UnknownBytes, rawBytes),
				formatBytes(u.MirrorBytes, rawBytes),
				pct)
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
				u.Device,
				formatBytes(u.UsedBytes, rawBytes),
				formatBytes(dataMeta, rawBytes),
				formatBytes(u.UnknownBytes, rawBytes),
				formatBytes(u.MirrorBytes, rawBytes),
				pct)
		}
	}
	_ = tw.Flush()

	if len(result.Warnings) > 0 {
		fmt.Fprintln(w, "\nNotes:")
		for _, warn := range result.Warnings {
			fmt.Fprintf(w, "  - %s\n", warn)
		}
	}
	if showExtents && len(result.SourceExtents) > 0 {
		fmt.Fprintln(w, "\nScanned extents:")
		for _, e := range result.SourceExtents {
			fmt.Fprintf(w, "  device=%s offset=%s length=%s kind=%s\n",
				e.Device, formatBytes(e.OffsetBytes, rawBytes), formatBytes(e.LengthBytes, rawBytes), e.Kind)
		}
	}
}

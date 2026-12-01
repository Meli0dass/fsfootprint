// SPDX-License-Identifier: Apache-2.0
package main

import (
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
	"github.com/Meli0dass/fsfootprint/internal/version"
)

func main() {
	jsonOutput := flag.Bool("json", false, "output result as JSON")
	rawBytes := flag.Bool("bytes", false, "print raw byte counts instead of human-readable units (text mode only)")
	showExtents := flag.Bool("show-extents", false, "include scanned filesystem extents")
	showTopology := flag.Bool("show-topology", false, "include discovered block device topology")
	verbose := flag.Bool("v", false, "verbose output (include pre-alignment RAW_USED column and device IDs)")
	showVersion := flag.Bool("version", false, "print version information and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.String())
		return
	}
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "Usage: fsfootprint [--json] [--bytes] [--show-topology] [--show-extents] [-v] [--version] <mountpoint|block-device>")
		os.Exit(2)
	}
	target := flag.Arg(0)
	result, err := analyzer.New().AnalyzeWithOptions(context.Background(), target, analyzer.Options{
		IncludeExtents:  *showExtents,
		IncludeTopology: *showTopology,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, formatAnalyzeError(err))
		os.Exit(1)
	}
	if *jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return
	}
	renderText(os.Stdout, result, *showTopology, *showExtents, *verbose, *rawBytes)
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
	if rawBytes || n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	val := float64(n)
	for _, u := range units {
		val /= 1024.0
		if val < 1024.0 || u == "EiB" {
			return fmt.Sprintf("%.2f %s", val, u)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func accountingSummary(result model.AnalysisResult) string {
	mode := result.AccountingMode
	if mode == "" {
		if result.FilesystemUsedBytes == result.ScannedAllocatedBytes {
			mode = "unscaled"
		} else {
			mode = "df-scaled"
		}
	}
	if mode == "df-scaled" && result.ScannedAllocatedBytes > 0 {
		approx := float64(result.FilesystemUsedBytes) / float64(result.ScannedAllocatedBytes)
		return fmt.Sprintf("accounting: df-scaled, ~%.2fx", approx)
	}
	return "accounting: " + mode
}

func renderText(w io.Writer, result model.AnalysisResult, showTopology, showExtents, verbose, rawBytes bool) {
	if verbose {
		fmt.Fprintf(w, "Mountpoint:        %s (%s on %s, device=%s)\n",
			result.Mountpoint, result.Filesystem.Type, result.Filesystem.Source, result.Filesystem.Device)
	} else {
		fmt.Fprintf(w, "Mountpoint:        %s (%s on %s)\n",
			result.Mountpoint, result.Filesystem.Type, result.Filesystem.Source)
	}
	fmt.Fprintf(w, "Filesystem used:   %s (df -B1)\n", formatBytes(result.FilesystemUsedBytes, rawBytes))
	fmt.Fprintf(w, "Scanned allocated: %s (%s)\n", formatBytes(result.ScannedAllocatedBytes, rawBytes), accountingSummary(result))

	var totalMirror, totalParity uint64
	for _, d := range result.Devices {
		totalMirror += d.MirrorBytes
		totalParity += d.ParityBytes
	}
	if totalParity > 0 {
		fmt.Fprintf(w, "Physical total:    %s (primary: %s, mirror: %s, parity: %s)\n",
			formatBytes(result.PhysicalTotalBytes, rawBytes),
			formatBytes(result.PhysicalDataBytes, rawBytes),
			formatBytes(totalMirror, rawBytes),
			formatBytes(totalParity, rawBytes))
	} else {
		fmt.Fprintf(w, "Physical total:    %s (primary: %s, mirror: %s)\n",
			formatBytes(result.PhysicalTotalBytes, rawBytes),
			formatBytes(result.PhysicalDataBytes, rawBytes),
			formatBytes(totalMirror, rawBytes))
	}
	fmt.Fprintf(w, "Accuracy:          %s\n", result.Accuracy)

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

package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type lowConfidenceWorkRow struct {
	ContentPath         string
	SourcePDF           string
	LowConfidenceImages int
	TargetImages        []string
}

type lowConfidenceStats struct {
	LowConfidenceImages int
	SelectedPapers      int
	MissingContent      int
	MissingManifest     int
	PassedTrim          int
	PolicySkipped       int
	ScaleOnly           int
}

func main() {
	root := flag.String("root", ".", "repository root")
	reportPath := flag.String("report", "tmp/manual_crop/report.tsv", "detector report TSV")
	manifestPath := flag.String("manifest", "tools/crop/manifest.tsv", "crop manifest TSV")
	passesPath := flag.String("passes", "tools/crop/manual_trim_passes.tsv", "hash-bound trim pass TSV")
	outputPath := flag.String("output", "tmp/low_confidence_crop_worklist.tsv", "output worklist TSV")
	flag.Parse()
	report, err := os.Open(filepath.Join(*root, filepath.FromSlash(*reportPath)))
	if err != nil {
		failLowConfidence(err)
	}
	defer report.Close()
	manifest, err := os.Open(filepath.Join(*root, filepath.FromSlash(*manifestPath)))
	if err != nil {
		failLowConfidence(err)
	}
	defer manifest.Close()
	var passes io.Reader
	passFile, passErr := os.Open(filepath.Join(*root, filepath.FromSlash(*passesPath)))
	if passErr == nil {
		defer passFile.Close()
		passes = passFile
	} else if !os.IsNotExist(passErr) {
		failLowConfidence(passErr)
	}
	rows, stats, err := buildLowConfidenceWorklist(*root, report, manifest, passes)
	if err != nil {
		failLowConfidence(err)
	}
	output := filepath.Join(*root, filepath.FromSlash(*outputPath))
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		failLowConfidence(err)
	}
	if err := os.WriteFile(output, []byte(formatLowConfidenceWorklist(rows)), 0o644); err != nil {
		failLowConfidence(err)
	}
	fmt.Printf("selected_papers=%d low_confidence_images=%d passed_trim=%d scale_only=%d policy_skipped=%d missing_content=%d missing_manifest=%d output=%s\n",
		stats.SelectedPapers, stats.LowConfidenceImages, stats.PassedTrim, stats.ScaleOnly, stats.PolicySkipped, stats.MissingContent, stats.MissingManifest, filepath.ToSlash(*outputPath))
}

func buildLowConfidenceWorklist(root string, report io.Reader, manifest io.Reader, passes io.Reader) ([]lowConfidenceWorkRow, lowConfidenceStats, error) {
	manifestRows, err := readNamedTSV(manifest)
	if err != nil {
		return nil, lowConfidenceStats{}, fmt.Errorf("read manifest: %w", err)
	}
	sourceByContent := make(map[string]string)
	for _, row := range manifestRows {
		if row["content_path"] != "" && row["source_pdf"] != "" {
			sourceByContent[row["content_path"]] = row["source_pdf"]
		}
	}
	reportRows, err := readNamedTSV(report)
	if err != nil {
		return nil, lowConfidenceStats{}, fmt.Errorf("read report: %w", err)
	}
	passedHashes := make(map[string]string)
	if passes != nil {
		passRows, passErr := readNamedTSV(passes)
		if passErr != nil {
			return nil, lowConfidenceStats{}, fmt.Errorf("read trim passes: %w", passErr)
		}
		for _, row := range passRows {
			if row["path"] != "" && row["hash"] != "" {
				passedHashes[row["path"]] = row["hash"]
			}
		}
	}
	targetImages := make(map[string][]string)
	stats := lowConfidenceStats{}
	missingContent := make(map[string]struct{})
	missingManifest := make(map[string]struct{})
	for _, row := range reportRows {
		if row["status"] == "trim-only" && passedHashes[row["path"]] != "" {
			currentHash, hashErr := lowConfidenceFileHash(filepath.Join(root, filepath.FromSlash(row["path"])))
			if hashErr == nil && currentHash == passedHashes[row["path"]] {
				stats.PassedTrim++
				continue
			}
		}
		if row["status"] == "trim-only" {
			stats.ScaleOnly++
			continue
		}
		if !includeLowConfidenceReportRow(row["status"], row["reason"]) {
			if row["status"] != "" && row["status"] != "mapped" {
				stats.PolicySkipped++
			}
			continue
		}
		stats.LowConfidenceImages++
		parts := strings.Split(filepath.ToSlash(filepath.Clean(row["path"])), "/")
		if len(parts) < 4 || parts[0] != "img" {
			continue
		}
		contentPath := "content/" + parts[1] + "/" + parts[2] + ".tex"
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(contentPath))); err != nil {
			missingContent[contentPath] = struct{}{}
			continue
		}
		if sourceByContent[contentPath] == "" {
			missingManifest[contentPath] = struct{}{}
			continue
		}
		targetImages[contentPath] = append(targetImages[contentPath], filepath.ToSlash(filepath.Clean(row["path"])))
	}
	rows := make([]lowConfidenceWorkRow, 0, len(targetImages))
	for contentPath, images := range targetImages {
		sort.Strings(images)
		rows = append(rows, lowConfidenceWorkRow{ContentPath: contentPath, SourcePDF: sourceByContent[contentPath], LowConfidenceImages: len(images), TargetImages: images})
	}
	sort.Slice(rows, func(i, j int) bool {
		yearI, _ := strconv.Atoi(strings.Split(rows[i].ContentPath, "/")[1])
		yearJ, _ := strconv.Atoi(strings.Split(rows[j].ContentPath, "/")[1])
		if yearI != yearJ {
			return yearI < yearJ
		}
		return rows[i].ContentPath < rows[j].ContentPath
	})
	stats.SelectedPapers = len(rows)
	stats.MissingContent = len(missingContent)
	stats.MissingManifest = len(missingManifest)
	return rows, stats, nil
}

func includeLowConfidenceReportRow(status, reason string) bool {
	if status == "trim-only" {
		return false
	}
	if status != "skipped" {
		return false
	}
	switch reason {
	case "choice_size_rule", "manual_crop_options", "nonuniform_or_photographic_background", "photographic_color_variation":
		return false
	default:
		return true
	}
}

func lowConfidenceFileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func formatLowConfidenceWorklist(rows []lowConfidenceWorkRow) string {
	var builder strings.Builder
	builder.WriteString("content_path\tsource_pdf\tlow_confidence_images\ttarget_images\n")
	for _, row := range rows {
		fmt.Fprintf(&builder, "%s\t%s\t%d\t%s\n", row.ContentPath, row.SourcePDF, row.LowConfidenceImages, strings.Join(row.TargetImages, ","))
	}
	return builder.String()
}

func readNamedTSV(input io.Reader) ([]map[string]string, error) {
	reader := csv.NewReader(input)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	for index := range header {
		header[index] = strings.TrimSpace(header[index])
	}
	var rows []map[string]string
	for {
		fields, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		row := make(map[string]string, len(header))
		for index, name := range header {
			if index < len(fields) {
				row[name] = strings.TrimSpace(fields[index])
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func failLowConfidence(err error) {
	_, _ = fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

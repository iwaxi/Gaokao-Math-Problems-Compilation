package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type CompressionBenchmark struct {
	Level       int
	WallSeconds float64
	Bytes       int64
}

var elapsedPattern = regexp.MustCompile(`elapsed=([0-9]+(?:\.[0-9]+)?)`)

func LoadReportInputs(root string) ([]ExperimentResult, map[string]ValidationResult, error) {
	resultPaths, err := filepath.Glob(filepath.Join(root, "*", "result.json"))
	if err != nil {
		return nil, nil, err
	}
	var results []ExperimentResult
	for _, path := range resultPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var result ExperimentResult
		if err := json.Unmarshal(data, &result); err != nil {
			continue
		}
		if result.Name != "" {
			results = append(results, result)
		}
	}
	validations := make(map[string]ValidationResult)
	validationPaths, err := filepath.Glob(filepath.Join(root, "validation", "*.json"))
	if err != nil {
		return nil, nil, err
	}
	for _, path := range validationPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		var validation ValidationResult
		if err := json.Unmarshal(data, &validation); err != nil {
			return nil, nil, fmt.Errorf("decode %s: %w", path, err)
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		validations[name] = validation
	}
	return results, validations, nil
}

func RenderReport(results []ExperimentResult, validations map[string]ValidationResult) string {
	type ranked struct {
		name  string
		valid bool
		wall  time.Duration
		pages int
	}
	rows := make([]ranked, 0, len(results))
	var baselineWall time.Duration
	baselineName := "direct-pdf"
	for _, result := range results {
		wall := result.Wall
		if wall == 0 {
			for _, command := range result.Commands {
				wall += command.Wall
			}
		}
		validation, exists := validations[result.Name]
		valid := result.Convergence.Converged && exists && validation.Valid
		rows = append(rows, ranked{name: result.Name, valid: valid, wall: wall, pages: result.Pages})
		if result.Name == "direct-pdf" && baselineWall == 0 {
			baselineWall = wall
		}
		if result.Name == "direct-nonstop" {
			baselineName = result.Name
			baselineWall = wall
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].valid != rows[j].valid {
			return rows[i].valid
		}
		return rows[i].wall < rows[j].wall
	})

	var output strings.Builder
	output.WriteString("# Compilation-answer Build Experiments\n\n")
	if len(rows) > 0 && rows[0].valid {
		fmt.Fprintf(&output, "Observed fastest valid run: `%s`. End-to-end runs contain CPU-frequency and background-load variance; use paired component measurements for build recommendations.\n\n", rows[0].name)
	} else {
		output.WriteString("Observed fastest valid run: none; no candidate passed validation.\n\n")
	}
	fmt.Fprintf(&output, "| Experiment | Status | Wall time | Speedup vs %s | Pages |\n", baselineName)
	output.WriteString("|---|---:|---:|---:|---:|\n")
	for _, row := range rows {
		status := "invalid"
		if row.valid {
			status = "valid"
		}
		speedup := "-"
		if baselineWall > 0 {
			speedup = fmt.Sprintf("%.1f%%", 100*(1-float64(row.wall)/float64(baselineWall)))
		}
		fmt.Fprintf(&output, "| %s | %s | %s | %s | %d |\n", row.name, status, formatDuration(row.wall), speedup, row.pages)
	}
	output.WriteString("\n## Validation evidence\n\n")
	for _, row := range rows {
		validation, exists := validations[row.name]
		if !exists {
			fmt.Fprintf(&output, "- `%s`: not validated.\n", row.name)
			continue
		}
		if validation.Valid {
			fmt.Fprintf(&output, "- `%s`: valid.\n", row.name)
			continue
		}
		fmt.Fprintf(&output, "- `%s`: invalid; text pages %s; rendered pages %s.\n", row.name, joinInts(validation.TextMismatchedPages), joinInts(validation.MismatchedPages))
	}
	return output.String()
}

func LoadCompressionBenchmarks(root string) ([]CompressionBenchmark, error) {
	paths, err := filepath.Glob(filepath.Join(root, "compression", "z*.time"))
	if err != nil {
		return nil, err
	}
	var benchmarks []CompressionBenchmark
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		level, err := strconv.Atoi(strings.TrimPrefix(name, "z"))
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		match := elapsedPattern.FindStringSubmatch(string(data))
		if match == nil {
			return nil, fmt.Errorf("parse elapsed time from %s", path)
		}
		seconds, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(filepath.Join(root, "compression", fmt.Sprintf("answer-z%d.pdf", level)))
		if err != nil {
			return nil, err
		}
		benchmarks = append(benchmarks, CompressionBenchmark{Level: level, WallSeconds: seconds, Bytes: info.Size()})
	}
	sort.Slice(benchmarks, func(i, j int) bool { return benchmarks[i].Level < benchmarks[j].Level })
	return benchmarks, nil
}

func RenderCompressionReport(benchmarks []CompressionBenchmark) string {
	if len(benchmarks) == 0 {
		return ""
	}
	var level3, level9 *CompressionBenchmark
	for index := range benchmarks {
		switch benchmarks[index].Level {
		case 3:
			level3 = &benchmarks[index]
		case 9:
			level9 = &benchmarks[index]
		}
	}
	var output strings.Builder
	output.WriteString("\n## Paired xdvipdfmx compression benchmark\n\n")
	if level3 != nil && level9 != nil {
		fmt.Fprintf(&output, "Recommended build configuration: two XeLaTeX `-no-pdf` passes followed by one `xdvipdfmx -z 3` conversion. Same XDV saved %.2f s versus level 9; PDF size changed from %.1f MiB to %.1f MiB.\n\n", level9.WallSeconds-level3.WallSeconds, float64(level9.Bytes)/(1024*1024), float64(level3.Bytes)/(1024*1024))
	}
	output.WriteString("| Compression | Conversion | PDF size |\n")
	output.WriteString("|---:|---:|---:|\n")
	for _, benchmark := range benchmarks {
		fmt.Fprintf(&output, "| %d | %.2f s | %.1f MiB |\n", benchmark.Level, benchmark.WallSeconds, float64(benchmark.Bytes)/(1024*1024))
	}
	return output.String()
}

func joinInts(values []int) string {
	if len(values) == 0 {
		return "none"
	}
	parts := make([]string, len(values))
	for index, value := range values {
		parts[index] = strconv.Itoa(value)
	}
	return strings.Join(parts, ",")
}

func formatDuration(duration time.Duration) string {
	totalSeconds := int64(duration.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", totalSeconds/60, totalSeconds%60)
}

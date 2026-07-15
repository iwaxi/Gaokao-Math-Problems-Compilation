package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderReportRanksOnlyValidCandidates(t *testing.T) {
	results := []ExperimentResult{
		{Name: "cold", Commands: []CommandResult{{Wall: 5 * time.Minute}, {Wall: 5 * time.Minute}, {Wall: time.Minute}}, Convergence: ConvergenceResult{Converged: true}, Pages: 3726},
		{Name: "fast-invalid", Wall: 30 * time.Second, Commands: []CommandResult{{Wall: time.Minute}}, Convergence: ConvergenceResult{Converged: false}, Pages: 100},
	}
	validations := map[string]ValidationResult{
		"cold":         {Valid: true},
		"fast-invalid": {Valid: false},
	}
	report := RenderReport(results, validations)
	if !strings.Contains(report, "Observed fastest valid run: `cold`") {
		t.Fatalf("report did not recommend valid result:\n%s", report)
	}
	if !strings.Contains(report, "fast-invalid | invalid") {
		t.Fatalf("report omitted invalid result:\n%s", report)
	}
	if !strings.Contains(report, "fast-invalid | invalid | 0:30") {
		t.Fatalf("report did not use overall wall time:\n%s", report)
	}
}

func TestLoadReportInputsReadsExperimentAndValidationFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cold"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "validation"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(filepath.Join(root, "cold", "result.json"), ExperimentResult{Name: "cold", Pages: 3726}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(filepath.Join(root, "validation", "cold.json"), ValidationResult{Candidate: "cold.pdf", Valid: true}); err != nil {
		t.Fatal(err)
	}
	results, validations, err := LoadReportInputs(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Name != "cold" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if !validations["cold"].Valid {
		t.Fatalf("unexpected validations: %+v", validations)
	}
}

func TestRenderReportShowsSpeedupAgainstDirectPDF(t *testing.T) {
	results := []ExperimentResult{
		{Name: "direct-pdf", Wall: 12 * time.Minute, Convergence: ConvergenceResult{Converged: true}, Pages: 3726},
		{Name: "cold", Wall: 9 * time.Minute, Convergence: ConvergenceResult{Converged: true}, Pages: 3726},
	}
	validations := map[string]ValidationResult{
		"direct-pdf": {Valid: true},
		"cold":       {Valid: true},
	}
	report := RenderReport(results, validations)
	if !strings.Contains(report, "cold | valid | 9:00 | 25.0%") {
		t.Fatalf("report omitted speedup against direct PDF:\n%s", report)
	}
}

func TestRenderReportListsInvalidPageEvidence(t *testing.T) {
	results := []ExperimentResult{{Name: "parallel", Wall: 2 * time.Minute, Convergence: ConvergenceResult{Converged: true}, Pages: 3726}}
	validations := map[string]ValidationResult{
		"parallel": {Valid: false, TextMismatchedPages: []int{641, 807}, MismatchedPages: []int{641, 807}},
	}
	report := RenderReport(results, validations)
	if !strings.Contains(report, "`parallel`: invalid; text pages 641,807; rendered pages 641,807") {
		t.Fatalf("report omitted mismatch evidence:\n%s", report)
	}
}

func TestRenderCompressionReportShowsPairedSavings(t *testing.T) {
	benchmarks := []CompressionBenchmark{
		{Level: 0, WallSeconds: 5.67, Bytes: 1056964608},
		{Level: 3, WallSeconds: 13.56, Bytes: 108725829},
		{Level: 9, WallSeconds: 67.31, Bytes: 98708395},
	}
	report := RenderCompressionReport(benchmarks)
	if !strings.Contains(report, "xdvipdfmx -z 3") {
		t.Fatalf("compression report omitted recommendation:\n%s", report)
	}
	if !strings.Contains(report, "53.75 s") {
		t.Fatalf("compression report omitted paired savings:\n%s", report)
	}
}

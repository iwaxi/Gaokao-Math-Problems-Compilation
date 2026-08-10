package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildLowConfidenceWorklistDeduplicatesPapersAndPreservesImageCounts(t *testing.T) {
	root := t.TempDir()
	for _, content := range []string{"content/2022/b.tex", "content/2024/a.tex"} {
		path := filepath.Join(root, filepath.FromSlash(content))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report := strings.NewReader("path\tstatus\treason\ttrim\nimg/2024/a/q1.png\tskipped\tlow\t\nimg/2024/a/q2.png\ttrim-only\ttrim\t2bp 0bp 0bp 0bp\nimg/2023/missing/q1.png\tskipped\tlow\t\nimg/2022/b/q1.png\tskipped\tlow\t\nimg/2022/b/q2.png\tmapped\t\t0bp 0bp 0bp 0bp\n")
	manifest := strings.NewReader("content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tcompleted\t-\ncontent/2022/b.tex\tsource/b.pdf\tprocessing\t-\n")
	result, stats, err := buildLowConfidenceWorklist(root, report, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.LowConfidenceImages != 3 || stats.SelectedPapers != 2 || stats.MissingContent != 1 || stats.ScaleOnly != 1 {
		t.Fatalf("stats=%+v", stats)
	}
	if len(result) != 2 || result[0].ContentPath != "content/2022/b.tex" || result[1].ContentPath != "content/2024/a.tex" {
		t.Fatalf("result=%+v", result)
	}
	if result[1].LowConfidenceImages != 1 || result[1].SourcePDF != "source/a.pdf" {
		t.Fatalf("2024 row=%+v", result[1])
	}
	want := "content_path\tsource_pdf\tlow_confidence_images\ttarget_images\ncontent/2022/b.tex\tsource/b.pdf\t1\timg/2022/b/q1.png\ncontent/2024/a.tex\tsource/a.pdf\t1\timg/2024/a/q1.png\n"
	if got := formatLowConfidenceWorklist(result); got != want {
		t.Fatalf("formatted:\n%s\nwant:\n%s", got, want)
	}
}

func TestBuildLowConfidenceWorklistExcludesHashMatchedTrimPass(t *testing.T) {
	root := t.TempDir()
	writeLowConfidenceFixture(t, root, "content/2024/a.tex", "test")
	payload := []byte("stable image bytes")
	writeLowConfidenceFixture(t, root, "img/2024/a/q1.png", string(payload))
	digest := sha256.Sum256(payload)
	hash := hex.EncodeToString(digest[:])
	report := strings.NewReader("path\tstatus\treason\ttrim\nimg/2024/a/q1.png\ttrim-only\tno_repeated_label_height\t2bp 0bp 0bp 0bp\n")
	manifest := strings.NewReader("content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tcompleted\t-\n")
	passes := strings.NewReader("path\thash\tpassed_at\nimg/2024/a/q1.png\t" + hash + "\t2026-08-09T12:00:00+08:00\n")
	rows, stats, err := buildLowConfidenceWorklist(root, report, manifest, passes)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 || stats.PassedTrim != 1 {
		t.Fatalf("rows=%+v stats=%+v", rows, stats)
	}
}

func TestBuildLowConfidenceWorklistExcludesPendingAndPolicySkips(t *testing.T) {
	root := t.TempDir()
	writeLowConfidenceFixture(t, root, "content/2024/a.tex", "test")
	report := strings.NewReader("path\tstatus\treason\nimg/2024/a/q1.png\tpending\tawaiting_detection\nimg/2024/a/q2.png\tskipped\tchoice_size_rule\nimg/2024/a/q3.png\tskipped\tmanual_crop_options\nimg/2024/a/q4.png\tskipped\tnonuniform_or_photographic_background\nimg/2024/a/q5.png\tskipped\tlow_detector_confidence\n")
	manifest := strings.NewReader("content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tcompleted\t-\n")
	rows, stats, err := buildLowConfidenceWorklist(root, report, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].LowConfidenceImages != 1 || len(rows[0].TargetImages) != 1 || rows[0].TargetImages[0] != "img/2024/a/q5.png" {
		t.Fatalf("rows=%+v", rows)
	}
	if stats.LowConfidenceImages != 1 || stats.PolicySkipped != 4 {
		t.Fatalf("stats=%+v", stats)
	}
}

func TestBuildLowConfidenceWorklistExcludesEveryTrimOnlyRow(t *testing.T) {
	root := t.TempDir()
	writeLowConfidenceFixture(t, root, "content/2024/a.tex", "test")
	report := strings.NewReader("path\tstatus\treason\ttrim\nimg/2024/a/q1.png\ttrim-only\tno_repeated_label_height\t0bp 0bp 0bp 0bp\nimg/2024/a/q2.png\ttrim-only\tno_repeated_label_height\t2bp 0bp 0bp 0bp\n")
	manifest := strings.NewReader("content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tcompleted\t-\n")
	rows, stats, err := buildLowConfidenceWorklist(root, report, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows=%+v", rows)
	}
	if stats.ScaleOnly != 2 {
		t.Fatalf("stats=%+v", stats)
	}
}

func writeLowConfidenceFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

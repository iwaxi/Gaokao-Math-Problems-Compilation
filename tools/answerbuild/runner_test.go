package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTimedCapturesOutputAndExitStatus(t *testing.T) {
	if len(os.Args) > 0 && os.Args[len(os.Args)-1] == "--answerbuild-helper" {
		_, _ = os.Stdout.WriteString("runner output\n")
		os.Exit(7)
	}

	dir := t.TempDir()
	logPath := filepath.Join(dir, "command.log")
	result, err := RunTimed(
		context.Background(),
		dir,
		logPath,
		os.Args[0], "-test.run=TestRunTimedCapturesOutputAndExitStatus",
		"--", "--answerbuild-helper",
	)
	if err == nil {
		t.Fatal("RunTimed returned nil error for exit status 7")
	}
	if result.ExitCode != 7 {
		t.Fatalf("ExitCode = %d, want 7", result.ExitCode)
	}
	if result.Wall <= 0 {
		t.Fatalf("Wall = %s, want positive duration", result.Wall)
	}
	data, readErr := os.ReadFile(logPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !strings.Contains(string(data), "runner output") {
		t.Fatalf("log does not contain helper output: %q", data)
	}
}

func TestSnapshotArtifactsAndCompare(t *testing.T) {
	dir := t.TempDir()
	job := "answer-cold"
	write := func(ext, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, job+ext), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(".aux", "aux-pass-one\n")
	write(".toc", "toc-stable\n")
	first, err := SnapshotArtifacts(dir, job, "pass1")
	if err != nil {
		t.Fatal(err)
	}
	if first.Label != "pass1" || first.AUXHash == "" || first.TOCHash == "" {
		t.Fatalf("unexpected first snapshot: %+v", first)
	}

	write(".aux", "aux-pass-two\n")
	second, err := SnapshotArtifacts(dir, job, "pass2")
	if err != nil {
		t.Fatal(err)
	}
	comparison := CompareSnapshots(first, second)
	if comparison.AUXEqual {
		t.Fatal("AUXEqual = true, want false")
	}
	if !comparison.TOCEqual {
		t.Fatal("TOCEqual = false, want true")
	}
	if comparison.Converged {
		t.Fatal("Converged = true, want false")
	}
}

func TestSnapshotArtifactsRejectsMissingFiles(t *testing.T) {
	_, err := SnapshotArtifacts(t.TempDir(), "answer-cold", "pass1")
	if err == nil {
		t.Fatal("SnapshotArtifacts returned nil error for missing files")
	}
}

func TestCompareSnapshotsIgnoresOnlyAbsoluteLastPage(t *testing.T) {
	dir := t.TempDir()
	job := "answer-cold"
	write := func(label, content string) ArtifactSnapshot {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, job+".aux"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, job+".toc"), []byte("stable toc\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot, err := SnapshotArtifacts(dir, job, label)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	first := write("pass1", "\\relax\n\\gdef \\@abspage@last{3713}\n")
	second := write("pass2", "\\relax\n\\gdef \\@abspage@last{3726}\n")
	comparison := CompareSnapshots(first, second)
	if comparison.AUXEqual {
		t.Fatal("AUXEqual = true, want raw files to differ")
	}
	if !comparison.AUXSemanticEqual || !comparison.TOCEqual || !comparison.Converged {
		t.Fatalf("absolute last page prevented semantic convergence: %+v", comparison)
	}
}

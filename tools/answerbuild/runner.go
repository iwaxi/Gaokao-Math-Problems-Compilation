package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

type CommandResult struct {
	Wall          time.Duration `json:"wall"`
	UserSeconds   float64       `json:"user_seconds"`
	SystemSeconds float64       `json:"system_seconds"`
	MaxRSSKiB     int64         `json:"max_rss_kib"`
	ExitCode      int           `json:"exit_code"`
	LogPath       string        `json:"log_path"`
}

type ArtifactSnapshot struct {
	Label           string `json:"label"`
	AUXHash         string `json:"aux_sha256"`
	AUXSemanticHash string `json:"aux_semantic_sha256"`
	TOCHash         string `json:"toc_sha256"`
	AUXPath         string `json:"aux_path"`
	TOCPath         string `json:"toc_path"`
}

type ConvergenceResult struct {
	AUXEqual         bool `json:"aux_equal"`
	AUXSemanticEqual bool `json:"aux_semantic_equal"`
	TOCEqual         bool `json:"toc_equal"`
	Converged        bool `json:"converged"`
}

var artifactLabelPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var absoluteLastPagePattern = regexp.MustCompile(`(?m)^\\gdef \\@abspage@last\{[0-9]+\}\r?$`)

func RunTimed(ctx context.Context, dir string, stdoutPath string, argv ...string) (CommandResult, error) {
	result := CommandResult{ExitCode: -1, LogPath: stdoutPath}
	if len(argv) == 0 {
		return result, errors.New("missing command")
	}
	if err := os.MkdirAll(filepath.Dir(stdoutPath), 0o755); err != nil {
		return result, fmt.Errorf("create log directory: %w", err)
	}
	logFile, err := os.Create(stdoutPath)
	if err != nil {
		return result, fmt.Errorf("create command log: %w", err)
	}
	defer logFile.Close()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	started := time.Now()
	err = cmd.Run()
	result.Wall = time.Since(started)
	if cmd.ProcessState != nil {
		result.UserSeconds = cmd.ProcessState.UserTime().Seconds()
		result.SystemSeconds = cmd.ProcessState.SystemTime().Seconds()
		result.ExitCode = cmd.ProcessState.ExitCode()
		if usage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			result.MaxRSSKiB = usage.Maxrss
		}
	}
	if err != nil {
		return result, fmt.Errorf("run %q: %w", argv[0], err)
	}
	return result, nil
}

func SnapshotArtifacts(dir, job, label string) (ArtifactSnapshot, error) {
	if !artifactLabelPattern.MatchString(label) {
		return ArtifactSnapshot{}, fmt.Errorf("invalid snapshot label %q", label)
	}
	auxSource := filepath.Join(dir, job+".aux")
	tocSource := filepath.Join(dir, job+".toc")
	auxData, err := os.ReadFile(auxSource)
	if err != nil {
		return ArtifactSnapshot{}, fmt.Errorf("read aux: %w", err)
	}
	tocData, err := os.ReadFile(tocSource)
	if err != nil {
		return ArtifactSnapshot{}, fmt.Errorf("read toc: %w", err)
	}
	auxCopy := filepath.Join(dir, job+"."+label+".aux")
	tocCopy := filepath.Join(dir, job+"."+label+".toc")
	if err := os.WriteFile(auxCopy, auxData, 0o600); err != nil {
		return ArtifactSnapshot{}, fmt.Errorf("write aux snapshot: %w", err)
	}
	if err := os.WriteFile(tocCopy, tocData, 0o600); err != nil {
		return ArtifactSnapshot{}, fmt.Errorf("write toc snapshot: %w", err)
	}
	return ArtifactSnapshot{
		Label:           label,
		AUXHash:         digest(auxData),
		AUXSemanticHash: digest(absoluteLastPagePattern.ReplaceAll(auxData, []byte(`\gdef \@abspage@last{<ignored>}`))),
		TOCHash:         digest(tocData),
		AUXPath:         auxCopy,
		TOCPath:         tocCopy,
	}, nil
}

func CompareSnapshots(a, b ArtifactSnapshot) ConvergenceResult {
	result := ConvergenceResult{
		AUXEqual:         a.AUXHash == b.AUXHash,
		AUXSemanticEqual: a.AUXSemanticHash == b.AUXSemanticHash,
		TOCEqual:         a.TOCHash == b.TOCHash,
	}
	result.Converged = result.AUXSemanticEqual && result.TOCEqual
	return result
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

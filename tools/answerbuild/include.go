package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

var yearInputPattern = regexp.MustCompile(`\\input\{\./index/([0-9]{4})\.tex\}`)

func BuildIncludeVariant(source []byte) ([]byte, int, error) {
	count := 0
	variant := yearInputPattern.ReplaceAllFunc(source, func(match []byte) []byte {
		parts := yearInputPattern.FindSubmatch(match)
		count++
		return []byte(`\clearpage\include{index/` + string(parts[1]) + `}`)
	})
	if count == 0 {
		return nil, 0, errors.New("source contains no year-level index inputs")
	}
	return variant, count, nil
}

func RunInclude(ctx context.Context, repoRoot, sourceRoot, outDir, entry string) (ExperimentResult, error) {
	source, err := os.ReadFile(filepath.Join(sourceRoot, entry))
	if err != nil {
		return ExperimentResult{}, err
	}
	variant, count, err := BuildIncludeVariant(source)
	if err != nil {
		return ExperimentResult{}, err
	}
	years, err := DiscoverYears(sourceRoot, entry)
	if err != nil {
		return ExperimentResult{}, err
	}
	if count != len(years) {
		return ExperimentResult{}, fmt.Errorf("include replacement count %d does not match %d years", count, len(years))
	}
	generatedDir := filepath.Join(repoRoot, "tmp", "answerbuild", "generated")
	if err := os.MkdirAll(generatedDir, 0o755); err != nil {
		return ExperimentResult{}, err
	}
	generatedEntry := filepath.Join(generatedDir, "Compilation-answer-include.tex")
	if err := os.WriteFile(generatedEntry, variant, 0o600); err != nil {
		return ExperimentResult{}, err
	}
	return RunCold(ctx, ColdConfig{
		RepoRoot:      repoRoot,
		SourceRoot:    sourceRoot,
		OutDir:        outDir,
		JobName:       "answer-include",
		Entry:         generatedEntry,
		Name:          "include-ordered",
		OutputSubdirs: []string{"index"},
	})
}

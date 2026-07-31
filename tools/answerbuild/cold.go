package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type ColdConfig struct {
	RepoRoot         string
	SourceRoot       string
	OutDir           string
	JobName          string
	Entry            string
	Name             string
	InitialTOC       []byte
	OutputSubdirs    []string
	DirectPDF        bool
	FirstPassEntry   string
	Interaction      string
	CompressionLevel *int
}

type ExperimentResult struct {
	Name                   string            `json:"name"`
	Wall                   time.Duration     `json:"wall"`
	InputRoot              string            `json:"input_root"`
	InputFingerprintBefore string            `json:"input_fingerprint_before"`
	InputFingerprintAfter  string            `json:"input_fingerprint_after"`
	SourceStateEqual       bool              `json:"source_state_equal"`
	Commands               []CommandResult   `json:"commands"`
	PassOne                ArtifactSnapshot  `json:"pass_one"`
	PassTwo                ArtifactSnapshot  `json:"pass_two"`
	Convergence            ConvergenceResult `json:"convergence"`
	Pages                  int               `json:"pages"`
	PDFPath                string            `json:"pdf_path"`
	Warnings               []string          `json:"warnings"`
	Error                  string            `json:"error,omitempty"`
}

func ColdCommands(cfg ColdConfig) ([][]string, error) {
	if cfg.JobName == "" || cfg.JobName == "Compilation-answer" {
		return nil, errors.New("job name must be unique and must not be Compilation-answer")
	}
	if cfg.Entry == "" {
		return nil, errors.New("entry file is required")
	}
	out, err := filepath.Abs(cfg.OutDir)
	if err != nil {
		return nil, fmt.Errorf("resolve output directory: %w", err)
	}
	xelatex := []string{
		"xelatex",
		"-synctex=1",
		`-cnf-line=main_memory=8000000`,
		`-cnf-line=extra_mem_top=10000000`,
	}
	if !cfg.DirectPDF {
		xelatex = append(xelatex, "-no-pdf")
	}
	interaction := cfg.Interaction
	if interaction == "" {
		interaction = "batchmode"
	}
	if interaction != "batchmode" && interaction != "nonstopmode" {
		return nil, fmt.Errorf("unsupported interaction mode %q", interaction)
	}
	xelatex = append(xelatex,
		"-interaction="+interaction,
		"-halt-on-error",
		"-jobname="+cfg.JobName,
		"-output-directory="+out,
	)
	firstEntry := cfg.FirstPassEntry
	if firstEntry == "" {
		firstEntry = cfg.Entry
	}
	commands := [][]string{
		append(append([]string(nil), xelatex...), firstEntry),
		append(append([]string(nil), xelatex...), cfg.Entry),
	}
	if !cfg.DirectPDF {
		conversion := []string{filepath.Join(cfg.RepoRoot, "tools", "answerbuild", "atomic-xdvipdfmx"), "-E"}
		if cfg.CompressionLevel != nil {
			if *cfg.CompressionLevel < 0 || *cfg.CompressionLevel > 9 {
				return nil, fmt.Errorf("compression level must be between 0 and 9")
			}
			conversion = append(conversion, "-z", strconv.Itoa(*cfg.CompressionLevel))
		}
		conversion = append(conversion, filepath.Join(out, cfg.JobName+".xdv"), filepath.Join(out, cfg.JobName+".pdf"))
		commands = append(commands, conversion)
	}
	return commands, nil
}

func PrepareOutputDir(repoRoot, outDir string) error {
	repo, err := filepath.Abs(repoRoot)
	if err != nil {
		return fmt.Errorf("resolve repository root: %w", err)
	}
	out, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	base := filepath.Join(repo, "tmp", "answerbuild")
	rel, err := filepath.Rel(base, out)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("unsafe output directory %q: must be below %s", out, base)
	}
	if err := os.RemoveAll(out); err != nil {
		return fmt.Errorf("remove previous experiment: %w", err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	return nil
}

func PrepareColdOutput(cfg ColdConfig) error {
	if err := PrepareOutputDir(cfg.RepoRoot, cfg.OutDir); err != nil {
		return err
	}
	if len(cfg.InitialTOC) == 0 {
		for _, subdir := range cfg.OutputSubdirs {
			if err := os.MkdirAll(filepath.Join(cfg.OutDir, subdir), 0o755); err != nil {
				return fmt.Errorf("create output subdirectory: %w", err)
			}
		}
		return nil
	}
	path := filepath.Join(cfg.OutDir, cfg.JobName+".toc")
	if err := os.WriteFile(path, cfg.InitialTOC, 0o600); err != nil {
		return fmt.Errorf("write initial TOC: %w", err)
	}
	for _, subdir := range cfg.OutputSubdirs {
		if err := os.MkdirAll(filepath.Join(cfg.OutDir, subdir), 0o755); err != nil {
			return fmt.Errorf("create output subdirectory: %w", err)
		}
	}
	return nil
}

func RunCold(ctx context.Context, cfg ColdConfig) (result ExperimentResult, err error) {
	started := time.Now()
	result.Name = cfg.Name
	if result.Name == "" {
		result.Name = "cold"
	}
	if cfg.SourceRoot == "" {
		cfg.SourceRoot = cfg.RepoRoot
	}
	result.InputRoot = cfg.SourceRoot
	if err := PrepareColdOutput(cfg); err != nil {
		return result, err
	}
	commands, err := ColdCommands(cfg)
	if err != nil {
		return result, err
	}
	result.InputFingerprintBefore, err = FingerprintBuildInputs(cfg.SourceRoot)
	if err != nil {
		return result, err
	}
	defer func() {
		result.Wall = time.Since(started)
		state, stateErr := FingerprintBuildInputs(cfg.SourceRoot)
		if stateErr == nil {
			SetInputFingerprint(&result, state)
		}
		if err != nil {
			result.Error = err.Error()
		}
		_ = writeJSONAtomic(filepath.Join(cfg.OutDir, "result.json"), result)
	}()

	passOne, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(cfg.OutDir, "pass1.stdout.log"), commands[0]...)
	result.Commands = append(result.Commands, passOne)
	if runErr != nil {
		return result, runErr
	}
	result.PassOne, err = SnapshotArtifacts(cfg.OutDir, cfg.JobName, "pass1")
	if err != nil {
		return result, err
	}

	passTwo, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(cfg.OutDir, "pass2.stdout.log"), commands[1]...)
	result.Commands = append(result.Commands, passTwo)
	if runErr != nil {
		return result, runErr
	}
	result.PassTwo, err = SnapshotArtifacts(cfg.OutDir, cfg.JobName, "pass2")
	if err != nil {
		return result, err
	}
	result.Convergence = CompareSnapshots(result.PassOne, result.PassTwo)

	if !cfg.DirectPDF {
		conversion, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(cfg.OutDir, "xdvipdfmx.stdout.log"), commands[2]...)
		result.Commands = append(result.Commands, conversion)
		if runErr != nil {
			return result, runErr
		}
	}
	result.PDFPath = filepath.Join(cfg.OutDir, cfg.JobName+".pdf")
	result.Pages, err = pdfPages(result.PDFPath)
	if err != nil {
		return result, err
	}
	result.Warnings, err = referenceWarnings(filepath.Join(cfg.OutDir, cfg.JobName+".log"))
	if err != nil {
		return result, err
	}
	if err := EnsureConverged(result); err != nil {
		return result, err
	}
	stateAfter, err := FingerprintBuildInputs(cfg.SourceRoot)
	if err != nil {
		return result, err
	}
	SetInputFingerprint(&result, stateAfter)
	if !result.SourceStateEqual {
		return result, errors.New("source state changed during experiment")
	}
	return result, nil
}

func EnsureConverged(result ExperimentResult) error {
	if !result.Convergence.Converged {
		return errors.New("two-pass auxiliary files did not converge")
	}
	if len(result.Warnings) > 0 {
		return fmt.Errorf("reference warnings remain: %s", strings.Join(result.Warnings, ", "))
	}
	return nil
}

func SetInputFingerprint(result *ExperimentResult, after string) {
	result.InputFingerprintAfter = after
	result.SourceStateEqual = result.InputFingerprintBefore == after
}

func pdfPages(path string) (int, error) {
	output, err := exec.Command("pdfinfo", path).Output()
	if err != nil {
		return 0, fmt.Errorf("read PDF info: %w", err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		if strings.HasPrefix(line, "Pages:") {
			pages, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
			if convErr != nil {
				return 0, fmt.Errorf("parse page count: %w", convErr)
			}
			return pages, nil
		}
	}
	return 0, errors.New("pdfinfo did not report page count")
}

func referenceWarnings(logPath string) ([]string, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return nil, fmt.Errorf("read XeLaTeX log: %w", err)
	}
	needles := []string{
		"Rerun to get cross-references right",
		"There were undefined references",
		"Label(s) may have changed",
	}
	var warnings []string
	for _, needle := range needles {
		if strings.Contains(string(data), needle) {
			warnings = append(warnings, needle)
		}
	}
	return warnings, nil
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temporary JSON: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace JSON: %w", err)
	}
	return nil
}

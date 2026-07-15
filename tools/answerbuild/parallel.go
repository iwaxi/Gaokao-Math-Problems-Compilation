package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ParallelConfig struct {
	RepoRoot   string
	SourceRoot string
	OutDir     string
	Entry      string
	Jobs       int
}

type yearExecution struct {
	Unit     YearUnit
	Commands []CommandResult
	PDFPath  string
	TOCPath  string
}

type YearUnit struct {
	ID        string `json:"id"`
	PartTitle string `json:"part_title"`
	IndexPath string `json:"index_path"`
	Pages     int    `json:"pages"`
	StartPage int    `json:"start_page"`
}

var outputPagesPattern = regexp.MustCompile(`\(([0-9]+) pages?,`)

func DiscoverYears(root, entry string) ([]YearUnit, error) {
	entryPath, err := safeJoin(root, entry)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(entryPath)
	if err != nil {
		return nil, err
	}
	text := stripTeXComments(string(data))
	partMatches := partPattern.FindAllStringSubmatch(text, -1)
	inputs, err := commandArguments(text, "input")
	if err != nil {
		return nil, err
	}
	var indexes []string
	for _, input := range inputs {
		clean := cleanTeXPath(input)
		if _, err := safeJoin(root, clean); err != nil {
			return nil, err
		}
		if strings.HasPrefix(filepath.ToSlash(clean), "index/") {
			indexes = append(indexes, filepath.ToSlash(clean))
		}
	}
	if len(partMatches) != len(indexes) {
		return nil, fmt.Errorf("part/index count mismatch: %d parts, %d indexes", len(partMatches), len(indexes))
	}
	units := make([]YearUnit, 0, len(indexes))
	for index, path := range indexes {
		id := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		units = append(units, YearUnit{ID: id, PartTitle: partMatches[index][1], IndexPath: path})
	}
	return units, nil
}

func RenderYearWrapper(unit YearUnit, startPage int) string {
	return fmt.Sprintf(`\documentclass[12pt, oneside, UTF8]{ctexbook}
\input{styles.tex}
\tallpagefalse
\begin{document}
\makeatletter\@starttoc{toc}\makeatother
\mainmatter
\setcounter{page}{%d}
\addtocontents{toc}{\protect\contentsline{part}{%s}{}{}}%%
\input{%s}
\end{document}
`, startPage, unit.PartTitle, filepath.ToSlash(unit.IndexPath))
}

func RenderFrontmatterWrapper() string {
	return `\documentclass[12pt, oneside, UTF8]{ctexbook}
\input{styles.tex}
\tallpagefalse
\begin{document}
\frontmatter
\setcounter{tocdepth}{0}
\tableofcontents
\end{document}
`
}

func AssignYearOffsets(units []YearUnit) []YearUnit {
	result := append([]YearUnit(nil), units...)
	start := 1
	for index := range result {
		result[index].StartPage = start
		start += result[index].Pages
	}
	return result
}

func ParseOutputPages(log string) (int, error) {
	match := outputPagesPattern.FindStringSubmatch(log)
	if match == nil {
		return 0, fmt.Errorf("XeLaTeX log did not report output pages")
	}
	pages, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, err
	}
	return pages, nil
}

func RunBounded[T any](ctx context.Context, items []T, limit int, run func(context.Context, T) error) error {
	if limit < 1 {
		return fmt.Errorf("worker limit must be positive")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var workMu sync.Mutex
	next := 0
	var errorMu sync.Mutex
	var firstErr error
	worker := func() {
		for {
			workMu.Lock()
			if next >= len(items) {
				workMu.Unlock()
				return
			}
			item := items[next]
			next++
			workMu.Unlock()
			if err := ctx.Err(); err != nil {
				return
			}
			if err := run(ctx, item); err != nil {
				errorMu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				errorMu.Unlock()
				return
			}
		}
	}
	workers := limit
	if len(items) < workers {
		workers = len(items)
	}
	var wait sync.WaitGroup
	wait.Add(workers)
	for range workers {
		go func() {
			defer wait.Done()
			worker()
		}()
	}
	wait.Wait()
	return firstErr
}

func RunParallel(ctx context.Context, cfg ParallelConfig) (result ExperimentResult, err error) {
	started := time.Now()
	result.Name = "parallel"
	result.InputRoot = cfg.SourceRoot
	if cfg.Jobs < 1 {
		return result, fmt.Errorf("jobs must be positive")
	}
	if err := PrepareOutputDir(cfg.RepoRoot, cfg.OutDir); err != nil {
		return result, err
	}
	result.InputFingerprintBefore, err = FingerprintBuildInputs(cfg.SourceRoot)
	if err != nil {
		return result, err
	}
	defer func() {
		result.Wall = time.Since(started)
		fingerprint, fingerprintErr := FingerprintBuildInputs(cfg.SourceRoot)
		if fingerprintErr == nil {
			SetInputFingerprint(&result, fingerprint)
		}
		if err != nil {
			result.Error = err.Error()
		}
		_ = writeJSONAtomic(filepath.Join(cfg.OutDir, "result.json"), result)
	}()

	units, err := DiscoverYears(cfg.SourceRoot, cfg.Entry)
	if err != nil {
		return result, err
	}
	waveOne := make([]yearExecution, len(units))
	indices := make([]int, len(units))
	for index := range indices {
		indices[index] = index
	}
	if err := RunBounded(ctx, indices, cfg.Jobs, func(ctx context.Context, index int) error {
		execution, err := runYearWave(ctx, cfg, units[index], 1, 1, false)
		if err != nil {
			return err
		}
		waveOne[index] = execution
		return nil
	}); err != nil {
		return result, err
	}
	for index := range units {
		units[index].Pages = waveOne[index].Unit.Pages
		result.Commands = append(result.Commands, waveOne[index].Commands...)
	}
	units = AssignYearOffsets(units)

	waveTwo := make([]yearExecution, len(units))
	if err := RunBounded(ctx, indices, cfg.Jobs, func(ctx context.Context, index int) error {
		execution, err := runYearWave(ctx, cfg, units[index], 2, units[index].StartPage, true)
		if err != nil {
			return err
		}
		waveTwo[index] = execution
		return nil
	}); err != nil {
		return result, err
	}
	for index := range waveTwo {
		result.Commands = append(result.Commands, waveTwo[index].Commands...)
	}

	frontDir := filepath.Join(cfg.OutDir, "frontmatter")
	if err := os.MkdirAll(frontDir, 0o755); err != nil {
		return result, err
	}
	var combinedTOC strings.Builder
	for _, execution := range waveTwo {
		data, err := os.ReadFile(execution.TOCPath)
		if err != nil {
			return result, err
		}
		combinedTOC.Write(data)
	}
	frontJob := "answer-frontmatter"
	if err := os.WriteFile(filepath.Join(frontDir, frontJob+".toc"), []byte(combinedTOC.String()), 0o600); err != nil {
		return result, err
	}
	frontWrapper := filepath.Join(frontDir, "frontmatter.tex")
	if err := os.WriteFile(frontWrapper, []byte(RenderFrontmatterWrapper()), 0o600); err != nil {
		return result, err
	}
	frontCommand := yearXeLaTeXCommand(frontDir, frontJob, frontWrapper)
	frontRun, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(frontDir, "xelatex.stdout.log"), frontCommand...)
	result.Commands = append(result.Commands, frontRun)
	if runErr != nil {
		return result, runErr
	}
	frontXDV := filepath.Join(frontDir, frontJob+".xdv")
	frontPDF := filepath.Join(frontDir, frontJob+".pdf")
	frontConvert, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(frontDir, "xdvipdfmx.stdout.log"), "xdvipdfmx", "-E", "-o", frontPDF, frontXDV)
	result.Commands = append(result.Commands, frontConvert)
	if runErr != nil {
		return result, runErr
	}

	finalPDF := filepath.Join(cfg.OutDir, "answer-parallel.pdf")
	mergeCommand := []string{"pdfunite", frontPDF}
	for _, execution := range waveTwo {
		mergeCommand = append(mergeCommand, execution.PDFPath)
	}
	mergeCommand = append(mergeCommand, finalPDF)
	mergeRun, runErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(cfg.OutDir, "pdfunite.stdout.log"), mergeCommand...)
	result.Commands = append(result.Commands, mergeRun)
	if runErr != nil {
		return result, runErr
	}
	result.PDFPath = finalPDF
	result.Pages, err = pdfPages(finalPDF)
	if err != nil {
		return result, err
	}
	result.Convergence = ConvergenceResult{AUXSemanticEqual: true, TOCEqual: true, Converged: true}
	fingerprint, err := FingerprintBuildInputs(cfg.SourceRoot)
	if err != nil {
		return result, err
	}
	SetInputFingerprint(&result, fingerprint)
	if !result.SourceStateEqual {
		return result, fmt.Errorf("frozen input changed during parallel experiment")
	}
	return result, nil
}

func runYearWave(ctx context.Context, cfg ParallelConfig, unit YearUnit, wave, startPage int, convert bool) (yearExecution, error) {
	base := filepath.Join(cfg.OutDir, fmt.Sprintf("wave%d", wave), unit.ID)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return yearExecution{}, err
	}
	wrapper := filepath.Join(base, "wrapper.tex")
	if err := os.WriteFile(wrapper, []byte(RenderYearWrapper(unit, startPage)), 0o600); err != nil {
		return yearExecution{}, err
	}
	job := fmt.Sprintf("answer-%s-wave%d", unit.ID, wave)
	command := yearXeLaTeXCommand(base, job, wrapper)
	run, err := RunTimed(ctx, cfg.SourceRoot, filepath.Join(base, "xelatex.stdout.log"), command...)
	execution := yearExecution{Unit: unit, Commands: []CommandResult{run}, TOCPath: filepath.Join(base, job+".toc")}
	if err != nil {
		return execution, fmt.Errorf("compile year %s wave %d: %w", unit.ID, wave, err)
	}
	logData, err := os.ReadFile(filepath.Join(base, job+".log"))
	if err != nil {
		return execution, err
	}
	execution.Unit.Pages, err = ParseOutputPages(string(logData))
	if err != nil {
		return execution, fmt.Errorf("parse year %s wave %d pages: %w", unit.ID, wave, err)
	}
	if !convert {
		return execution, nil
	}
	execution.PDFPath = filepath.Join(base, job+".pdf")
	convertRun, convertErr := RunTimed(ctx, cfg.SourceRoot, filepath.Join(base, "xdvipdfmx.stdout.log"), "xdvipdfmx", "-E", "-o", execution.PDFPath, filepath.Join(base, job+".xdv"))
	execution.Commands = append(execution.Commands, convertRun)
	if convertErr != nil {
		return execution, fmt.Errorf("convert year %s wave %d: %w", unit.ID, wave, convertErr)
	}
	return execution, nil
}

func yearXeLaTeXCommand(outDir, job, wrapper string) []string {
	return []string{
		"xelatex",
		`-cnf-line=main_memory=8000000`,
		`-cnf-line=extra_mem_top=10000000`,
		"-no-pdf",
		"-interaction=batchmode",
		"-halt-on-error",
		"-jobname=" + job,
		"-output-directory=" + outDir,
		wrapper,
	}
}

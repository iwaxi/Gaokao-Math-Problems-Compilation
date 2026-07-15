package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "cold":
		if err := runColdCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "build":
		if err := runBuildCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "direct-pdf":
		if err := runDirectPDFCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "draft-first":
		if err := runDraftFirstCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "skeleton":
		if err := runSkeletonCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "validate":
		if err := runValidateCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "report":
		if err := runReportCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "parallel":
		if err := runParallelCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	case "include":
		if err := runIncludeCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "answerbuild:", err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func runBuildCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/build", "build output directory")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	job := flags.String("job", "Compilation-answer-fast", "unique TeX job name")
	compression := flags.Int("compression", 3, "xdvipdfmx compression level from 0 to 9")
	if err := flags.Parse(args); err != nil {
		return err
	}
	result, err := RunCold(context.Background(), ColdConfig{
		RepoRoot:         repo,
		SourceRoot:       repo,
		OutDir:           absoluteFrom(repo, *out),
		JobName:          *job,
		Entry:            *entry,
		Name:             "build",
		CompressionLevel: compression,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func runDraftFirstCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("draft-first", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/draft-first", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	firstEntry := `\PassOptionsToPackage{draft}{graphicx}\input{` + *entry + `}`
	result, err := RunCold(context.Background(), ColdConfig{
		RepoRoot:       repo,
		SourceRoot:     absoluteFrom(repo, *snapshot),
		OutDir:         absoluteFrom(repo, *out),
		JobName:        "answer-draft-first",
		Entry:          *entry,
		Name:           "draft-first",
		FirstPassEntry: firstEntry,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func runDirectPDFCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("direct-pdf", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/direct-pdf", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	name := flags.String("name", "direct-pdf", "experiment name")
	job := flags.String("job", "answer-direct", "unique TeX job name")
	interaction := flags.String("interaction", "batchmode", "batchmode or nonstopmode")
	if err := flags.Parse(args); err != nil {
		return err
	}
	result, err := RunCold(context.Background(), ColdConfig{
		RepoRoot:    repo,
		SourceRoot:  absoluteFrom(repo, *snapshot),
		OutDir:      absoluteFrom(repo, *out),
		JobName:     *job,
		Entry:       *entry,
		Name:        *name,
		DirectPDF:   true,
		Interaction: *interaction,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func runIncludeCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("include", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/include", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	result, err := RunInclude(context.Background(), repo, absoluteFrom(repo, *snapshot), absoluteFrom(repo, *out), *entry)
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func runParallelCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("parallel", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/parallel", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	jobs := flags.Int("jobs", 8, "maximum concurrent year builds")
	if err := flags.Parse(args); err != nil {
		return err
	}
	result, err := RunParallel(context.Background(), ParallelConfig{
		RepoRoot:   repo,
		SourceRoot: absoluteFrom(repo, *snapshot),
		OutDir:     absoluteFrom(repo, *out),
		Entry:      *entry,
		Jobs:       *jobs,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d pdf=%s\n", result.Pages, result.PDFPath)
	return nil
}

func runValidateCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	reference := flags.String("reference", "", "reference PDF")
	candidate := flags.String("candidate", "", "candidate PDF")
	name := flags.String("name", "candidate", "experiment name")
	out := flags.String("out", "tmp/answerbuild/validation", "validation directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *reference == "" || *candidate == "" {
		return fmt.Errorf("-reference and -candidate are required")
	}
	outPath := absoluteFrom(repo, *out)
	renderDir := filepath.Join(outPath, *name+"-renders")
	result, err := ValidatePDF(context.Background(), absoluteFrom(repo, *reference), absoluteFrom(repo, *candidate), renderDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outPath, 0o755); err != nil {
		return err
	}
	if err := writeJSONAtomic(filepath.Join(outPath, *name+".json"), result); err != nil {
		return err
	}
	fmt.Printf("valid=%t pages=%t text=%t rendered=%t mismatches=%v\n", result.Valid, result.PageCountEqual, result.TextEqual, result.RenderedEqual, result.MismatchedPages)
	return nil
}

func runReportCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	root := flags.String("root", "tmp/answerbuild", "experiment root")
	if err := flags.Parse(args); err != nil {
		return err
	}
	rootPath := absoluteFrom(repo, *root)
	results, validations, err := LoadReportInputs(rootPath)
	if err != nil {
		return err
	}
	report := RenderReport(results, validations)
	compression, err := LoadCompressionBenchmarks(rootPath)
	if err != nil {
		return err
	}
	report += RenderCompressionReport(compression)
	path := filepath.Join(rootPath, "report.md")
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

func runSkeletonCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("skeleton", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/skeleton", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	job := flags.String("job", "answer-skeleton", "unique TeX job name")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	outPath := absoluteFrom(repo, *out)
	snapshotPath := absoluteFrom(repo, *snapshot)
	entries, err := ParseEntryGraph(snapshotPath, *entry)
	if err != nil {
		return err
	}
	toc, err := RenderTOCSkeleton(entries, "8888")
	if err != nil {
		return err
	}
	result, err := RunCold(context.Background(), ColdConfig{
		RepoRoot:   repo,
		SourceRoot: snapshotPath,
		OutDir:     outPath,
		JobName:    *job,
		Entry:      *entry,
		Name:       "skeleton",
		InitialTOC: toc,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func runColdCLI(args []string) error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("cold", flag.ContinueOnError)
	out := flags.String("out", "tmp/answerbuild/cold", "experiment output directory")
	snapshot := flags.String("snapshot", "tmp/answerbuild/input", "frozen input snapshot directory")
	reuseSnapshot := flags.Bool("reuse-snapshot", false, "reuse an existing frozen input snapshot")
	job := flags.String("job", "answer-cold", "unique TeX job name")
	entry := flags.String("entry", "Compilation-answer.tex", "TeX entry file")
	name := flags.String("name", "cold", "experiment name")
	compression := flags.Int("compression", 9, "xdvipdfmx compression level from 0 to 9")
	if err := flags.Parse(args); err != nil {
		return err
	}
	outPath := absoluteFrom(repo, *out)
	snapshotPath := absoluteFrom(repo, *snapshot)
	if !*reuseSnapshot {
		if err := CreateInputSnapshot(repo, snapshotPath); err != nil {
			return err
		}
	} else if _, err := os.Stat(filepath.Join(snapshotPath, "Compilation-answer.tex")); err != nil {
		return fmt.Errorf("reuse snapshot: %w", err)
	}
	result, err := RunCold(context.Background(), ColdConfig{
		RepoRoot:         repo,
		SourceRoot:       snapshotPath,
		OutDir:           outPath,
		JobName:          *job,
		Entry:            *entry,
		Name:             *name,
		CompressionLevel: compression,
	})
	if err != nil {
		return err
	}
	fmt.Printf("pages=%d converged=%t pdf=%s\n", result.Pages, result.Convergence.Converged, result.PDFPath)
	return nil
}

func absoluteFrom(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: go run ./tools/answerbuild <build|cold|direct-pdf|draft-first|skeleton|parallel|include|validate|report> [options]")
}

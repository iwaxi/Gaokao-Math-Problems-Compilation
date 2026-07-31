package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestColdCommandsUseTwoXeLaTeXPassesAndOneConversion(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "cold")
	cfg := ColdConfig{
		RepoRoot: repo,
		OutDir:   out,
		JobName:  "answer-cold",
		Entry:    "Compilation-answer.tex",
	}
	commands, err := ColdCommands(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"xelatex", "-synctex=1", `-cnf-line=main_memory=8000000`, `-cnf-line=extra_mem_top=10000000`, "-no-pdf", "-interaction=batchmode", "-halt-on-error", "-jobname=answer-cold", "-output-directory=" + out, "Compilation-answer.tex"},
		{"xelatex", "-synctex=1", `-cnf-line=main_memory=8000000`, `-cnf-line=extra_mem_top=10000000`, "-no-pdf", "-interaction=batchmode", "-halt-on-error", "-jobname=answer-cold", "-output-directory=" + out, "Compilation-answer.tex"},
		{filepath.Join(repo, "tools", "answerbuild", "atomic-xdvipdfmx"), "-E", filepath.Join(out, "answer-cold.xdv"), filepath.Join(out, "answer-cold.pdf")},
	}
	if !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands = %#v, want %#v", commands, want)
	}
}

func TestDirectPDFCommandsConvertOnBothXeLaTeXPasses(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "direct-pdf")
	commands, err := ColdCommands(ColdConfig{
		RepoRoot:  repo,
		OutDir:    out,
		JobName:   "answer-direct",
		Entry:     "Compilation-answer.tex",
		DirectPDF: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 {
		t.Fatalf("command count = %d, want 2", len(commands))
	}
	for _, command := range commands {
		for _, argument := range command {
			if argument == "-no-pdf" {
				t.Fatalf("direct PDF command contains -no-pdf: %v", command)
			}
		}
	}
}

func TestColdCommandsEnableSyncTeXOnBothXeLaTeXPasses(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "synctex")
	commands, err := ColdCommands(ColdConfig{
		RepoRoot: repo,
		OutDir:   out,
		JobName:  "answer-synctex",
		Entry:    "Compilation-answer.tex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) < 2 {
		t.Fatalf("command count = %d, want at least two XeLaTeX passes", len(commands))
	}
	for pass, command := range commands[:2] {
		found := false
		for _, argument := range command {
			if argument == "-synctex=1" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("XeLaTeX pass %d omitted -synctex=1: %v", pass+1, command)
		}
	}
}

func TestColdCommandsSupportDraftGraphicsOnlyOnFirstPass(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "draft-first")
	firstEntry := `\PassOptionsToPackage{draft}{graphicx}\input{Compilation-answer.tex}`
	commands, err := ColdCommands(ColdConfig{
		RepoRoot:       repo,
		OutDir:         out,
		JobName:        "answer-draft-first",
		Entry:          "Compilation-answer.tex",
		FirstPassEntry: firstEntry,
	})
	if err != nil {
		t.Fatal(err)
	}
	if commands[0][len(commands[0])-1] != firstEntry {
		t.Fatalf("first pass entry = %q", commands[0][len(commands[0])-1])
	}
	if commands[1][len(commands[1])-1] != "Compilation-answer.tex" {
		t.Fatalf("second pass entry = %q", commands[1][len(commands[1])-1])
	}
}

func TestColdCommandsAllowNonstopInteraction(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "direct-nonstop")
	commands, err := ColdCommands(ColdConfig{
		RepoRoot:    repo,
		OutDir:      out,
		JobName:     "answer-nonstop",
		Entry:       "Compilation-answer.tex",
		Interaction: "nonstopmode",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, argument := range commands[0] {
		if argument == "-interaction=batchmode" {
			t.Fatalf("command retained batchmode: %v", commands[0])
		}
	}
	found := false
	for _, argument := range commands[0] {
		found = found || argument == "-interaction=nonstopmode"
	}
	if !found {
		t.Fatalf("command omitted nonstopmode: %v", commands[0])
	}
}

func TestColdCommandsSetFinalPDFCompressionLevel(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "compression-z3")
	level := 3
	commands, err := ColdCommands(ColdConfig{
		RepoRoot:         repo,
		OutDir:           out,
		JobName:          "answer-z3",
		Entry:            "Compilation-answer.tex",
		CompressionLevel: &level,
	})
	if err != nil {
		t.Fatal(err)
	}
	conversion := commands[len(commands)-1]
	wantPair := false
	for index := 0; index+1 < len(conversion); index++ {
		wantPair = wantPair || conversion[index] == "-z" && conversion[index+1] == "3"
	}
	if !wantPair {
		t.Fatalf("conversion command omitted -z 3: %v", conversion)
	}
}

func TestColdCommandsRejectCompilationAnswerJobName(t *testing.T) {
	repo := t.TempDir()
	_, err := ColdCommands(ColdConfig{
		RepoRoot: repo,
		OutDir:   filepath.Join(repo, "tmp", "answerbuild", "cold"),
		JobName:  "Compilation-answer",
		Entry:    "Compilation-answer.tex",
	})
	if err == nil {
		t.Fatal("ColdCommands returned nil error for root artifact job name")
	}
}

func TestPrepareOutputDirRejectsPathOutsideAnswerbuild(t *testing.T) {
	repo := t.TempDir()
	err := PrepareOutputDir(repo, filepath.Join(repo, "tmp", "not-answerbuild"))
	if err == nil {
		t.Fatal("PrepareOutputDir returned nil error for unsafe path")
	}
}

func TestPrepareOutputDirRemovesPreviousExperiment(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "cold")
	if err := PrepareOutputDir(repo, out); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(out, "old.log")
	if err := os.WriteFile(marker, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := PrepareOutputDir(repo, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("old marker still exists: %v", err)
	}
}

func TestSetInputFingerprintUpdatesEqualityBeforeValidation(t *testing.T) {
	result := ExperimentResult{InputFingerprintBefore: "same"}
	SetInputFingerprint(&result, "same")
	if result.InputFingerprintAfter != "same" || !result.SourceStateEqual {
		t.Fatalf("same source state not recorded: %+v", result)
	}
	SetInputFingerprint(&result, "changed")
	if result.SourceStateEqual {
		t.Fatalf("changed source state marked equal: %+v", result)
	}
}

func TestPrepareColdOutputWritesGeneratedTOC(t *testing.T) {
	repo := t.TempDir()
	out := filepath.Join(repo, "tmp", "answerbuild", "skeleton")
	cfg := ColdConfig{
		RepoRoot:   repo,
		OutDir:     out,
		JobName:    "answer-skeleton",
		InitialTOC: []byte("generated toc\n"),
	}
	if err := PrepareColdOutput(cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "answer-skeleton.toc"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "generated toc\n" {
		t.Fatalf("initial toc = %q", data)
	}
}

func TestEnsureConvergedRejectsReferenceProblems(t *testing.T) {
	if err := EnsureConverged(ExperimentResult{Convergence: ConvergenceResult{Converged: false}}); err == nil {
		t.Fatal("EnsureConverged accepted non-converged artifacts")
	}
	if err := EnsureConverged(ExperimentResult{Convergence: ConvergenceResult{Converged: true}, Warnings: []string{"Label(s) may have changed"}}); err == nil {
		t.Fatal("EnsureConverged accepted reference warnings")
	}
	if err := EnsureConverged(ExperimentResult{Convergence: ConvergenceResult{Converged: true}}); err != nil {
		t.Fatalf("EnsureConverged rejected valid result: %v", err)
	}
}

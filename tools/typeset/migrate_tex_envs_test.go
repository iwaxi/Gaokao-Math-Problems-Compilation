package main

import (
	"strings"
	"testing"
)

func TestMigrateAnswerSolutionCommands(t *testing.T) {
	input := "\\answer{B}\n\\solution{因为 \\(A=\\{1,2\\}\\)，故选 B.}\n"
	got, changes := migrateAnswerSolutionCommands("sample.tex", input)
	want := "\\begin{answer}\nB\n\\end{answer}\n\\begin{solution}\n因为 \\(A=\\{1,2\\}\\)，故选 B.\n\\end{solution}\n"
	if got != want {
		t.Fatalf("unexpected migration:\n%s", got)
	}
	if len(changes) != 2 {
		t.Fatalf("changes=%d, want 2", len(changes))
	}
}

func TestMigrateProblemCommandWrapsUntilAnswer(t *testing.T) {
	input := "\\chapter{测试卷}\n\n\\problem 已知集合 \\(A\\)，求元素个数.\n\n\\choices\n    {1}\n    {2}\n    {3}\n    {4}\n\n\\begin{answer}\nB\n\\end{answer}\n"
	got, _ := migrateProblemCommands("sample.tex", input)
	wantContains := "\\begin{problem}\n已知集合 \\(A\\)，求元素个数."
	if !strings.Contains(got, wantContains) {
		t.Fatalf("missing converted problem body:\n%s", got)
	}
	if !strings.Contains(got, "\\choices\n    {1}") {
		t.Fatalf("choices were lost:\n%s", got)
	}
	if !strings.Contains(got, "\\end{problem}\n\n\\begin{answer}") {
		t.Fatalf("problem did not close before answer:\n%s", got)
	}
}

func TestMigrateProblemCommandClosesBeforeNextProblemAndEOF(t *testing.T) {
	input := "\\problem\n第一题\n\n\\problem\n第二题\n"
	got, _ := migrateProblemCommands("sample.tex", input)
	if strings.Count(got, "\\begin{problem}") != 2 {
		t.Fatalf("begin problem count mismatch:\n%s", got)
	}
	if strings.Count(got, "\\end{problem}") != 2 {
		t.Fatalf("end problem count mismatch:\n%s", got)
	}
	if !strings.Contains(got, "第一题") || !strings.Contains(got, "\\end{problem}\n\n\\begin{problem}") {
		t.Fatalf("missing close before next problem:\n%s", got)
	}
}

func TestMigrateEnvFileIsMostlyIdempotent(t *testing.T) {
	input := "\\begin{problem}\n题干\n\\end{problem}\n\n\\begin{answer}\nA\n\\end{answer}\n"
	got, changes := migrateEnvFile("sample.tex", input)
	if got != input {
		t.Fatalf("existing environments changed:\n%s", got)
	}
	if len(changes) != 0 {
		t.Fatalf("changes=%d, want 0", len(changes))
	}
}

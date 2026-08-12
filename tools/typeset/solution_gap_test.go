package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScanSolutionGapFileCountsOnlyProblemsWithoutAnswerOrSolution(t *testing.T) {
	data := []byte(`
\begin{problem}
第一题.
\end{problem}
\begin{answer}
A
\end{answer}

\begin{problem}
第二题.
\end{problem}
\begin{solution}
完整解析.
\end{solution}

\begin{problem}
第三题.
\end{problem}
`)

	got := scanSolutionGapFile("content/1977/a.tex", data)
	if got.GapCount != 1 {
		t.Fatalf("GapCount=%d, want 1", got.GapCount)
	}
	if !reflect.DeepEqual(got.GapOrdinals, []int{3}) {
		t.Fatalf("GapOrdinals=%v, want [3]", got.GapOrdinals)
	}
}

func TestScanSolutionGapFileIgnoresCommentedMarkersAndPreservesEscapedPercent(t *testing.T) {
	data := []byte(`
\begin{problem}
注释中的答案不算.
% \begin{answer}
\end{problem}

\begin{problem}
命中率为 \(50\%\). \answer{B} % 后续注释
\end{problem}
`)

	got := scanSolutionGapFile("content/1977/a.tex", data)
	if got.GapCount != 1 {
		t.Fatalf("GapCount=%d, want 1", got.GapCount)
	}
	if !reflect.DeepEqual(got.GapOrdinals, []int{1}) {
		t.Fatalf("GapOrdinals=%v, want [1]", got.GapOrdinals)
	}
}

func TestBuildSolutionGapWorklistPreservesPrecisionOrderAndFormatsTSV(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	for _, year := range []string{"1977", "1978"} {
		if err := os.MkdirAll(filepath.Join(contentDir, year), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldPath := filepath.Join(contentDir, "1977", "old.tex")
	newPath := filepath.Join(contentDir, "1978", "new.tex")
	body := []byte("\\begin{problem}\n缺答案.\n\\end{problem}\n")
	for _, path := range []string{oldPath, newPath} {
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	worklistPath := filepath.Join(root, "precision.tsv")
	worklist := "year\tcontent_path\tsource_pdf\ttitle\n" +
		"1977\tcontent/1977/old.tex\tsource/1977/old.pdf\t旧卷\n" +
		"1978\tcontent/1978/new.tex\tsource/1978/new.pdf\t新卷\n"
	if err := os.WriteFile(worklistPath, []byte(worklist), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := buildSolutionGapWorklist(contentDir, worklistPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("papers=%d, want 2", len(got))
	}
	if got[0].ContentPath != "content/1977/old.tex" || got[1].ContentPath != "content/1978/new.tex" {
		t.Fatalf("order=%q, %q, want old then new", got[0].ContentPath, got[1].ContentPath)
	}

	want := "content_path\tsource_pdf\tgap_count\tprovenance_path\n" +
		"content/1977/old.tex\tsource/1977/old.pdf\t1\tprovenance/solutions/1977/old.md\n" +
		"content/1978/new.tex\tsource/1978/new.pdf\t1\tprovenance/solutions/1978/new.md\n"
	if formatted := formatSolutionGapTSV(got); formatted != want {
		t.Fatalf("TSV=\n%s\nwant=\n%s", formatted, want)
	}
}

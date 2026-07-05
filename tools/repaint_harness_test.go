package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSolidRejectsTwoDimensionalProjection(t *testing.T) {
	src := `size(5cm);
// 直三棱柱的二维投影，按原页定点。
pair A=(0,0), B=(1,0), C=(1,1);
draw(A--B--C);
`

	hits := scanRepaintSource("img_repaint/2026/sample/q1_fig1.asy", src, repaintKindSolid)
	got := hitCategories(hits)
	want := []string{
		"forbidden_visual_language",
		"solid_missing_three_import",
		"solid_missing_triple_coordinates",
		"solid_uses_pair_coordinates",
		"solid_missing_projection",
	}
	assertCategories(t, got, want)
}

func TestSolidAcceptsThreeDimensionalAsymptote(t *testing.T) {
	src := `import three;

// Source: problem statement and solution coordinates.
currentprojection = perspective(4,3,2);
triple A=(0,0,0), B=(1,0,0), C=(0,1,0), P=(0,0,2);
draw(A--B--C--cycle);
draw(P--A);
`

	hits := scanRepaintSource("img_repaint/2026/sample/q2_fig1.asy", src, repaintKindSolid)
	if len(hits) != 0 {
		t.Fatalf("hits = %#v, want none", hits)
	}
}

func TestPgfplotsRejectsPixelTracedScatter(t *testing.T) {
	src := `\begin{tikzpicture}
% 点位按原始 PDF 像素中心描摹。
\foreach \x/\y in {20/100,40/80}{\fill (\x,\y) circle (1pt);}
\end{tikzpicture}
`

	hits := scanRepaintSource("img_repaint/2026/sample/q3_fig1.tex", src, repaintKindPGFPlots)
	got := hitCategories(hits)
	want := []string{
		"forbidden_visual_language",
		"pgfplots_missing_axis",
	}
	assertCategories(t, got, want)
}

func TestRejectsStandaloneIncludegraphicsWrapper(t *testing.T) {
	src := `\documentclass{standalone}
\usepackage{graphicx}
\begin{document}
\includegraphics{img_repaint_pdf/2026/sample/q1_fig1.pdf}
\end{document}
`

	hits := scanRepaintSource("img_repaint/2026/sample/q1_fig1.tex", src, repaintKindAuto)
	got := hitCategories(hits)
	want := []string{
		"forbidden_includegraphics",
		"source_wrapper_document",
	}
	assertCategories(t, got, want)
}

func TestParseManifestLine(t *testing.T) {
	entry, ok, err := parseManifestLine("img_repaint/2026/beijing/q14_fig1.asy\tsolid")
	if err != nil {
		t.Fatalf("parseManifestLine returned error: %v", err)
	}
	if !ok {
		t.Fatalf("parseManifestLine returned ok=false")
	}
	if entry.Path != "img_repaint/2026/beijing/q14_fig1.asy" || entry.Kind != repaintKindSolid {
		t.Fatalf("entry = %#v", entry)
	}
}

func TestHarnessRejectsMissingMirroredOutputs(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "tmp/manifest.tsv", "img_repaint/2026/sample/q1_fig1.tex\tplane\n")

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"})
	if err == nil {
		t.Fatalf("runRepaintHarness returned nil, want missing output error")
	}
}

func TestHarnessAcceptsFreshMirroredOutputs(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "img_repaint_pdf/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "img_comparison/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "tmp/manifest.tsv", "img_repaint/2026/sample/q1_fig1.tex\tplane\n")

	if err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"}); err != nil {
		t.Fatalf("runRepaintHarness returned error: %v", err)
	}
}

func TestHarnessRejectsUnexpectedManifestCount(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "img_repaint_pdf/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "img_comparison/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "tmp/manifest.tsv", "img_repaint/2026/sample/q1_fig1.tex\tplane\n")

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv", "-expect-count", "2"})
	if err == nil {
		t.Fatalf("runRepaintHarness returned nil, want manifest count mismatch")
	}
}

func TestHarnessRejectsDuplicateManifestEntries(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "tmp/manifest.tsv", strings.Join([]string{
		"img_repaint/2026/sample/q1_fig1.tex\tplane",
		"img_repaint/2026/sample/q1_fig1.tex\tplane",
		"",
	}, "\n"))

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"})
	if err == nil || !strings.Contains(err.Error(), "duplicate manifest path") {
		t.Fatalf("runRepaintHarness error = %v, want duplicate manifest path", err)
	}
}

func TestHarnessRejectsManifestPathOutsideRepaintTree(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "tmp/not_repaint.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "tmp/manifest.tsv", "tmp/not_repaint.tex\tplane\n")

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"})
	if err == nil {
		t.Fatalf("runRepaintHarness returned nil, want source path boundary error")
	}
}

func TestHarnessRejectsBuildArtifactsInOutputDirs(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "img_repaint_pdf/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "img_repaint_pdf/2026/sample/q1_fig1.aux", "\\relax\n")
	writeTestFile(t, "img_comparison/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "tmp/manifest.tsv", "img_repaint/2026/sample/q1_fig1.tex\tplane\n")

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"})
	if err == nil {
		t.Fatalf("runRepaintHarness returned nil, want build artifact error")
	}
}

func TestHarnessRejectsStaleMirroredOutputs(t *testing.T) {
	withTempCWD(t)
	writeTestFile(t, "img_repaint/2026/sample/q1_fig1.tex", `\begin{tikzpicture}
\draw (0,0)--(1,0);
\end{tikzpicture}
`)
	writeTestFile(t, "img_repaint_pdf/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	writeTestFile(t, "img_comparison/2026/sample/q1_fig1.pdf", "%PDF-1.7\n")
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes("img_repaint_pdf/2026/sample/q1_fig1.pdf", old, old); err != nil {
		t.Fatalf("Chtimes pdf: %v", err)
	}
	if err := os.Chtimes("img_comparison/2026/sample/q1_fig1.pdf", old, old); err != nil {
		t.Fatalf("Chtimes comparison: %v", err)
	}
	writeTestFile(t, "tmp/manifest.tsv", "img_repaint/2026/sample/q1_fig1.tex\tplane\n")

	err := runRepaintHarness([]string{"-manifest", "tmp/manifest.tsv"})
	if err == nil {
		t.Fatalf("runRepaintHarness returned nil, want stale output error")
	}
}

func hitCategories(hits []repaintHit) []string {
	categories := make([]string, 0, len(hits))
	for _, hit := range hits {
		categories = append(categories, hit.Category)
	}
	return categories
}

func assertCategories(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("categories = %#v, want %#v", got, want)
	}
}

func withTempCWD(t *testing.T) string {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir temp: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	})
	return dir
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

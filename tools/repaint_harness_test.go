package main

import (
	"strings"
	"testing"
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

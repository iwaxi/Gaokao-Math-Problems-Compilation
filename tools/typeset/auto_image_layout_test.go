package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPDFBuildRefreshesStaleImageLayoutBeforeCompiling(t *testing.T) {
	repoRoot := findRepoRootForTest(t)
	tmp := t.TempDir()

	makefile, err := os.ReadFile(filepath.Join(repoRoot, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(tmp, "Makefile"), makefile, 0o644)
	writeTestFile(t, filepath.Join(tmp, "content/2018/jiangsu.tex"), []byte("figure reference\n"), 0o644)
	writeTestFile(t, filepath.Join(tmp, "img/2018/jiangsu/q17_fig2.png"), []byte("new image\n"), 0o644)
	writeTestFile(t, filepath.Join(tmp, "styles.tex"), []byte("styles\n"), 0o644)
	writeTestFile(t, filepath.Join(tmp, "tools/typeset/auto_image_layout.go"), []byte("tool\n"), 0o644)
	writeTestFile(t, filepath.Join(tmp, "tools/typeset/image_label_detector.py"), []byte("detector\n"), 0o644)
	writeTestFile(t, filepath.Join(tmp, "tools/typeset/image_label_calibration.tex"), []byte("calibration\n"), 0o644)
	layoutPath := filepath.Join(tmp, "tools/typeset/generated_image_layout.tex")
	writeTestFile(t, layoutPath, []byte("stale layout\n"), 0o644)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(layoutPath, old, old); err != nil {
		t.Fatal(err)
	}

	writeTestFile(t, filepath.Join(tmp, "fake-auto"), []byte("#!/bin/sh\nprintf 'layout\\n' >> build.log\ntouch tools/typeset/generated_image_layout.tex\n"), 0o755)
	writeTestFile(t, filepath.Join(tmp, "fake-latexmk"), []byte("#!/bin/sh\nprintf 'latex %s\\n' \"$*\" >> build.log\n"), 0o755)

	cmd := exec.Command(
		"make", "--no-print-directory", "pdf",
		"AUTO_IMAGE_LAYOUT=./fake-auto",
		"LATEXMK=./fake-latexmk",
	)
	cmd.Dir = tmp
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make pdf failed: %v\n%s", err, output)
	}
	logBytes, err := os.ReadFile(filepath.Join(tmp, "build.log"))
	if err != nil {
		t.Fatalf("read build log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	if len(lines) != 3 || lines[0] != "layout" {
		t.Fatalf("build order = %q, want image layout before both PDF compilations", logBytes)
	}
	layoutCount, latexCount := 0, 0
	for _, line := range lines {
		if line == "layout" {
			layoutCount++
		}
		if strings.HasPrefix(line, "latex ") {
			latexCount++
		}
	}
	if layoutCount != 1 {
		count := layoutCount
		t.Fatalf("layout generation count = %d, want 1\n%s", count, logBytes)
	}
	if latexCount != 2 {
		count := latexCount
		t.Fatalf("PDF compilation count = %d, want 2\n%s", count, logBytes)
	}
}

func findRepoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "Makefile")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "tools/typeset/auto_image_layout.go")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("repository root not found from %s", dir)
		}
		dir = parent
	}
}

func writeTestFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func TestPythonDetectorArgsPreserveTheExistingCLI(t *testing.T) {
	got := pythonDetectorArgs("/repo", []string{"-root", ".", "-padding", "10"})
	want := []string{
		"/repo/tools/typeset/image_label_detector.py",
		"-root", ".", "-padding", "10",
	}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("detector args = %#v, want %#v", got, want)
	}
}

func TestDetectContentBoundsPadsAndIgnoresSinglePixelNoise(t *testing.T) {
	img := whiteRGBA(120, 90)
	fillRectForTest(img, image.Rect(20, 15, 81, 51), color.Black)
	img.Set(2, 2, color.Black)

	got, ok := detectContentBounds(img, 10)
	if !ok {
		t.Fatal("detectContentBounds reported no content")
	}
	want := image.Rect(10, 5, 91, 61)
	if got != want {
		t.Fatalf("content bounds = %v, want %v", got, want)
	}
}

func TestAnalyzeRasterAcceptsElectronicLineArtAndEstimatesLabelHeight(t *testing.T) {
	img := whiteRGBA(240, 160)
	drawHollowRectForTest(img, image.Rect(30, 100, 211, 103), 1)
	for i := 0; i < 5; i++ {
		x := 25 + i*38
		drawHollowRectForTest(img, image.Rect(x, 20, x+13, 41), 2)
	}

	got := analyzeRaster(img, 10)
	if !got.Electronic {
		t.Fatalf("electronic line art rejected: %s", got.SkipReason)
	}
	if got.LabelHeightPx != 21 {
		t.Fatalf("label height = %d, want 21", got.LabelHeightPx)
	}
	if got.LabelClusterCount < 5 {
		t.Fatalf("label cluster count = %d, want at least 5", got.LabelClusterCount)
	}
}

func TestLabelHeightPrefersMainTextOverNumerousSmallDashFragments(t *testing.T) {
	components := make([]pixelComponent, 0, 18)
	for i := 0; i < 13; i++ {
		components = append(components, pixelComponent{
			Rect: image.Rect(i*12, 80, i*12+16, 90),
			Area: 48,
		})
	}
	for i := 0; i < 5; i++ {
		components = append(components, pixelComponent{
			Rect: image.Rect(i*32, 15, i*32+25, 43),
			Area: 220,
		})
	}

	height, candidates, cluster, ok := estimateLabelHeight(
		components,
		image.Rect(0, 0, 220, 140),
	)
	if !ok {
		t.Fatal("main text cluster should be accepted")
	}
	if height != 28 {
		t.Fatalf("label height = %d, want main-text height 28", height)
	}
	if candidates != 18 || cluster != 5 {
		t.Fatalf("candidates/cluster = %d/%d, want 18/5", candidates, cluster)
	}
}

func TestAnalyzeRasterRejectsPhotographicOrScannedBackground(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 160; x++ {
			v := uint8(205 + (x*17+y*29)%46)
			img.SetRGBA(x, y, color.RGBA{R: v, G: uint8(190 + (x*11)%60), B: uint8(175 + (y*13)%70), A: 255})
		}
	}

	got := analyzeRaster(img, 10)
	if got.Electronic {
		t.Fatalf("textured scan/photo background accepted: %+v", got)
	}
	if got.SkipReason == "" {
		t.Fatal("missing scan/photo rejection reason")
	}
}

func TestRecommendedWidthCMUsesContentWidthAndLabelHeight(t *testing.T) {
	got := recommendedWidthCM(650, 31, 10.5)
	if got != 7.7 {
		t.Fatalf("recommended width = %.1f cm, want 7.7 cm", got)
	}
}

func TestAutomaticWidthMustFitTheTextBlock(t *testing.T) {
	if !automaticWidthFits(15.9) {
		t.Fatal("15.9 cm should fit the automatic-width range")
	}
	if automaticWidthFits(16.1) {
		t.Fatal("16.1 cm should be reported instead of silently capped")
	}
}

func TestChoiceLikeImagesAreExcludedFromAutomaticFigureSizing(t *testing.T) {
	for _, path := range []string{
		"img/2013/sample/q7_choice_a.png",
		"img/2013/sample/q7_optB.png",
		"img/2013/sample/q7_options.png",
	} {
		if !isChoiceLikePath(path) {
			t.Fatalf("%q should be choice-like", path)
		}
	}
	if isChoiceLikePath("img/2013/tianjin_liberal/q13_fig1.png") {
		t.Fatal("ordinary figure should not be choice-like")
	}
}

func TestExtractRasterReferencesFindsMacrosAndMarksManualCrop(t *testing.T) {
	source := strings.Join([]string{
		`\bitmapfigure[max width=0.42\linewidth]{img/2013/sample/q1_fig1.png}`,
		`\bitmapinclude[trim=1cm 0 0 0,clip,max width=5cm]{img/2013/sample/q2_fig1.png}`,
		`\choicebitmap[width=0.15\paperwidth]{img/2013/sample/q3_choice_a.png}`,
		`\bitmapfigure[page=1]{source/sample.pdf}`,
	}, "\n")

	got := extractRasterReferences(source)
	if len(got) != 2 {
		t.Fatalf("references = %#v, want two bitmap macro images", got)
	}
	if got[0].Path != "img/2013/sample/q1_fig1.png" || got[0].ManualCrop {
		t.Fatalf("first reference = %#v", got[0])
	}
	if got[1].Path != "img/2013/sample/q2_fig1.png" || !got[1].ManualCrop {
		t.Fatalf("second reference = %#v", got[1])
	}
}

func TestTrimSpecConvertsPixelMarginsToGraphicxBP(t *testing.T) {
	got := trimSpec(image.Rect(30, 5, 631, 484), 650, 500, 72, 72)
	want := "30bp 16bp 19bp 5bp"
	if got != want {
		t.Fatalf("trim spec = %q, want %q", got, want)
	}
}

func TestFormatLayoutDeclarationUsesCalculatedWidthAndTrim(t *testing.T) {
	analysis := rasterAnalysis{
		ContentBounds: image.Rect(30, 5, 631, 484),
		Electronic:    true,
		LabelHeightPx: 31,
	}
	got := formatLayoutDeclaration(
		"img/2013/tianjin_liberal/q13_fig1.png",
		650,
		500,
		72,
		72,
		analysis,
		10.5,
	)
	want := `\FigureLayoutDeclare{img/2013/tianjin_liberal/q13_fig1.png}{7.2cm}{30bp 16bp 19bp 5bp}`
	if got != want {
		t.Fatalf("declaration = %q, want %q", got, want)
	}
}

func TestParsePNGDensityReadsPhysicalPixelSize(t *testing.T) {
	var data bytes.Buffer
	data.Write([]byte{137, 80, 78, 71, 13, 10, 26, 10})
	if err := binary.Write(&data, binary.BigEndian, uint32(9)); err != nil {
		t.Fatal(err)
	}
	data.WriteString("pHYs")
	if err := binary.Write(&data, binary.BigEndian, uint32(11811)); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(&data, binary.BigEndian, uint32(11811)); err != nil {
		t.Fatal(err)
	}
	data.WriteByte(1)
	data.Write([]byte{0, 0, 0, 0})

	x, y, ok := parsePNGDensity(bytes.NewReader(data.Bytes()))
	if !ok {
		t.Fatal("pHYs density not detected")
	}
	if math.Abs(x-299.9994) > 0.01 || math.Abs(y-299.9994) > 0.01 {
		t.Fatalf("density = %.4f,%.4f dpi, want about 300 dpi", x, y)
	}
}

func whiteRGBA(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fillRectForTest(img, img.Bounds(), color.White)
	return img
}

func fillRectForTest(img *image.RGBA, rect image.Rectangle, c color.Color) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			img.Set(x, y, c)
		}
	}
}

func drawHollowRectForTest(img *image.RGBA, rect image.Rectangle, thickness int) {
	fillRectForTest(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+thickness), color.Black)
	fillRectForTest(img, image.Rect(rect.Min.X, rect.Max.Y-thickness, rect.Max.X, rect.Max.Y), color.Black)
	fillRectForTest(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+thickness, rect.Max.Y), color.Black)
	fillRectForTest(img, image.Rect(rect.Max.X-thickness, rect.Min.Y, rect.Max.X, rect.Max.Y), color.Black)
}

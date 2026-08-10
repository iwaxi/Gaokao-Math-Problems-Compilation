package main

import (
	"context"
	"encoding/csv"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogFiltersLowConfidenceByYearAndReason(t *testing.T) {
	root := t.TempDir()
	paths := []string{
		"img/2024/paper_a/q1.png",
		"img/2024/paper_a/q2.png",
		"img/2024/paper_b/q3.png",
		"img/2023/paper_c/q4.png",
	}
	for _, path := range paths {
		writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(path)), 20, 12)
	}
	report := filepath.Join(root, "report.tsv")
	writeCatalogTestReport(t, report, [][]string{
		{paths[0], "mapped", "", "20", "12", "medium", "5.4", "0bp 0bp 0bp 0bp"},
		{paths[1], "skipped", "low_detector_confidence", "20", "12", "low", "0", ""},
		{paths[2], "trim-only", "ocr_unavailable", "20", "12", "", "0", "1bp 2bp 3bp 4bp"},
		{paths[3], "skipped", "choice_size_rule", "20", "12", "", "0", ""},
	})

	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.LoadReport(report); err != nil {
		t.Fatal(err)
	}

	page := catalog.Query(CatalogFilter{LowConfidence: true, Year: "2024", Page: 1, PageSize: 20})
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("low-confidence 2024 total=%d items=%d want=1", page.Total, len(page.Items))
	}
	if page.Items[0].Path != paths[1] {
		t.Fatalf("path=%s want=%s", page.Items[0].Path, paths[1])
	}

	cropReviewPage := catalog.Query(CatalogFilter{LowConfidence: true, ConfidenceKind: "crop-review", Year: "2024", Page: 1, PageSize: 20})
	if cropReviewPage.Total != 1 || cropReviewPage.Items[0].Path != paths[1] {
		t.Fatalf("crop review filter=%+v", cropReviewPage)
	}

	trimOnlyPage := catalog.Query(CatalogFilter{LowConfidence: true, ConfidenceKind: "trim-only", Year: "2024", Page: 1, PageSize: 20})
	if trimOnlyPage.Total != 1 || trimOnlyPage.Items[0].Path != paths[2] {
		t.Fatalf("trim-only filter=%+v", trimOnlyPage)
	}

	reasonPage := catalog.Query(CatalogFilter{Reason: "choice_size_rule", Page: 1, PageSize: 20})
	if reasonPage.Total != 1 || reasonPage.Items[0].Path != paths[3] {
		t.Fatalf("reason filter=%+v", reasonPage)
	}
}

func TestCatalogRejectsSymlinkEscapeAndNonImagePaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.png")
	writeCatalogTestPNG(t, outside, 10, 10)
	insideDir := filepath.Join(root, "img", "2024", "paper")
	if err := os.MkdirAll(insideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	escapedPath := filepath.Join(insideDir, "escape.png")
	if err := os.Symlink(outside, escapedPath); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "report.tsv")
	writeCatalogTestReport(t, report, [][]string{
		{"img/2024/paper/escape.png", "skipped", "low_detector_confidence", "10", "10", "low", "0", ""},
		{"content/2024/paper.tex", "skipped", "decode_error", "0", "0", "", "0", ""},
	})

	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.LoadReport(report); err != nil {
		t.Fatal(err)
	}
	if page := catalog.Query(CatalogFilter{Page: 1, PageSize: 20}); page.Total != 0 {
		t.Fatalf("unsafe records cataloged: %+v", page.Items)
	}
	if _, ok := catalog.Resolve(stableImageID("img/2024/paper/escape.png")); ok {
		t.Fatal("symlink escape resolved")
	}
}

func TestCatalogRefreshPublishesOnlySuccessfulReport(t *testing.T) {
	root := t.TempDir()
	imagePath := "img/2025/paper/q1.png"
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(imagePath)), 16, 9)
	runner := detectorRunnerFunc(func(_ context.Context, _, _, report string) error {
		writeCatalogTestReport(t, report, [][]string{
			{imagePath, "skipped", "low_detector_confidence", "16", "9", "low", "0", ""},
		})
		return nil
	})
	catalog, err := NewCatalog(root, runner)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	page := catalog.Query(CatalogFilter{LowConfidence: true, Page: 1, PageSize: 20})
	if page.Total != 1 || page.Items[0].Width != 16 || page.Items[0].Height != 9 {
		t.Fatalf("refresh page=%+v", page)
	}
}

func TestCatalogLoadInitialPublishesReferencesBeforeDetectorFinishes(t *testing.T) {
	root := t.TempDir()
	first := "img/2024/paper/q1.png"
	second := "img/2024/paper/q2.png"
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(first)), 20, 12)
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(second)), 18, 10)
	contentDir := filepath.Join(root, "content", "2024")
	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "\\bitmapfigure{img/2024/paper/q1.png}{}\n\\choicebitmap[width=4.8cm]{img/2024/paper/q2.png}\n"
	if err := os.WriteFile(filepath.Join(contentDir, "paper.tex"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	layoutDir := filepath.Join(root, "tools", "typeset")
	if err := os.MkdirAll(layoutDir, 0o755); err != nil {
		t.Fatal(err)
	}
	layout := "\\FigureLayoutDeclare{img/2024/paper/q1.png}{5.6cm}{0bp 0bp 0bp 0bp}\n"
	if err := os.WriteFile(filepath.Join(layoutDir, "generated_image_layout.tex"), []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}

	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.LoadInitial(); err != nil {
		t.Fatal(err)
	}
	page := catalog.Query(CatalogFilter{Page: 1, PageSize: 20})
	if page.Total != 2 {
		t.Fatalf("initial total=%d want=2", page.Total)
	}
	byPath := map[string]ImageRecord{}
	for _, record := range page.Items {
		byPath[record.Path] = record
	}
	if byPath[first].Status != "mapped" || byPath[first].WidthCM != 5.6 {
		t.Fatalf("cached mapped record=%+v", byPath[first])
	}
	if byPath[second].Status != "pending" || byPath[second].ExplicitWidthCM != 4.8 {
		t.Fatalf("pending record=%+v", byPath[second])
	}
}

func TestCatalogLoadInitialUsesCachedReportBeforeDetectorFinishes(t *testing.T) {
	root := t.TempDir()
	imagePath := "img/2024/paper/q1.png"
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(imagePath)), 20, 12)
	contentDir := filepath.Join(root, "content", "2024")
	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contentDir, "paper.tex"), []byte("\\bitmapfigure{"+imagePath+"}{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "tmp", "manual_crop", "report.tsv")
	writeCatalogTestReport(t, report, [][]string{
		{imagePath, "skipped", "low_detector_confidence", "20", "12", "low", "0", ""},
	})

	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.LoadInitial(); err != nil {
		t.Fatal(err)
	}
	page := catalog.Query(CatalogFilter{LowConfidence: true, ConfidenceKind: "crop-review", Page: 1, PageSize: 20})
	if page.Total != 1 || page.Items[0].Path != imagePath {
		t.Fatalf("cached low-confidence page=%+v", page)
	}
}

func TestCatalogLoadReportPreservesReferencesOutsideDetectorScope(t *testing.T) {
	root := t.TempDir()
	first := "img/2024/paper/q1.png"
	choice := "img/2024/paper/q2.png"
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(first)), 20, 12)
	writeCatalogTestPNG(t, filepath.Join(root, filepath.FromSlash(choice)), 18, 10)
	contentDir := filepath.Join(root, "content", "2024")
	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "\\bitmapfigure{img/2024/paper/q1.png}{}\n\\choicebitmap{img/2024/paper/q2.png}\n"
	if err := os.WriteFile(filepath.Join(contentDir, "paper.tex"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := NewCatalog(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.LoadInitial(); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "report.tsv")
	writeCatalogTestReport(t, report, [][]string{
		{first, "mapped", "", "20", "12", "medium", "5.4", "0bp 0bp 0bp 0bp"},
	})
	if err := catalog.LoadReport(report); err != nil {
		t.Fatal(err)
	}
	page := catalog.Query(CatalogFilter{Page: 1, PageSize: 20})
	if page.Total != 2 {
		t.Fatalf("detector refresh dropped a referenced image: total=%d want=2", page.Total)
	}
	if _, ok := catalog.Resolve(stableImageID(choice)); !ok {
		t.Fatal("choice image missing after detector refresh")
	}
}

func writeCatalogTestPNG(t *testing.T, path string, width, height int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeCatalogTestReport(t *testing.T, path string, rows [][]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := csv.NewWriter(file)
	writer.Comma = '\t'
	header := []string{"path", "status", "reason", "width_px", "height_px", "confidence", "width_cm", "trim"}
	if err := writer.Write(header); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

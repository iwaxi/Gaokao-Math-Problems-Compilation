package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type repaintKind string

const (
	repaintKindAuto     repaintKind = "auto"
	repaintKindPlane    repaintKind = "plane"
	repaintKindPGFPlots repaintKind = "pgfplots"
	repaintKindSolid    repaintKind = "solid"
	repaintKindPie      repaintKind = "pie"
)

type repaintEntry struct {
	Path string
	Kind repaintKind
}

type repaintHit struct {
	Category string `json:"category"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
}

var forbiddenVisualPatterns = []string{
	"像素描摹",
	"像素中心",
	"手工投影",
	"二维投影",
	"按原页定点",
	"目测",
	"视觉坐标",
	"调到像",
	"大概像",
}

var outputArtifactSuffixes = []string{
	".aux",
	".log",
	".fls",
	".fdb_latexmk",
	".xdv",
	".ps",
	".synctex.gz",
}

func main() {
	if err := runRepaintHarness(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runRepaintHarness(args []string) error {
	fs := flag.NewFlagSet("repaint_harness", flag.ContinueOnError)
	root := fs.String("root", "img_repaint", "root directory to scan when -manifest is empty")
	manifest := fs.String("manifest", "", "optional TSV: path<TAB>kind")
	jsonl := fs.Bool("jsonl", false, "print JSONL hits")
	max := fs.Int("max", 200, "maximum human-readable hits")
	checkAssets := fs.Bool("check-assets", true, "require mirrored img_repaint_pdf and img_comparison outputs")
	checkClean := fs.Bool("check-clean", true, "reject LaTeX build artifacts in repaint output directories")
	expectCount := fs.Int("expect-count", 0, "expected number of repaint sources; 0 disables count check")
	if err := fs.Parse(args); err != nil {
		return err
	}

	entries, err := loadRepaintEntries(*root, *manifest)
	if err != nil {
		return err
	}

	var hits []repaintHit
	if *expectCount > 0 && len(entries) != *expectCount {
		addRepaintHit(&hits, "manifest_count_mismatch", *manifest, 0, fmt.Sprintf("got %d source(s), want %d", len(entries), *expectCount))
	}
	hits = append(hits, validateRepaintEntries(entries)...)
	for _, entry := range entries {
		data, err := os.ReadFile(entry.Path)
		if err != nil {
			hits = append(hits, repaintHit{
				Category: "source_read_error",
				Path:     entry.Path,
				Line:     0,
				Text:     err.Error(),
			})
			continue
		}
		hits = append(hits, scanRepaintSource(entry.Path, string(data), entry.Kind)...)
	}
	if *checkAssets {
		hits = append(hits, scanRepaintAssets(entries)...)
	}
	if *checkClean {
		hits = append(hits, scanRepaintOutputArtifacts(entries)...)
	}

	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Path != hits[j].Path {
			return hits[i].Path < hits[j].Path
		}
		if hits[i].Line != hits[j].Line {
			return hits[i].Line < hits[j].Line
		}
		return hits[i].Category < hits[j].Category
	})

	if *jsonl {
		for _, hit := range hits {
			line, err := json.Marshal(hit)
			if err != nil {
				return err
			}
			fmt.Println(string(line))
		}
		if len(hits) > 0 {
			return fmt.Errorf("repaint harness found %d issue(s)", len(hits))
		}
		return nil
	}

	fmt.Printf("scanned_sources=%d\n", len(entries))
	fmt.Printf("hits=%d\n", len(hits))
	if len(hits) > 0 {
		fmt.Println("verdict=FAIL")
	} else {
		fmt.Println("verdict=PASS")
	}
	for i, hit := range hits {
		if i >= *max {
			fmt.Printf("... %d more\n", len(hits)-i)
			break
		}
		if hit.Line > 0 {
			fmt.Printf("%s:%d: %s: %s\n", hit.Path, hit.Line, hit.Category, truncateRepaintText(hit.Text, 220))
		} else {
			fmt.Printf("%s: %s: %s\n", hit.Path, hit.Category, truncateRepaintText(hit.Text, 220))
		}
	}
	if len(hits) > 0 {
		return fmt.Errorf("repaint harness found %d issue(s)", len(hits))
	}
	return nil
}

func loadRepaintEntries(root, manifest string) ([]repaintEntry, error) {
	if manifest != "" {
		return loadRepaintManifest(manifest)
	}

	var entries []repaintEntry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext == ".tex" || ext == ".asy" {
			entries = append(entries, repaintEntry{Path: path, Kind: repaintKindAuto})
		}
		return nil
	})
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, err
}

func loadRepaintManifest(path string) ([]repaintEntry, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var entries []repaintEntry
	scanner := bufio.NewScanner(file)
	lineNo := 0
	seen := map[string]int{}
	for scanner.Scan() {
		lineNo++
		entry, ok, err := parseManifestLine(scanner.Text())
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		if ok {
			cleanPath := cleanRepoPath(entry.Path)
			if firstLine, exists := seen[cleanPath]; exists {
				return nil, fmt.Errorf("%s:%d: duplicate manifest path %q first seen on line %d", path, lineNo, entry.Path, firstLine)
			}
			seen[cleanPath] = lineNo
			entry.Path = cleanPath
			entries = append(entries, entry)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func parseManifestLine(line string) (repaintEntry, bool, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return repaintEntry{}, false, nil
	}
	parts := strings.Split(trimmed, "\t")
	if len(parts) != 2 {
		return repaintEntry{}, false, fmt.Errorf("manifest line must be path<TAB>kind")
	}
	kind := repaintKind(strings.TrimSpace(parts[1]))
	switch kind {
	case repaintKindAuto, repaintKindPlane, repaintKindPGFPlots, repaintKindSolid, repaintKindPie:
	default:
		return repaintEntry{}, false, fmt.Errorf("unknown repaint kind %q", kind)
	}
	return repaintEntry{Path: strings.TrimSpace(parts[0]), Kind: kind}, true, nil
}

func validateRepaintEntries(entries []repaintEntry) []repaintHit {
	var hits []repaintHit
	for _, entry := range entries {
		path := cleanRepoPath(entry.Path)
		if filepath.IsAbs(entry.Path) {
			addRepaintHit(&hits, "source_absolute_path", entry.Path, 0, "manifest paths must be repo-relative")
			continue
		}
		if !isUnderRepaintSourceRoot(path) {
			addRepaintHit(&hits, "source_outside_img_repaint", entry.Path, 0, "source path must be under img_repaint/")
			continue
		}
		ext := filepath.Ext(path)
		if ext != ".tex" && ext != ".asy" {
			addRepaintHit(&hits, "source_bad_extension", entry.Path, 0, "source path must end in .tex or .asy")
		}
	}
	return dedupeRepaintHits(hits)
}

func scanRepaintSource(path, src string, kind repaintKind) []repaintHit {
	if kind == repaintKindAuto {
		kind = inferRepaintKind(path, src)
	}

	var hits []repaintHit
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		if strings.Contains(line, `\includegraphics`) {
			addRepaintHit(&hits, "forbidden_includegraphics", path, lineNo, trimmed)
		}
		if strings.Contains(line, `\documentclass`) || strings.Contains(line, `\begin{document}`) || strings.Contains(line, `\end{document}`) {
			addRepaintHit(&hits, "source_wrapper_document", path, lineNo, trimmed)
		}
		for _, pattern := range forbiddenVisualPatterns {
			if strings.Contains(line, pattern) {
				addRepaintHit(&hits, "forbidden_visual_language", path, lineNo, trimmed)
				break
			}
		}
	}

	switch kind {
	case repaintKindSolid:
		hits = append(hits, scanSolidRepaint(path, src)...)
	case repaintKindPGFPlots:
		hits = append(hits, scanPGFPlotsRepaint(path, src)...)
	case repaintKindPie:
		hits = append(hits, scanPieRepaint(path, src)...)
	}

	return dedupeRepaintHits(hits)
}

func scanRepaintAssets(entries []repaintEntry) []repaintHit {
	var hits []repaintHit
	for _, entry := range entries {
		sourcePath := cleanRepoPath(entry.Path)
		if !isUnderRepaintSourceRoot(sourcePath) {
			continue
		}
		sourceInfo, err := os.Stat(entry.Path)
		if err != nil {
			continue
		}

		pdfPath := mirroredRepaintPath(sourcePath, "img_repaint_pdf", ".pdf")
		hits = append(hits, scanRequiredOutputFile(pdfPath, sourceInfo, "repaint_pdf_missing", "repaint_pdf_empty", "repaint_pdf_older_than_source")...)

		comparisonPaths := []string{
			mirroredRepaintPath(sourcePath, "img_comparison", ".pdf"),
			mirroredRepaintPath(sourcePath, "img_comparison", ".png"),
		}
		comparisonPath, ok := firstExistingPath(comparisonPaths)
		if !ok {
			addRepaintHit(&hits, "comparison_missing", comparisonPaths[0], 0, "missing mirrored comparison output; expected .pdf or .png with same basename")
			continue
		}
		hits = append(hits, scanRequiredOutputFile(comparisonPath, sourceInfo, "comparison_missing", "comparison_empty", "comparison_older_than_source")...)
	}
	return dedupeRepaintHits(hits)
}

func scanRequiredOutputFile(path string, sourceInfo fs.FileInfo, missingCategory, emptyCategory, staleCategory string) []repaintHit {
	var hits []repaintHit
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			addRepaintHit(&hits, missingCategory, path, 0, "missing required mirrored output")
		} else {
			addRepaintHit(&hits, missingCategory, path, 0, err.Error())
		}
		return hits
	}
	if info.Size() == 0 {
		addRepaintHit(&hits, emptyCategory, path, 0, "required mirrored output is empty")
	}
	if info.ModTime().Before(sourceInfo.ModTime()) {
		addRepaintHit(&hits, staleCategory, path, 0, "required mirrored output is older than source")
	}
	return hits
}

func scanRepaintOutputArtifacts(entries []repaintEntry) []repaintHit {
	dirs := map[string]bool{}
	for _, entry := range entries {
		sourcePath := cleanRepoPath(entry.Path)
		if !isUnderRepaintSourceRoot(sourcePath) {
			continue
		}
		dirs[filepath.Dir(mirroredRepaintPath(sourcePath, "img_repaint_pdf", ".pdf"))] = true
		dirs[filepath.Dir(mirroredRepaintPath(sourcePath, "img_comparison", ".pdf"))] = true
	}

	var hits []repaintHit
	for dir := range dirs {
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				addRepaintHit(&hits, "output_scan_error", path, 0, err.Error())
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if isOutputArtifact(path) {
				addRepaintHit(&hits, "build_artifact_in_output", path, 0, "output directories must not contain LaTeX build artifacts")
			}
			return nil
		}); err != nil && !os.IsNotExist(err) {
			addRepaintHit(&hits, "output_scan_error", dir, 0, err.Error())
		}
	}
	return dedupeRepaintHits(hits)
}

func cleanRepoPath(path string) string {
	return filepath.ToSlash(filepath.Clean(path))
}

func isUnderRepaintSourceRoot(path string) bool {
	return path == "img_repaint" || strings.HasPrefix(path, "img_repaint/")
}

func mirroredRepaintPath(sourcePath, root, ext string) string {
	rel := strings.TrimPrefix(sourcePath, "img_repaint/")
	withoutExt := strings.TrimSuffix(rel, filepath.Ext(rel))
	return filepath.ToSlash(filepath.Join(root, withoutExt+ext))
}

func firstExistingPath(paths []string) (string, bool) {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	return "", false
}

func isOutputArtifact(path string) bool {
	for _, suffix := range outputArtifactSuffixes {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func inferRepaintKind(path, src string) repaintKind {
	if filepath.Ext(path) == ".asy" {
		if strings.Contains(src, "import three") || strings.Contains(src, "triple ") || containsSolidKeyword(src) {
			return repaintKindSolid
		}
	}
	if strings.Contains(src, `\begin{asy}`) && containsSolidKeyword(src) {
		return repaintKindSolid
	}
	if strings.Contains(src, `\begin{axis}`) || strings.Contains(src, `\addplot`) {
		return repaintKindPGFPlots
	}
	if strings.Contains(src, `\pie`) || strings.Contains(src, "pgf-pie") {
		return repaintKindPie
	}
	return repaintKindPlane
}

func scanSolidRepaint(path, src string) []repaintHit {
	var hits []repaintHit
	if filepath.Ext(path) != ".asy" {
		addRepaintHit(&hits, "solid_source_not_asy", path, 0, "solid redraw source must be .asy")
	}
	if !regexp.MustCompile(`\bimport\s+three\s*;`).MatchString(src) {
		addRepaintHit(&hits, "solid_missing_three_import", path, 0, "missing import three")
	}
	if !regexp.MustCompile(`\btriple\s+`).MatchString(src) {
		addRepaintHit(&hits, "solid_missing_triple_coordinates", path, 0, "missing triple coordinates")
	}
	if regexp.MustCompile(`\bpair\b`).MatchString(src) {
		addRepaintHit(&hits, "solid_uses_pair_coordinates", path, firstLineMatching(src, `\bpair\b`), "uses pair coordinates in solid redraw")
	}
	if !strings.Contains(src, "currentprojection") {
		addRepaintHit(&hits, "solid_missing_projection", path, 0, "missing currentprojection")
	}
	return hits
}

func scanPGFPlotsRepaint(path, src string) []repaintHit {
	var hits []repaintHit
	if filepath.Ext(path) != ".tex" {
		addRepaintHit(&hits, "pgfplots_source_not_tex", path, 0, "PGFPlots redraw source must be .tex")
	}
	if !strings.Contains(src, `\begin{axis}`) {
		addRepaintHit(&hits, "pgfplots_missing_axis", path, 0, "missing PGFPlots axis")
	}
	return hits
}

func scanPieRepaint(path, src string) []repaintHit {
	var hits []repaintHit
	if filepath.Ext(path) != ".tex" {
		addRepaintHit(&hits, "pie_source_not_tex", path, 0, "pie redraw source must be .tex")
	}
	if !strings.Contains(src, `\pie`) && !strings.Contains(src, "pgf-pie") {
		addRepaintHit(&hits, "pie_missing_pgf_pie", path, 0, "missing pgf-pie pie chart source")
	}
	return hits
}

func addRepaintHit(hits *[]repaintHit, category, path string, line int, text string) {
	*hits = append(*hits, repaintHit{
		Category: category,
		Path:     path,
		Line:     line,
		Text:     text,
	})
}

func firstLineMatching(src, expr string) int {
	re := regexp.MustCompile(expr)
	for i, line := range strings.Split(src, "\n") {
		if re.MatchString(line) {
			return i + 1
		}
	}
	return 0
}

func dedupeRepaintHits(hits []repaintHit) []repaintHit {
	seen := map[string]bool{}
	out := make([]repaintHit, 0, len(hits))
	for _, hit := range hits {
		key := fmt.Sprintf("%s\x00%s", hit.Path, hit.Category)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, hit)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if repaintCategoryRank(out[i].Category) != repaintCategoryRank(out[j].Category) {
			return repaintCategoryRank(out[i].Category) < repaintCategoryRank(out[j].Category)
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Category < out[j].Category
	})
	return out
}

func containsSolidKeyword(src string) bool {
	for _, keyword := range []string{"立体", "空间", "三棱锥", "四棱锥", "三棱柱", "直三棱柱", "长方体", "正方体", "棱台", "四棱台"} {
		if strings.Contains(src, keyword) {
			return true
		}
	}
	return false
}

func repaintCategoryRank(category string) int {
	order := []string{
		"forbidden_visual_language",
		"forbidden_includegraphics",
		"source_wrapper_document",
		"solid_source_not_asy",
		"solid_missing_three_import",
		"solid_missing_triple_coordinates",
		"solid_uses_pair_coordinates",
		"solid_missing_projection",
		"pgfplots_source_not_tex",
		"pgfplots_missing_axis",
		"pie_source_not_tex",
		"pie_missing_pgf_pie",
		"source_absolute_path",
		"source_outside_img_repaint",
		"source_bad_extension",
		"manifest_count_mismatch",
		"repaint_pdf_missing",
		"repaint_pdf_empty",
		"repaint_pdf_older_than_source",
		"comparison_missing",
		"comparison_empty",
		"comparison_older_than_source",
		"build_artifact_in_output",
		"output_scan_error",
		"source_read_error",
	}
	for i, item := range order {
		if category == item {
			return i
		}
	}
	return len(order)
}

func truncateRepaintText(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

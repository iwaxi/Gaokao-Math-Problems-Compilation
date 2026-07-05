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
	if err := fs.Parse(args); err != nil {
		return err
	}

	entries, err := loadRepaintEntries(*root, *manifest)
	if err != nil {
		return err
	}

	var hits []repaintHit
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
		fmt.Println("verdict=FAIL_STATIC")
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
	for scanner.Scan() {
		lineNo++
		entry, ok, err := parseManifestLine(scanner.Text())
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
		}
		if ok {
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
	if !strings.Contains(src, "import three") {
		addRepaintHit(&hits, "solid_missing_three_import", path, 0, "missing import three")
	}
	if !regexp.MustCompile(`\btriple\s+`).MatchString(src) {
		addRepaintHit(&hits, "solid_missing_triple_coordinates", path, 0, "missing triple coordinates")
	}
	if regexp.MustCompile(`\bpair\s+`).MatchString(src) {
		addRepaintHit(&hits, "solid_uses_pair_coordinates", path, firstLineMatching(src, `\bpair\s+`), "uses pair coordinates in solid redraw")
	}
	return hits
}

func scanPGFPlotsRepaint(path, src string) []repaintHit {
	var hits []repaintHit
	if !strings.Contains(src, `\begin{axis}`) {
		addRepaintHit(&hits, "pgfplots_missing_axis", path, 0, "missing PGFPlots axis")
	}
	return hits
}

func scanPieRepaint(path, src string) []repaintHit {
	var hits []repaintHit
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
		"pgfplots_missing_axis",
		"pie_missing_pgf_pie",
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

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type sparsePage struct {
	page  int
	lines []string
}

// orphanLineHit is a diagnostic only: it reports likely prose orphan lines
// without making the page scanner fail.  Figure labels and other indented
// material can therefore be filtered by the caller's layout-indent limit.
type orphanLineHit struct {
	Page     int
	Category string
	Line     string
	Indent   int
}

var (
	headerWithPageRe = regexp.MustCompile(`^\s*\d{4}\s*年.*卷.*\s+\d+\s*$`)
	chapterTitleRe   = regexp.MustCompile(`^\s*\d{4}\s*年.*卷(?:（[^）]+）)?\s*$`)
	onlyPageNumberRe = regexp.MustCompile(`^\s*\d+\s*$`)
	onlyYearTocRe    = regexp.MustCompile(`^\s*(?:\d{4}\s*年\s*)+$`)
)

// Keep this whitelist narrow: Unicode punctuation is also used by math
// glyphs such as set braces and primes, which must not become prose hits.
var prosePunctuation = map[rune]struct{}{
	'.': {}, '。': {}, '，': {}, '；': {}, '：': {}, '？': {}, '！': {},
}

func main() {
	pdf := flag.String("pdf", "Compilation.pdf", "PDF to scan")
	minBodyLines := flag.Int("min-body-lines", 2, "report non-empty pages with fewer body lines")
	maxPrint := flag.Int("max", 80, "maximum sparse pages to print")
	orphanMaxPrint := flag.Int("orphan-max", 80, "maximum orphan lines to print (totals are always shown)")
	orphanIndentMax := flag.Int("orphan-indent-max", 12, "maximum leading layout spaces for orphan-line diagnostics")
	startPage := flag.Int("start-page", 1, "first 1-based page to scan")
	flag.Parse()

	pages, err := extractPDFPages(*pdf)
	if err != nil {
		exitPDFScanErr(err)
	}

	var hits []sparsePage
	var orphanHits []orphanLineHit
	for i, pageText := range pages {
		pageNo := i + 1
		if pageNo < *startPage {
			continue
		}
		body := bodyLines(pageText)
		if len(body) > 0 && len(body) < *minBodyLines {
			hits = append(hits, sparsePage{page: pageNo, lines: body})
		}
		orphanHits = append(orphanHits, findOrphanLines(pageText, pageNo, *orphanIndentMax)...)
	}

	sort.Slice(hits, func(i, j int) bool { return hits[i].page < hits[j].page })
	fmt.Printf("pdf=%s pages=%d min_body_lines=%d\n", *pdf, len(pages), *minBodyLines)
	fmt.Printf("## sparse_page: %d\n", len(hits))
	for i, hit := range hits {
		if i >= *maxPrint {
			fmt.Printf("... %d more\n", len(hits)-i)
			break
		}
		fmt.Printf("page %d body_lines=%d: %s\n", hit.page, len(hit.lines), strings.Join(hit.lines, " / "))
	}

	counts := map[string]int{}
	for _, hit := range orphanHits {
		counts[hit.Category]++
	}
	fmt.Printf("## orphan_line: %d singleton_han=%d prose_punctuation=%d indent_max=%d\n",
		len(orphanHits), counts["singleton-han"], counts["prose-punctuation"], *orphanIndentMax)
	for i, hit := range orphanHits {
		if i >= *orphanMaxPrint {
			fmt.Printf("... %d more orphan lines\n", len(orphanHits)-i)
			break
		}
		fmt.Printf("page %d category=%s indent=%d: %s\n", hit.Page, hit.Category, hit.Indent, hit.Line)
	}
}

func extractPDFPages(pdf string) ([]string, error) {
	cmd := exec.Command("pdftotext", "-layout", pdf, "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	text := strings.TrimSuffix(string(out), "\f")
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\f"), nil
}

func bodyLines(pageText string) []string {
	var out []string
	for _, raw := range strings.Split(pageText, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || isPDFHeaderFooter(line) {
			continue
		}
		out = append(out, normalizeSpaces(line))
	}
	return out
}

// classifyOrphanLine returns a stable category for exact singleton prose
// lines.  It intentionally does not classify math-plus-punctuation (for
// example "𝑇𝑛 .") or arbitrary figure labels as prose punctuation.
func classifyOrphanLine(line string) string {
	trimmed := strings.TrimSpace(line)
	runes := []rune(trimmed)
	if len(runes) != 1 {
		return ""
	}
	if unicode.Is(unicode.Han, runes[0]) {
		return "singleton-han"
	}
	if _, ok := prosePunctuation[runes[0]]; ok {
		return "prose-punctuation"
	}
	return ""
}

// pdftotext occasionally emits a punctuation glyph in its own layout row
// next to a purely mathematical row (formula tail, brace, or figure label).
// Treat that as extraction noise while retaining punctuation adjacent to Han
// prose, where a real orphan remains actionable.
func punctuationLayoutFragment(pageText, raw string) bool {
	lines := strings.Split(pageText, "\n")
	for i, candidate := range lines {
		if candidate != raw {
			continue
		}
		return punctuationLayoutFragmentAt(lines, i)
	}
	return false
}

func punctuationLayoutFragmentAt(lines []string, i int) bool {
	sawNonHan := false
	sawHan := false
	for _, step := range []int{-1, 1} {
		j := i + step
		for j >= 0 && j < len(lines) && strings.TrimSpace(lines[j]) == "" {
			j += step
		}
		if j < 0 || j >= len(lines) {
			continue
		}
		neighbour := strings.TrimSpace(lines[j])
		if neighbour != "" {
			if containsHan(neighbour) {
				sawHan = true
			} else {
				sawNonHan = true
			}
		}
	}
	// If both neighbours are of the same kind, the punctuation is likely a
	// glyph row split by layout extraction (both prose rows or both math/
	// figure rows).  Mixed neighbours retain the hit for manual review.
	return sawNonHan != sawHan
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func findOrphanLines(pageText string, page, maxIndent int) []orphanLineHit {
	if maxIndent < 0 {
		maxIndent = 0
	}
	var hits []orphanLineHit
	rawLines := strings.Split(pageText, "\n")
	for lineIndex, raw := range rawLines {
		indent := leadingLayoutSpaces(raw)
		if indent > maxIndent {
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "" || isPDFHeaderFooter(line) {
			continue
		}
		if category := classifyOrphanLine(line); category != "" {
			if category == "prose-punctuation" && punctuationLayoutFragmentAt(rawLines, lineIndex) {
				continue
			}
			hits = append(hits, orphanLineHit{
				Page:     page,
				Category: category,
				Line:     normalizeSpaces(line),
				Indent:   indent,
			})
		}
	}
	return hits
}

func leadingLayoutSpaces(line string) int {
	count := 0
	for _, r := range line {
		switch r {
		case ' ':
			count++
		case '\t':
			count += 4
		default:
			return count
		}
	}
	return count
}

func isPDFHeaderFooter(line string) bool {
	if onlyPageNumberRe.MatchString(line) || headerWithPageRe.MatchString(line) || chapterTitleRe.MatchString(line) || onlyYearTocRe.MatchString(line) {
		return true
	}
	if strings.HasPrefix(line, "目录") || strings.Contains(line, "Contents") {
		return true
	}
	if strings.Contains(line, ". . .") && strings.Contains(line, "年") {
		return true
	}
	if strings.HasSuffix(line, "年") && len([]rune(line)) <= 8 {
		return true
	}
	return false
}

func normalizeSpaces(s string) string {
	var out strings.Builder
	lastSpace := false
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		if unicode.IsSpace(r) {
			if !lastSpace {
				out.WriteRune(' ')
				lastSpace = true
			}
			continue
		}
		out.WriteRune(r)
		lastSpace = false
	}
	return out.String()
}

func exitPDFScanErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

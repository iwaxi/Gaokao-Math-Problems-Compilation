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

var (
	headerWithPageRe = regexp.MustCompile(`^\s*\d{4}\s*年.*卷.*\s+\d+\s*$`)
	chapterTitleRe   = regexp.MustCompile(`^\s*\d{4}\s*年.*卷(?:（[^）]+）)?\s*$`)
	onlyPageNumberRe = regexp.MustCompile(`^\s*\d+\s*$`)
	onlyYearTocRe    = regexp.MustCompile(`^\s*(?:\d{4}\s*年\s*)+$`)
)

func main() {
	pdf := flag.String("pdf", "Compilation.pdf", "PDF to scan")
	minBodyLines := flag.Int("min-body-lines", 2, "report non-empty pages with fewer body lines")
	maxPrint := flag.Int("max", 80, "maximum sparse pages to print")
	startPage := flag.Int("start-page", 1, "first 1-based page to scan")
	flag.Parse()

	pages, err := extractPDFPages(*pdf)
	if err != nil {
		exitPDFScanErr(err)
	}

	var hits []sparsePage
	for i, pageText := range pages {
		pageNo := i + 1
		if pageNo < *startPage {
			continue
		}
		body := bodyLines(pageText)
		if len(body) > 0 && len(body) < *minBodyLines {
			hits = append(hits, sparsePage{page: pageNo, lines: body})
		}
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

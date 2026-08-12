package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type solutionGapPaper struct {
	ContentPath    string
	SourcePDF      string
	GapCount       int
	GapOrdinals    []int
	ProvenancePath string
}

type precisionPaper struct {
	ContentPath string
	SourcePDF   string
}

var solutionGapTokenRE = regexp.MustCompile(
	`\\begin\{problem\}|\\begin\{answer\}|\\answer\{|\\begin\{solution\}|\\solution\{`,
)

func main() {
	contentRoot := flag.String("content", "content", "content root")
	precisionWorklist := flag.String("precision-worklist", "", "full precision worklist TSV")
	outPath := flag.String("out", "", "output TSV path; stdout when empty")
	flag.Parse()

	if *precisionWorklist == "" {
		fmt.Fprintln(os.Stderr, "-precision-worklist is required")
		os.Exit(2)
	}
	papers, err := buildSolutionGapWorklist(*contentRoot, *precisionWorklist)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	formatted := formatSolutionGapTSV(papers)
	if *outPath == "" {
		fmt.Print(formatted)
	} else if err := os.WriteFile(*outPath, []byte(formatted), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	totalGaps := 0
	for _, paper := range papers {
		totalGaps += paper.GapCount
	}
	fmt.Fprintf(os.Stderr, "papers=%d gaps=%d\n", len(papers), totalGaps)
}

func scanSolutionGapFile(path string, data []byte) solutionGapPaper {
	clean := stripTexComments(string(data))
	matches := solutionGapTokenRE.FindAllString(clean, -1)
	ordinal := 0
	active := false
	covered := false
	gaps := []int{}
	finishProblem := func() {
		if active && !covered {
			gaps = append(gaps, ordinal)
		}
	}

	for _, token := range matches {
		switch token {
		case `\begin{problem}`:
			finishProblem()
			ordinal++
			active = true
			covered = false
		default:
			if active {
				covered = true
			}
		}
	}
	finishProblem()

	return solutionGapPaper{
		ContentPath:    filepath.ToSlash(path),
		GapCount:       len(gaps),
		GapOrdinals:    gaps,
		ProvenancePath: solutionProvenancePath(path),
	}
}

func stripTexComments(text string) string {
	lines := strings.SplitAfter(text, "\n")
	var out strings.Builder
	out.Grow(len(text))
	for _, line := range lines {
		cut := len(line)
		for i := 0; i < len(line); i++ {
			if line[i] != '%' {
				continue
			}
			backslashes := 0
			for j := i - 1; j >= 0 && line[j] == '\\'; j-- {
				backslashes++
			}
			if backslashes%2 == 0 {
				cut = i
				break
			}
		}
		out.WriteString(line[:cut])
		if cut < len(line) && strings.HasSuffix(line, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func buildSolutionGapWorklist(contentRoot, precisionWorklist string) ([]solutionGapPaper, error) {
	precisionPapers, err := readPrecisionPapers(precisionWorklist)
	if err != nil {
		return nil, err
	}
	papers := make([]solutionGapPaper, 0, len(precisionPapers))
	for _, precision := range precisionPapers {
		filePath := resolveContentPath(contentRoot, precision.ContentPath)
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", precision.ContentPath, err)
		}
		paper := scanSolutionGapFile(precision.ContentPath, data)
		if paper.GapCount == 0 {
			continue
		}
		paper.SourcePDF = precision.SourcePDF
		papers = append(papers, paper)
	}
	return papers, nil
}

func readPrecisionPapers(path string) ([]precisionPaper, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	header := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
	contentIndex, sourceIndex := -1, -1
	for i, column := range header {
		switch column {
		case "content_path":
			contentIndex = i
		case "source_pdf":
			sourceIndex = i
		}
	}
	if contentIndex < 0 || sourceIndex < 0 {
		return nil, fmt.Errorf("precision worklist missing content_path or source_pdf column")
	}

	var papers []precisionPaper
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) <= contentIndex || len(fields) <= sourceIndex {
			return nil, fmt.Errorf("malformed precision worklist row %q", line)
		}
		papers = append(papers, precisionPaper{
			ContentPath: fields[contentIndex],
			SourcePDF:   fields[sourceIndex],
		})
	}
	return papers, scanner.Err()
}

func resolveContentPath(contentRoot, contentPath string) string {
	if filepath.IsAbs(contentPath) {
		return contentPath
	}
	if _, err := os.Stat(contentPath); err == nil {
		return contentPath
	}
	root, err := filepath.Abs(contentRoot)
	if err != nil {
		root = contentRoot
	}
	slashPath := filepath.FromSlash(contentPath)
	if filepath.Base(root) == firstPathPart(slashPath) {
		return filepath.Join(filepath.Dir(root), slashPath)
	}
	return filepath.Join(root, slashPath)
}

func firstPathPart(path string) string {
	clean := filepath.Clean(path)
	if volume := filepath.VolumeName(clean); volume != "" {
		clean = strings.TrimPrefix(clean, volume)
	}
	clean = strings.TrimLeft(clean, string(filepath.Separator))
	if index := strings.IndexRune(clean, filepath.Separator); index >= 0 {
		return clean[:index]
	}
	return clean
}

func solutionProvenancePath(contentPath string) string {
	slashPath := filepath.ToSlash(contentPath)
	parts := strings.Split(slashPath, "/")
	if len(parts) >= 3 && parts[0] == "content" {
		name := strings.TrimSuffix(parts[len(parts)-1], filepath.Ext(parts[len(parts)-1]))
		return filepath.ToSlash(filepath.Join("provenance", "solutions", parts[1], name+".md"))
	}
	name := strings.TrimSuffix(filepath.Base(contentPath), filepath.Ext(contentPath))
	return filepath.ToSlash(filepath.Join("provenance", "solutions", "unknown", name+".md"))
}

func formatSolutionGapTSV(papers []solutionGapPaper) string {
	var out strings.Builder
	out.WriteString("content_path\tsource_pdf\tgap_count\tprovenance_path\n")
	for _, paper := range papers {
		out.WriteString(paper.ContentPath)
		out.WriteByte('\t')
		out.WriteString(paper.SourcePDF)
		out.WriteByte('\t')
		out.WriteString(strconv.Itoa(paper.GapCount))
		out.WriteByte('\t')
		out.WriteString(paper.ProvenancePath)
		out.WriteByte('\n')
	}
	return out.String()
}

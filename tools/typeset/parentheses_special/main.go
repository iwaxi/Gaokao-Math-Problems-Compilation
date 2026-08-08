package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root := flag.String("root", "content", "content root or one TeX file")
	parenthesesSpecial := flag.Bool("parentheses-special", false, "enable the isolated parentheses-only scanner and rewriter")
	dryRun := flag.Bool("dry-run", false, "report deterministic parentheses-only changes without writing")
	apply := flag.Bool("apply", false, "write deterministic parentheses-only changes")
	jsonl := flag.Bool("jsonl", false, "print findings as JSONL after the summary")
	worklistIn := flag.String("worklist-in", "", "full precision worklist to filter to parentheses candidates")
	worklistOut := flag.String("worklist-out", "", "write the filtered parentheses candidate worklist")
	max := flag.Int("max", 80, "maximum findings to print; 0 prints none")
	flag.Parse()

	if !*parenthesesSpecial {
		exit(fmt.Errorf("-parentheses-special is required; no general punctuation mode is available"))
	}
	if *dryRun == *apply {
		exit(fmt.Errorf("choose exactly one of -dry-run or -apply"))
	}
	if (*worklistIn == "") != (*worklistOut == "") {
		exit(fmt.Errorf("-worklist-in and -worklist-out must be used together"))
	}
	files, err := collectTexFiles(*root)
	if err != nil {
		exit(err)
	}

	var total summary
	var findings []finding
	pendingFiles := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			exit(err)
		}
		analysis := analyzeSource(filepath.ToSlash(path), string(data))
		total.add(analysis.summary)
		findings = append(findings, analysis.findings...)
		if len(analysis.edits) == 0 {
			continue
		}
		pendingFiles++
		if !*apply {
			continue
		}
		rewritten, err := applyEdits(string(data), analysis.edits)
		if err != nil {
			exit(fmt.Errorf("%s: %w", path, err))
		}
		info, err := os.Stat(path)
		if err != nil {
			exit(err)
		}
		if err := os.WriteFile(path, []byte(rewritten), info.Mode().Perm()); err != nil {
			exit(err)
		}
	}
	total.scannedFiles = len(files)
	total.pendingFiles = pendingFiles

	printSummary(total)
	if *worklistIn != "" {
		candidatePaths := make(map[string]bool)
		for _, item := range findings {
			candidatePaths[filepath.ToSlash(item.Path)] = true
		}
		data, err := os.ReadFile(*worklistIn)
		if err != nil {
			exit(err)
		}
		filtered, count, err := filterCandidateWorklist(string(data), candidatePaths)
		if err != nil {
			exit(err)
		}
		if count != len(candidatePaths) {
			exit(fmt.Errorf("candidate worklist matched %d of %d files", count, len(candidatePaths)))
		}
		if err := os.WriteFile(*worklistOut, []byte(filtered), 0o644); err != nil {
			exit(err)
		}
		fmt.Printf("candidate_files=%d\n", count)
		fmt.Printf("candidate_worklist=%s\n", filepath.ToSlash(*worklistOut))
	}
	if *jsonl {
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		for _, item := range findings {
			if err := enc.Encode(item); err != nil {
				exit(err)
			}
		}
		return
	}
	limit := *max
	if limit < 0 {
		limit = 0
	}
	for i, item := range findings {
		if i >= limit {
			break
		}
		fmt.Printf("%s:%d:%d [%s] %s\n", item.Path, item.Line, item.Column, item.Category, item.Excerpt)
	}
	if len(findings) > limit {
		fmt.Printf("... %d more findings\n", len(findings)-limit)
	}
}

func filterCandidateWorklist(input string, candidates map[string]bool) (string, int, error) {
	lines := strings.SplitAfter(input, "\n")
	if len(lines) == 0 {
		return "", 0, fmt.Errorf("empty worklist")
	}
	header := strings.TrimSuffix(lines[0], "\n")
	columns := strings.Split(header, "\t")
	pathColumn := -1
	for i, column := range columns {
		if column == "content_path" {
			pathColumn = i
			break
		}
	}
	if pathColumn < 0 {
		return "", 0, fmt.Errorf("worklist missing content_path column")
	}
	var out strings.Builder
	out.WriteString(lines[0])
	count := 0
	for _, lineWithNL := range lines[1:] {
		line := strings.TrimSuffix(lineWithNL, "\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if pathColumn >= len(fields) {
			return "", 0, fmt.Errorf("malformed worklist row: %q", line)
		}
		path := filepath.ToSlash(fields[pathColumn])
		if !candidates[path] {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
		count++
	}
	return out.String(), count, nil
}

func printSummary(s summary) {
	fmt.Printf("scanned_files=%d\n", s.scannedFiles)
	fmt.Printf("text_halfwidth_paren_outside_math=%d\n", s.textHalfwidthParenOutsideMath)
	fmt.Printf("condition_paren_not_independent=%d\n", s.conditionParenNotIndependent)
	fmt.Printf("unclassified_parenthesis=%d\n", s.unclassifiedParenthesis)
	fmt.Printf("protected_parenthesis_math=%d\n", s.protectedMath)
	fmt.Printf("protected_parenthesis_tex_syntax=%d\n", s.protectedSyntax)
	fmt.Printf("protected_parenthesis_comment=%d\n", s.protectedComment)
	fmt.Printf("protected_parenthesis_command_argument=%d\n", s.protectedCommandArgument)
	fmt.Printf("protected_parenthesis_url_path=%d\n", s.protectedPathURL)
	fmt.Printf("protected_parenthesis_verbatim=%d\n", s.protectedVerbatim)
	fmt.Printf("dry_run_pending_files=%d\n", s.pendingFiles)
	fmt.Printf("dry_run_pending_changes=%d\n", s.pendingChanges)
}

func collectTexFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if filepath.Ext(root) != ".tex" {
			return nil, fmt.Errorf("%s is not a TeX file", root)
		}
		return []string{root}, nil
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if filepath.Ext(path) == ".tex" {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func exit(err error) {
	if !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(1)
}

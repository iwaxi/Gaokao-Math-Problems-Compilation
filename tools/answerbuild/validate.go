package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type ValidationResult struct {
	Reference           string `json:"reference"`
	Candidate           string `json:"candidate"`
	ReferencePages      int    `json:"reference_pages"`
	CandidatePages      int    `json:"candidate_pages"`
	PageCountEqual      bool   `json:"page_count_equal"`
	TextEqual           bool   `json:"text_equal"`
	TextMismatchedPages []int  `json:"text_mismatched_pages,omitempty"`
	RenderedEqual       bool   `json:"rendered_equal"`
	SamplePages         []int  `json:"sample_pages"`
	MismatchedPages     []int  `json:"mismatched_pages,omitempty"`
	Valid               bool   `json:"valid"`
}

func (result *ValidationResult) Finalize() {
	result.Valid = result.PageCountEqual && result.TextEqual && result.RenderedEqual
}

func DeterministicSamplePages(total int) []int {
	if total <= 0 {
		return nil
	}
	set := make(map[int]struct{})
	front := 13
	if total < front {
		front = total
	}
	for page := 1; page <= front; page++ {
		set[page] = struct{}{}
	}
	for _, page := range []int{total / 4, total / 2, (3 * total) / 4, total} {
		if page >= 1 && page <= total {
			set[page] = struct{}{}
		}
	}
	pages := make([]int, 0, len(set))
	for page := range set {
		pages = append(pages, page)
	}
	sort.Ints(pages)
	return pages
}

func ParsePageCount(output string) (int, error) {
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "Pages:") {
			continue
		}
		pages, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
		if err != nil {
			return 0, fmt.Errorf("parse page count: %w", err)
		}
		return pages, nil
	}
	return 0, errors.New("pdfinfo did not report page count")
}

func ValidatePDF(ctx context.Context, reference, candidate, outDir string) (ValidationResult, error) {
	result := ValidationResult{Reference: reference, Candidate: candidate}
	var err error
	result.ReferencePages, err = pdfPages(reference)
	if err != nil {
		return result, err
	}
	result.CandidatePages, err = pdfPages(candidate)
	if err != nil {
		return result, err
	}
	result.PageCountEqual = result.ReferencePages == result.CandidatePages
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return result, err
	}
	refText := filepath.Join(outDir, "reference.txt")
	candidateText := filepath.Join(outDir, "candidate.txt")
	if err := runQuiet(ctx, "pdftotext", "-layout", reference, refText); err != nil {
		return result, err
	}
	if err := runQuiet(ctx, "pdftotext", "-layout", candidate, candidateText); err != nil {
		return result, err
	}
	refData, err := os.ReadFile(refText)
	if err != nil {
		return result, err
	}
	candidateData, err := os.ReadFile(candidateText)
	if err != nil {
		return result, err
	}
	result.TextEqual = digest(refData) == digest(candidateData)
	result.TextMismatchedPages = MismatchedTextPages(refData, candidateData)

	if result.PageCountEqual {
		result.SamplePages = mergePages(DeterministicSamplePages(result.ReferencePages), result.TextMismatchedPages)
		for _, page := range result.SamplePages {
			refPrefix := filepath.Join(outDir, fmt.Sprintf("reference-%04d", page))
			candidatePrefix := filepath.Join(outDir, fmt.Sprintf("candidate-%04d", page))
			pageArg := strconv.Itoa(page)
			if err := runQuiet(ctx, "pdftoppm", "-f", pageArg, "-l", pageArg, "-r", "96", "-png", "-singlefile", reference, refPrefix); err != nil {
				return result, err
			}
			if err := runQuiet(ctx, "pdftoppm", "-f", pageArg, "-l", pageArg, "-r", "96", "-png", "-singlefile", candidate, candidatePrefix); err != nil {
				return result, err
			}
			refPNG, err := os.ReadFile(refPrefix + ".png")
			if err != nil {
				return result, err
			}
			candidatePNG, err := os.ReadFile(candidatePrefix + ".png")
			if err != nil {
				return result, err
			}
			if digest(refPNG) != digest(candidatePNG) {
				result.MismatchedPages = append(result.MismatchedPages, page)
			}
		}
	}
	result.RenderedEqual = result.PageCountEqual && len(result.MismatchedPages) == 0
	result.Finalize()
	return result, nil
}

func MismatchedTextPages(reference, candidate []byte) []int {
	referencePages := bytes.Split(reference, []byte{'\f'})
	candidatePages := bytes.Split(candidate, []byte{'\f'})
	count := len(referencePages)
	if len(candidatePages) > count {
		count = len(candidatePages)
	}
	var mismatches []int
	for index := 0; index < count; index++ {
		var referencePage, candidatePage []byte
		if index < len(referencePages) {
			referencePage = referencePages[index]
		}
		if index < len(candidatePages) {
			candidatePage = candidatePages[index]
		}
		if !bytes.Equal(referencePage, candidatePage) {
			mismatches = append(mismatches, index+1)
		}
	}
	return mismatches
}

func mergePages(groups ...[]int) []int {
	set := make(map[int]struct{})
	for _, group := range groups {
		for _, page := range group {
			set[page] = struct{}{}
		}
	}
	pages := make([]int, 0, len(set))
	for page := range set {
		pages = append(pages, page)
	}
	sort.Ints(pages)
	return pages
}

func runQuiet(ctx context.Context, argv ...string) error {
	if len(argv) == 0 {
		return errors.New("missing command")
	}
	command := exec.CommandContext(ctx, argv[0], argv[1:]...)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run %q: %w: %s", argv[0], err, strings.TrimSpace(string(output)))
	}
	return nil
}

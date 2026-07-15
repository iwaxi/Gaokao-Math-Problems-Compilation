package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type TOCEntry struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

var partPattern = regexp.MustCompile(`\\contentsline\{part\}\{([^{}]+)\}\{\}\{\}`)

func ParseEntryGraph(root, entry string) ([]TOCEntry, error) {
	entryPath, err := safeJoin(root, entry)
	if err != nil {
		return nil, err
	}
	mainData, err := os.ReadFile(entryPath)
	if err != nil {
		return nil, fmt.Errorf("read entry file: %w", err)
	}
	mainText := stripTeXComments(string(mainData))
	partMatches := partPattern.FindAllStringSubmatch(mainText, -1)
	var parts []string
	for _, match := range partMatches {
		parts = append(parts, match[1])
	}

	mainInputs, err := commandArguments(mainText, "input")
	if err != nil {
		return nil, fmt.Errorf("parse entry inputs: %w", err)
	}
	var indexes []string
	for _, input := range mainInputs {
		clean := cleanTeXPath(input)
		if _, err := safeJoin(root, clean); err != nil {
			return nil, err
		}
		if strings.HasPrefix(filepath.ToSlash(clean), "index/") {
			indexes = append(indexes, clean)
		}
	}
	if len(parts) != len(indexes) {
		return nil, fmt.Errorf("part/index count mismatch: %d parts, %d indexes", len(parts), len(indexes))
	}

	entries := make([]TOCEntry, 0, len(parts)*2)
	for i, indexPath := range indexes {
		entries = append(entries, TOCEntry{Kind: "part", Title: parts[i]})
		fullIndex, err := safeJoin(root, indexPath)
		if err != nil {
			return nil, err
		}
		indexData, err := os.ReadFile(fullIndex)
		if err != nil {
			return nil, fmt.Errorf("read index %s: %w", indexPath, err)
		}
		paperInputs, err := commandArguments(stripTeXComments(string(indexData)), "input")
		if err != nil {
			return nil, fmt.Errorf("parse index %s: %w", indexPath, err)
		}
		for _, paperPath := range paperInputs {
			paperPath = cleanTeXPath(paperPath)
			if !strings.HasPrefix(filepath.ToSlash(paperPath), "content/") {
				return nil, fmt.Errorf("index %s contains non-content input %q", indexPath, paperPath)
			}
			fullPaper, err := safeJoin(root, paperPath)
			if err != nil {
				return nil, err
			}
			paperData, err := os.ReadFile(fullPaper)
			if err != nil {
				return nil, fmt.Errorf("read content %s: %w", paperPath, err)
			}
			chapters, err := commandArguments(stripTeXComments(string(paperData)), "chapter")
			if err != nil {
				return nil, fmt.Errorf("parse chapter in %s: %w", paperPath, err)
			}
			if len(chapters) != 1 {
				return nil, fmt.Errorf("content %s has %d chapter commands, want 1", paperPath, len(chapters))
			}
			entries = append(entries, TOCEntry{Kind: "chapter", Title: chapters[0]})
		}
	}
	return entries, nil
}

func WriteTOCSkeleton(path string, entries []TOCEntry, placeholder string) error {
	data, err := RenderTOCSkeleton(entries, placeholder)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create TOC directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write TOC skeleton: %w", err)
	}
	return nil
}

func RenderTOCSkeleton(entries []TOCEntry, placeholder string) ([]byte, error) {
	if placeholder == "" {
		return nil, errors.New("page placeholder is required")
	}
	var output bytes.Buffer
	for _, entry := range entries {
		switch entry.Kind {
		case "part":
			fmt.Fprintf(&output, "\\contentsline {part}{%s}{}{}\n", entry.Title)
		case "chapter":
			fmt.Fprintf(&output, "\\contentsline {chapter}{%s}{%s}{}%%\n", entry.Title, placeholder)
		default:
			return nil, fmt.Errorf("unsupported TOC entry kind %q", entry.Kind)
		}
	}
	return output.Bytes(), nil
}

func commandArguments(text, command string) ([]string, error) {
	needle := "\\" + command
	var arguments []string
	for offset := 0; ; {
		index := strings.Index(text[offset:], needle)
		if index < 0 {
			return arguments, nil
		}
		start := offset + index + len(needle)
		for start < len(text) && (text[start] == ' ' || text[start] == '\t' || text[start] == '\r' || text[start] == '\n') {
			start++
		}
		if start >= len(text) || text[start] != '{' {
			offset = start
			continue
		}
		depth := 1
		for cursor := start + 1; cursor < len(text); cursor++ {
			if text[cursor] == '\\' {
				cursor++
				continue
			}
			switch text[cursor] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					arguments = append(arguments, text[start+1:cursor])
					offset = cursor + 1
					goto next
				}
			}
		}
		return nil, fmt.Errorf("unclosed argument for %s", needle)
	next:
	}
}

func safeJoin(root, relative string) (string, error) {
	clean := cleanTeXPath(relative)
	if filepath.IsAbs(clean) {
		return "", fmt.Errorf("absolute input path %q is not allowed", relative)
	}
	joined := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, joined)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("input path %q escapes repository", relative)
	}
	return joined, nil
}

func cleanTeXPath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "./")
	return filepath.Clean(filepath.FromSlash(path))
}

func stripTeXComments(text string) string {
	var output strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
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
				if strings.HasSuffix(line, "\n") {
					output.WriteString(line[:cut])
					output.WriteByte('\n')
				} else {
					output.WriteString(line[:cut])
				}
				break
			}
		}
		if cut == len(line) {
			output.WriteString(line)
		}
	}
	return output.String()
}

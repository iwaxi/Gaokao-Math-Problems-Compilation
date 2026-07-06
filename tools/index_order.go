package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var indexInputRe = regexp.MustCompile(`^\\input\{content/([0-9]{4})/([^}]+)\.tex\}$`)

type indexLine struct {
	raw     string
	year    int
	slug    string
	stem    string
	variant string
	input   bool
}

func main() {
	write := flag.Bool("write", false, "rewrite index/*.tex")
	flag.Parse()

	files, err := filepath.Glob("index/*.tex")
	if err != nil {
		fmt.Fprintf(os.Stderr, "glob index: %v\n", err)
		os.Exit(1)
	}
	changed := false
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", path, err)
			os.Exit(1)
		}
		next := normalizeIndexInputs(string(data))
		if next == string(data) {
			continue
		}
		changed = true
		fmt.Println(path)
		if *write {
			if err := os.WriteFile(path, []byte(next), 0644); err != nil {
				fmt.Fprintf(os.Stderr, "write %s: %v\n", path, err)
				os.Exit(1)
			}
		}
	}
	if changed && !*write {
		os.Exit(1)
	}
}

func normalizeIndexInputs(text string) string {
	trailingNewline := strings.HasSuffix(text, "\n")
	rawLines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	lines := make([]indexLine, 0, len(rawLines))
	hasUnified := map[string]bool{}

	for _, raw := range rawLines {
		line := parseIndexLine(raw)
		lines = append(lines, line)
		if line.input && line.variant == "" {
			hasUnified[line.yearStemKey()] = true
		}
	}

	filtered := make([]indexLine, 0, len(lines))
	for _, line := range lines {
		if line.input && line.variant != "" && hasUnified[line.yearStemKey()] && line.year >= 2020 {
			continue
		}
		if line.input && line.year == 2018 && line.slug == "tianjin" {
			continue
		}
		filtered = append(filtered, line)
	}

	for i := 0; i+1 < len(filtered); i++ {
		a := filtered[i]
		b := filtered[i+1]
		if a.input && b.input && a.year == b.year && a.stem == b.stem && a.variant == "liberal" && b.variant == "science" {
			filtered[i], filtered[i+1] = filtered[i+1], filtered[i]
			i++
		}
	}

	out := make([]string, len(filtered))
	for i, line := range filtered {
		out[i] = line.raw
	}
	result := strings.Join(out, "\n")
	if trailingNewline {
		result += "\n"
	}
	return result
}

func parseIndexLine(raw string) indexLine {
	line := indexLine{raw: raw}
	match := indexInputRe.FindStringSubmatch(raw)
	if match == nil {
		return line
	}
	year, err := strconv.Atoi(match[1])
	if err != nil {
		return line
	}
	line.input = true
	line.year = year
	line.slug = match[2]
	line.stem = line.slug
	if strings.HasSuffix(line.slug, "_liberal") {
		line.stem = strings.TrimSuffix(line.slug, "_liberal")
		line.variant = "liberal"
	} else if strings.HasSuffix(line.slug, "_science") {
		line.stem = strings.TrimSuffix(line.slug, "_science")
		line.variant = "science"
	}
	return line
}

func (line indexLine) yearStemKey() string {
	return strconv.Itoa(line.year) + "/" + line.stem
}

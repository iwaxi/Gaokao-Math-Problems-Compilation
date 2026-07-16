package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	season  string
	rank    int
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

	for start := 0; start < len(filtered); {
		if !filtered[start].input {
			start++
			continue
		}
		end := start
		for end < len(filtered) && filtered[end].input {
			end++
		}
		sort.SliceStable(filtered[start:end], func(i, j int) bool {
			return filtered[start+i].rank < filtered[start+j].rank
		})
		for i := start; i+1 < end; i++ {
			a := filtered[i]
			b := filtered[i+1]
			if samePaper(a, b) && a.variant == "liberal" && b.variant == "science" {
				filtered[i], filtered[i+1] = b, a
				if i > start {
					i -= 2
				}
			}
		}
		start = end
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
	for _, candidate := range []string{"spring", "autumn"} {
		if strings.HasSuffix(line.stem, "_"+candidate) {
			line.stem = strings.TrimSuffix(line.stem, "_"+candidate)
			line.season = candidate
			break
		}
	}
	if strings.HasSuffix(line.stem, "_liberal") {
		line.stem = strings.TrimSuffix(line.stem, "_liberal")
		line.variant = "liberal"
	} else if strings.HasSuffix(line.stem, "_science") {
		line.stem = strings.TrimSuffix(line.stem, "_science")
		line.variant = "science"
	}
	line.rank = categoryRank(line.slug)
	return line
}

func categoryRank(slug string) int {
	switch {
	case strings.Contains(slug, "new_gaokao"):
		return 0
	case strings.Contains(slug, "new_curriculum"):
		return 20
	case strings.Contains(slug, "syllabus") || strings.Contains(slug, "old_curriculum"):
		return 30
	case strings.Contains(slug, "national"):
		return 10
	default:
		return 40
	}
}

func samePaper(a, b indexLine) bool {
	return a.input && b.input && a.year == b.year && a.stem == b.stem && a.season == b.season && a.variant != "" && b.variant != ""
}

func (line indexLine) yearStemKey() string {
	return strconv.Itoa(line.year) + "/" + line.stem + "/" + line.season
}

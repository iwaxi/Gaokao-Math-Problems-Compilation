package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flowscan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "img_repaint", "root directory to scan")
	jsonl := fs.Bool("jsonl", false, "emit one JSON object per issue")
	strictReview := fs.Bool("strict-review", false, "treat review issues as failures")
	max := fs.Int("max", 200, "maximum human-readable issues")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *max < 0 {
		fmt.Fprintln(stderr, "-max must be non-negative")
		return 2
	}
	info, err := os.Stat(*root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if !info.IsDir() {
		fmt.Fprintln(stderr, "-root must be a directory")
		return 2
	}
	issues, scanned, err := scanTree(filepath.Clean(*root))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Path != issues[j].Path {
			return issues[i].Path < issues[j].Path
		}
		if issues[i].Line != issues[j].Line {
			return issues[i].Line < issues[j].Line
		}
		return issues[i].Category < issues[j].Category
	})
	hard, reviews := 0, 0
	for _, issue := range issues {
		if issue.Severity == SeverityHard {
			hard++
		} else if issue.Severity == SeverityReview {
			reviews++
		}
	}
	if *jsonl {
		for _, issue := range issues {
			line, marshalErr := json.Marshal(issue)
			if marshalErr != nil {
				fmt.Fprintln(stderr, marshalErr)
				return 2
			}
			fmt.Fprintln(stdout, string(line))
		}
	} else {
		verdict := "PASS"
		if hard > 0 || (*strictReview && reviews > 0) {
			verdict = "FAIL"
		}
		fmt.Fprintf(stdout, "scanned_sources=%d hard_errors=%d reviews=%d verdict=%s\n", scanned, hard, reviews, verdict)
		for i, issue := range issues {
			if i >= *max {
				fmt.Fprintf(stdout, "... %d more\n", len(issues)-i)
				break
			}
			fmt.Fprintf(stdout, "%s:%d: %s: %.3f mm: %s\n", issue.Path, issue.Line, issue.Category, issue.MeasureMM, issue.Text)
		}
	}
	if hard > 0 || (*strictReview && reviews > 0) {
		return 1
	}
	return 0
}

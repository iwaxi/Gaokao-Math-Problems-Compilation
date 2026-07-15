package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseEntryGraphPreservesSourceOrderAndBalancedTitles(t *testing.T) {
	root := t.TempDir()
	writeFixture := func(path, content string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture("Compilation-answer.tex", `
\addtocontents{toc}{\protect\contentsline{part}{2026年}{}{}}%
\input{./index/2026.tex}
\addtocontents{toc}{\protect\contentsline{part}{2025年}{}{}}%
\input{./index/2025.tex}
`)
	writeFixture("index/2026.tex", "\\input{content/2026/a.tex}\r\n\\input{content/2026/b.tex}\r\n")
	writeFixture("index/2025.tex", "\\input{content/2025/c.tex}\n")
	writeFixture("content/2026/a.tex", "% comment\n\\chapter{2026年全国I卷}\n")
	writeFixture("content/2026/b.tex", "\\chapter{2026年\\textbf{测试}卷}\n")
	writeFixture("content/2025/c.tex", "\\chapter{2025年上海卷（春）}\n")

	entries, err := ParseEntryGraph(root, "Compilation-answer.tex")
	if err != nil {
		t.Fatal(err)
	}
	want := []TOCEntry{
		{Kind: "part", Title: "2026年"},
		{Kind: "chapter", Title: "2026年全国I卷"},
		{Kind: "chapter", Title: `2026年\textbf{测试}卷`},
		{Kind: "part", Title: "2025年"},
		{Kind: "chapter", Title: "2025年上海卷（春）"},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries = %#v, want %#v", entries, want)
	}
}

func TestWriteTOCSkeletonUsesWidthStablePagePlaceholder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answer-skeleton.toc")
	entries := []TOCEntry{
		{Kind: "part", Title: "2026年"},
		{Kind: "chapter", Title: "2026年全国I卷"},
	}
	if err := WriteTOCSkeleton(path, entries, "8888"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "\\contentsline {part}{2026年}{}{}\n" +
		"\\contentsline {chapter}{2026年全国I卷}{8888}{}%\n"
	if string(data) != want {
		t.Fatalf("skeleton = %q, want %q", data, want)
	}
}

func TestParseEntryGraphRejectsInputOutsideRepository(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "Compilation-answer.tex")
	if err := os.WriteFile(entry, []byte("\\input{../outside.tex}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseEntryGraph(root, "Compilation-answer.tex"); err == nil {
		t.Fatal("ParseEntryGraph returned nil error for escaping input")
	}
}

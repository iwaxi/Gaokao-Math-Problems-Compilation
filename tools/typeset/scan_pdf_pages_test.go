package main

import "testing"

func TestClassifyOrphanLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "single Han", line: "则", want: "singleton-han"},
		{name: "period", line: ".", want: "prose-punctuation"},
		{name: "Chinese comma", line: "，", want: "prose-punctuation"},
		{name: "Chinese semicolon", line: "；", want: "prose-punctuation"},
		{name: "Chinese colon", line: "：", want: "prose-punctuation"},
		{name: "Chinese question", line: "？", want: "prose-punctuation"},
		{name: "Chinese exclamation", line: "！", want: "prose-punctuation"},
		{name: "Chinese full stop", line: "。", want: "prose-punctuation"},
		{name: "ordinary prose", line: "这是完整的一行。", want: ""},
		{name: "math plus punctuation", line: "𝑇𝑛 .", want: ""},
		{name: "set brace is math extraction", line: "{", want: ""},
		{name: "prime is math extraction", line: "′", want: ""},
		{name: "enumeration comma is not prose singleton", line: "、", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyOrphanLine(tt.line); got != tt.want {
				t.Fatalf("classifyOrphanLine(%q) = %q, want %q", tt.line, got, tt.want)
			}
		})
	}
}

func TestClassifyOrphanLineRejectsUnicodePunctuationOutsideProseWhitelist(t *testing.T) {
	for _, line := range []string{"{", "}", "′", "″", "∣", "、", "（", "）", "［", "］"} {
		if got := classifyOrphanLine(line); got != "" {
			t.Fatalf("classifyOrphanLine(%q) = %q, want no prose hit", line, got)
		}
	}
}

func TestFindOrphanLinesHonorsLayoutIndentAndHeaders(t *testing.T) {
	page := "  则\n             图中标注\n .\n  123\n"
	hits := findOrphanLines(page, 7, 12)
	if len(hits) != 2 {
		t.Fatalf("findOrphanLines returned %d hits, want 2: %#v", len(hits), hits)
	}
	if hits[0].Category != "singleton-han" || hits[0].Line != "则" || hits[0].Page != 7 {
		t.Fatalf("first hit = %#v", hits[0])
	}
	if hits[1].Category != "prose-punctuation" || hits[1].Line != "." {
		t.Fatalf("second hit = %#v", hits[1])
	}
}

func TestFindOrphanLinesSuppressesPunctuationLayoutFragments(t *testing.T) {
	mathFragment := "  \\(x=1\\)\n .\n  \\begin{align*}\n"
	if hits := findOrphanLines(mathFragment, 3, 12); len(hits) != 0 {
		t.Fatalf("math extraction fragment produced hits: %#v", hits)
	}
	prose := "中文正文\n .\n  123\n"
	hits := findOrphanLines(prose, 4, 12)
	if len(hits) != 1 || hits[0].Category != "prose-punctuation" {
		t.Fatalf("prose punctuation hit = %#v, want one prose-punctuation", hits)
	}
}

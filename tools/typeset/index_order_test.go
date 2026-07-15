package main

import (
	"strings"
	"testing"
)

func TestNormalizeIndexInputsOrdersScienceBeforeLiberal(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2018/tianjin_liberal.tex}`,
		`\input{content/2018/tianjin_science.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	want := strings.Join([]string{
		`\input{content/2018/tianjin_science.tex}`,
		`\input{content/2018/tianjin_liberal.tex}`,
	}, "\n") + "\n"

	if got != want {
		t.Fatalf("normalized index = %q, want %q", got, want)
	}
}

func TestNormalizeIndexInputsDropsDuplicateUnifiedScience(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2020/beijing.tex}`,
		`\input{content/2020/beijing_liberal.tex}`,
		`\input{content/2020/beijing_science.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	if strings.Contains(got, "beijing_liberal") || strings.Contains(got, "beijing_science") {
		t.Fatalf("duplicate liberal/science entries were not removed: %q", got)
	}
	if !strings.Contains(got, `\input{content/2020/beijing.tex}`) {
		t.Fatalf("unified entry was removed: %q", got)
	}
}

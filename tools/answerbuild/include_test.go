package main

import (
	"strings"
	"testing"
)

func TestBuildIncludeVariantChangesOnlyYearIndexInputs(t *testing.T) {
	source := []byte(`
\input{styles.tex}
\input{./index/2026.tex}
\input{./index/2025.tex}
`)
	variant, count, err := BuildIncludeVariant(source)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("replacement count = %d, want 2", count)
	}
	text := string(variant)
	if !strings.Contains(text, `\input{styles.tex}`) {
		t.Fatalf("styles input changed:\n%s", text)
	}
	for _, expected := range []string{`\clearpage\include{index/2026}`, `\clearpage\include{index/2025}`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("variant missing %q:\n%s", expected, text)
		}
	}
}

func TestBuildIncludeVariantRejectsSourceWithoutYearInputs(t *testing.T) {
	if _, _, err := BuildIncludeVariant([]byte("\\input{styles.tex}\n")); err == nil {
		t.Fatal("BuildIncludeVariant returned nil error without year inputs")
	}
}

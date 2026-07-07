package main

import "testing"

func TestScanLinebreaksFlagsShortstackAndManualBreaks(t *testing.T) {
	input := "\\begin{problem}\n" +
		"\\choices\n" +
		"  {\\shortstack{\\(f(x)\\) 的图象\\\\关于直线 \\(x=1\\) 对称}}\n" +
		"正文第一段\\\\第二段\n" +
		"\\end{problem}\n"

	hits := scanLinebreaks("sample.tex", input)
	if len(hits) != 2 {
		t.Fatalf("scanLinebreaks hit count = %d, want 2: %#v", len(hits), hits)
	}
	if hits[0].Category != "shortstack_linebreak" || hits[0].Line != 3 {
		t.Fatalf("first hit = %#v, want shortstack on line 3", hits[0])
	}
	if hits[1].Category != "manual_linebreak" || hits[1].Line != 4 {
		t.Fatalf("second hit = %#v, want manual linebreak on line 4", hits[1])
	}
}

func TestScanLinebreaksSkipsStructuredMathAndTables(t *testing.T) {
	input := "\\begin{tabular}{cc}\n1 & 2 \\\\\n\\end{tabular}\n" +
		"\\(\\begin{cases}1, & x>0,\\\\0, & x\\leq 0.\\end{cases}\\)\n"
	hits := scanLinebreaks("sample.tex", input)
	if len(hits) != 0 {
		t.Fatalf("structured linebreaks should be skipped, got %#v", hits)
	}
}

func TestRewriteShortstackLinebreaks(t *testing.T) {
	input := "{\\shortstack{\\(f(x)\\) 的图象\\\\关于直线 \\(x=\\dfrac{\\pi}{2}\\) 对称}}"
	got, changed := rewriteShortstackLinebreaks(input)
	want := "{\\(f(x)\\) 的图象关于直线 \\(x=\\dfrac{\\pi}{2}\\) 对称}"
	if !changed {
		t.Fatal("rewriteShortstackLinebreaks changed = false, want true")
	}
	if got != want {
		t.Fatalf("rewriteShortstackLinebreaks = %q, want %q", got, want)
	}
}

func TestRewriteShortstackOptionalAlignment(t *testing.T) {
	input := "\\shortstack[c]{A\\\\[2pt]B}"
	got, changed := rewriteShortstackLinebreaks(input)
	if !changed {
		t.Fatal("rewriteShortstackLinebreaks changed = false, want true")
	}
	if got != "A B" {
		t.Fatalf("rewriteShortstackLinebreaks optional = %q, want %q", got, "A B")
	}
}

func TestRewriteShortstackGluesChinese(t *testing.T) {
	input := "\\shortstack{被读\\\\机号}"
	got, changed := rewriteShortstackLinebreaks(input)
	if !changed {
		t.Fatal("rewriteShortstackLinebreaks changed = false, want true")
	}
	if got != "被读机号" {
		t.Fatalf("rewriteShortstackLinebreaks Chinese = %q, want %q", got, "被读机号")
	}
}

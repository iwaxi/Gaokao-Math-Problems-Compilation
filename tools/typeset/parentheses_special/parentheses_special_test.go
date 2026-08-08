package main

import (
	"strings"
	"testing"
)

func TestParenthesesSpecialClassifiesRequiredCases(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		wantText      int
		wantCondition int
		wantUnknown   int
		wantPending   int
		wantOutput    string
	}{
		{
			name:        "ordinary visible text parentheses become fullwidth",
			input:       "函数在区间内(其中端点除外).\n",
			wantText:    2,
			wantPending: 1,
			wantOutput:  "函数在区间内（其中端点除外）.\n",
		},
		{
			name:        "numeric mathematical object enters one math span",
			input:       "点的坐标为 (1,2).\n",
			wantText:    2,
			wantPending: 1,
			wantOutput:  "点的坐标为 \\((1,2)\\).\n",
		},
		{
			name:        "half-open numeric interval enters one math span",
			input:       "区间为 [1,2).\n",
			wantText:    1,
			wantPending: 1,
			wantOutput:  "区间为 \\([1,2)\\).\n",
		},
		{
			name:        "other half-open numeric interval enters one math span",
			input:       "区间为 (1,2].\n",
			wantText:    1,
			wantPending: 1,
			wantOutput:  "区间为 \\((1,2]\\).\n",
		},
		{
			name:        "text parentheses around inline condition stay outside math",
			input:       "函数递增(\\(x>0\\)).\n",
			wantText:    2,
			wantPending: 1,
			wantOutput:  "函数递增（\\(x>0\\)）.\n",
		},
		{
			name:          "trailing condition is split from main inline formula",
			input:         "有 \\(f(x)=x^2 \\quad (x>0)\\).\n",
			wantCondition: 1,
			wantPending:   1,
			wantOutput:    "有 \\(f(x)=x^2\\)（\\(x>0\\)）.\n",
		},
		{
			name:       "already independent condition is unchanged",
			input:      "有 \\(f(x)=x^2\\)（\\(x>0\\)）.\n",
			wantOutput: "有 \\(f(x)=x^2\\)（\\(x>0\\)）.\n",
		},
		{
			name:          "standalone condition parentheses must be outside math",
			input:         "条件为 \\((x>0)\\).\n",
			wantCondition: 1,
			wantPending:   1,
			wantOutput:    "条件为 （\\(x>0\\)）.\n",
		},
		{
			name:       "parenthesized parametric equations remain one math object",
			input:      "参数方程为 \\((x=2\\cos\\theta,\\ y=4\\sin\\theta)\\).\n",
			wantOutput: "参数方程为 \\((x=2\\cos\\theta,\\ y=4\\sin\\theta)\\).\n",
		},
		{
			name:        "ambiguous visible pair is never guessed",
			input:       "采用记号 (i).\n",
			wantText:    2,
			wantUnknown: 2,
			wantOutput:  "采用记号 (i).\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			analysis := analyzeSource("content/2099/example.tex", tt.input)
			if got := analysis.summary.textHalfwidthParenOutsideMath; got != tt.wantText {
				t.Fatalf("text_halfwidth_paren_outside_math=%d, want %d", got, tt.wantText)
			}
			if got := analysis.summary.conditionParenNotIndependent; got != tt.wantCondition {
				t.Fatalf("condition_paren_not_independent=%d, want %d", got, tt.wantCondition)
			}
			if got := analysis.summary.unclassifiedParenthesis; got != tt.wantUnknown {
				t.Fatalf("unclassified_parenthesis=%d, want %d", got, tt.wantUnknown)
			}
			if got := len(analysis.edits); got != tt.wantPending {
				t.Fatalf("pending edits=%d, want %d", got, tt.wantPending)
			}
			got, err := applyEdits(tt.input, analysis.edits)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.wantOutput {
				t.Fatalf("rewrite=%q, want %q", got, tt.wantOutput)
			}
		})
	}
}

func TestParenthesesSpecialProtectsNonVisibleSourceRegions(t *testing.T) {
	input := strings.Join([]string{
		`\bitmapfigure[width=0.4\linewidth]{img/foo(bar).png}`,
		`\href{https://example.com/a(b)}{链接(说明)}`,
		`\verb|(literal)| 与正文(说明).`,
		`% 注释 (comment)`,
		`\begin{verbatim}`,
		`verbatim (literal)`,
		`\end{verbatim}`,
		"",
	}, "\n")

	analysis := analyzeSource("content/2099/example.tex", input)
	if got := analysis.summary.textHalfwidthParenOutsideMath; got != 4 {
		t.Fatalf("visible text parentheses=%d, want 4", got)
	}
	if got := analysis.summary.unclassifiedParenthesis; got != 0 {
		t.Fatalf("unclassified_parenthesis=%d, want 0", got)
	}
	if analysis.summary.protectedCommandArgument < 2 || analysis.summary.protectedComment != 2 || analysis.summary.protectedVerbatim < 4 {
		t.Fatalf("protected counts incomplete: %#v", analysis.summary)
	}
	got, err := applyEdits(input, analysis.edits)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(input, `链接(说明)`, `链接（说明）`, 1)
	want = strings.Replace(want, `正文(说明)`, `正文（说明）`, 1)
	if got != want {
		t.Fatalf("protected rewrite changed the wrong regions:\n%s\nwant:\n%s", got, want)
	}
}

func TestParenthesesSpecialMathProtectionAndConditionDetection(t *testing.T) {
	input := strings.Join([]string{
		`普通函数 \(f(x)=(x+1)^2\) 不应把数学括号当正文。`,
		`尾注 \(g(x)=x (x\in\R)\) 必须拆分。`,
		`单独条件 \((x>0)\) 仍须把外层括号移出数学环境。`,
		`展示式 \[h(x)=x (x>0)\] 需人工拆分。`,
		"",
	}, "\n")

	analysis := analyzeSource("content/2099/example.tex", input)
	if got := analysis.summary.textHalfwidthParenOutsideMath; got != 0 {
		t.Fatalf("text_halfwidth_paren_outside_math=%d, want 0", got)
	}
	if got := analysis.summary.conditionParenNotIndependent; got != 3 {
		t.Fatalf("condition_paren_not_independent=%d, want 3", got)
	}
	if got := len(analysis.edits); got != 2 {
		t.Fatalf("safe inline edits=%d, want 2; display condition must remain for review", got)
	}
	if analysis.summary.protectedMath == 0 {
		t.Fatal("ordinary mathematical parentheses were not classified as protected math")
	}
}

func TestParenthesesSpecialRewriteIsIdempotent(t *testing.T) {
	input := "函数(说明)过点 (1,2)，且 \\(f(x)=x (x>0)\\).\n"
	first := analyzeSource("content/2099/example.tex", input)
	rewritten, err := applyEdits(input, first.edits)
	if err != nil {
		t.Fatal(err)
	}
	second := analyzeSource("content/2099/example.tex", rewritten)
	if len(second.edits) != 0 {
		t.Fatalf("second dry-run has %d pending edits: %#v", len(second.edits), second.edits)
	}
	again, err := applyEdits(rewritten, second.edits)
	if err != nil {
		t.Fatal(err)
	}
	if again != rewritten {
		t.Fatalf("rewrite is not idempotent: first=%q second=%q", rewritten, again)
	}
}

func TestParenthesesSpecialScansVisibleCommandTextButProtectsLayoutArguments(t *testing.T) {
	input := strings.Join([]string{
		`\section{标题(试用)}`,
		`\caption{图(示意)}`,
		`\item[(1)] 小问。`,
		`\includegraphics[trim={(1 2 3 4)}]{img/a(b).png}`,
		"",
	}, "\n")

	analysis := analyzeSource("content/2099/example.tex", input)
	if got := analysis.summary.textHalfwidthParenOutsideMath; got != 6 {
		t.Fatalf("visible command text parentheses=%d, want 6", got)
	}
	if got := analysis.summary.unclassifiedParenthesis; got != 2 {
		t.Fatalf("only the numeric item label should require review: got %d", got)
	}
	if analysis.summary.protectedCommandArgument < 4 {
		t.Fatalf("layout/path parentheses were not protected: %#v", analysis.summary)
	}
	got, err := applyEdits(input, analysis.edits)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `\section{标题（试用）}`) || !strings.Contains(got, `\caption{图（示意）}`) {
		t.Fatalf("visible title/caption text was not rewritten: %s", got)
	}
	if !strings.Contains(got, `\item[(1)]`) || !strings.Contains(got, `{img/a(b).png}`) {
		t.Fatalf("ambiguous label or protected path was changed: %s", got)
	}
}

func TestParenthesesSpecialFindsLeftRightTrailingCondition(t *testing.T) {
	input := `有 \(f(x)=x\quad\left(x>0\right)\).`
	analysis := analyzeSource("content/2099/example.tex", input)
	if got := analysis.summary.conditionParenNotIndependent; got != 1 {
		t.Fatalf("condition_paren_not_independent=%d, want 1", got)
	}
	if len(analysis.edits) != 0 {
		t.Fatalf("left/right condition must be reported for review, not mechanically rewritten: %#v", analysis.edits)
	}
}

func TestSourcePositionCountsUnicodeColumns(t *testing.T) {
	src := "甲乙(说明)\n"
	line, column := sourcePosition(src, lineStarts(src), strings.IndexByte(src, '('))
	if line != 1 || column != 3 {
		t.Fatalf("position=(%d,%d), want (1,3)", line, column)
	}
}

func TestParenthesesSpecialTreatsControlledDisplayArgumentsAsMath(t *testing.T) {
	input := strings.Join([]string{
		`\examdisplaymath{f(x)=(x+1)^2}`,
		`\examdisplaychain{|\sin(k+1)\theta|=(k+1)|\sin\theta|}`,
		`\examdisplayarray{}{c|cc}{x & (-\infty,-1) & (1,+\infty) \\}{}`,
		`\examdisplaymath{g(x)=x\quad(x>0)}`,
		"",
	}, "\n")
	analysis := analyzeSource("content/2099/example.tex", input)
	if got := analysis.summary.textHalfwidthParenOutsideMath; got != 0 {
		t.Fatalf("controlled display parentheses leaked into text count: %d", got)
	}
	if got := analysis.summary.conditionParenNotIndependent; got != 1 {
		t.Fatalf("display condition count=%d, want 1", got)
	}
	if len(analysis.edits) != 0 {
		t.Fatalf("display math must be read-only for mechanical rewriting: %#v", analysis.edits)
	}
}

func TestFilterCandidateWorklistPreservesOrderAndHeader(t *testing.T) {
	input := strings.Join([]string{
		"year\torder\tcontent_path\tsource_pdf\ttitle",
		"2000\t10_a\tcontent/2000/a.tex\tsource/2000/a.pdf\tA",
		"2001\t10_b\tcontent/2001/b.tex\tsource/2001/b.pdf\tB",
		"2002\t10_c\tcontent/2002/c.tex\tsource/2002/c.pdf\tC",
		"",
	}, "\n")
	candidates := map[string]bool{
		"content/2000/a.tex": true,
		"content/2002/c.tex": true,
	}
	want := strings.Join([]string{
		"year\torder\tcontent_path\tsource_pdf\ttitle",
		"2000\t10_a\tcontent/2000/a.tex\tsource/2000/a.pdf\tA",
		"2002\t10_c\tcontent/2002/c.tex\tsource/2002/c.pdf\tC",
		"",
	}, "\n")
	got, count, err := filterCandidateWorklist(input, candidates)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || got != want {
		t.Fatalf("filtered count=%d output=%q, want count=2 output=%q", count, got, want)
	}
}

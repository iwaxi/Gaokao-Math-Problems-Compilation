package main

import "testing"

func TestRomanLabelTokenOnlySkipsLabelContext(t *testing.T) {
	tests := []struct {
		name  string
		prior string
		after string
		token string
		want  bool
	}{
		{
			name:  "lower roman paren label",
			prior: "（",
			after: "）",
			token: "i",
			want:  false,
		},
		{
			name:  "lower roman raw label",
			prior: " ",
			after: ") 求值",
			token: "ii",
			want:  false,
		},
		{
			name:  "imaginary unit text",
			prior: "(",
			after: " 是虚数单位)",
			token: "i",
			want:  true,
		},
		{
			name:  "axis variable",
			prior: "在 ",
			after: " 轴上方",
			token: "x",
			want:  true,
		},
		{
			name:  "line equation variable",
			prior: "直线 y = ",
			after: " 上",
			token: "x",
			want:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := canRewriteLatin(tt.prior, tt.after, tt.token)
			if got != tt.want {
				t.Fatalf("canRewriteLatin(%q, %q, %q) = %v, want %v", tt.prior, tt.after, tt.token, got, tt.want)
			}
		})
	}
}

func TestRewriteLineOutsideMathSkipsDollarMath(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("点 P 与 $Q$ 和 T", &mode, false, true)
	want := "点 \\(P\\) 与 $Q$ 和 \\(T\\)"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath dollar = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after inline dollar = %v, want %v", mode, mathNone)
	}
}

func TestRewriteLineOutsideMathSkipsParenMath(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("点 P 与 \\(Q\\) 和 T", &mode, false, true)
	want := "点 \\(P\\) 与 \\(Q\\) 和 \\(T\\)"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath paren math = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after paren math = %v, want %v", mode, mathNone)
	}
}

func TestRewriteLineOutsideMathHandlesHyphenatedGeometryNames(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("已知斜三棱柱 ABC-A_1B_1C_1 的侧面 A_1AC_1 与底面 ABC 垂直，点 C 到侧面 A_1ABB_1 的距离.", &mode, false, true)
	want := "已知斜三棱柱 \\(ABC\\)-\\(A_1B_1C_1\\) 的侧面 \\(A_1AC_1\\) 与底面 \\(ABC\\) 垂直，点 \\(C\\) 到侧面 \\(A_1ABB_1\\) 的距离."
	if got != want {
		t.Fatalf("rewriteLineOutsideMath hyphenated geometry = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after hyphenated geometry = %v, want %v", mode, mathNone)
	}
}

func TestRewriteLineOutsideMathHandlesVariableEquals(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("若函数取得最小值为 1，则 a = \\fillinblank{}.", &mode, false, true)
	want := "若函数取得最小值为 1，则 \\(a=\\)\\fillinblank{}."
	if got != want {
		t.Fatalf("rewriteLineOutsideMath variable equals = %q, want %q", got, want)
	}
}

func TestRewriteLineOutsideMathHandlesAxisLiterals(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "spaced axis",
			line: "点在 x 轴上",
			want: "点在 \\(x\\) 轴上",
		},
		{
			name: "compact axis",
			line: "点在 x轴上",
			want: "点在 \\(x\\)轴上",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode := mathNone
			got := rewriteLineOutsideMath(tt.line, &mode, false, true)
			if got != tt.want {
				t.Fatalf("rewriteLineOutsideMath axis literal = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLineOutsideMathKeepsSignedLowercaseProtection(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("设 x-y 为正数", &mode, false, true)
	want := "设 x-y 为正数"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath signed lowercase = %q, want %q", got, want)
	}
}

func TestRewriteLineOutsideMathDoesNotRewriteCircledConditionLabels(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("有下列命题 ① 正确；② 错误.", &mode, true, false)
	want := "有下列命题 ① 正确；② 错误."
	if got != want {
		t.Fatalf("rewriteLineOutsideMath circled condition labels = %q, want %q", got, want)
	}
}

func TestRewriteLineOutsideMathSkipsMultilineBracketMath(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("点 P 与 \\[Q", &mode, false, true)
	want := "点 \\(P\\) 与 \\[Q"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath opening bracket math = %q, want %q", got, want)
	}
	if mode != mathDisplayBracket {
		t.Fatalf("mode after opening bracket math = %v, want %v", mode, mathDisplayBracket)
	}

	got = rewriteLineOutsideMath("R\\] 和点 T", &mode, false, true)
	want = "R\\] 和点 \\(T\\)"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath closing bracket math = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after closing bracket math = %v, want %v", mode, mathNone)
	}
}

func TestRewriteLineOutsideMathSkipsMultilineEnvMath(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("点 P 与 \\begin{align}Q", &mode, false, true)
	want := "点 \\(P\\) 与 \\begin{align}Q"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath opening env math = %q, want %q", got, want)
	}
	if mode != mathEnv {
		t.Fatalf("mode after opening env math = %v, want %v", mode, mathEnv)
	}

	got = rewriteLineOutsideMath("R\\end{align} 和点 T", &mode, false, true)
	want = "R\\end{align} 和点 \\(T\\)"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath closing env math = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after closing env math = %v, want %v", mode, mathNone)
	}
}

func TestRewriteLineOutsideMathSkipsMultilineDoubleDollarMath(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath("点 P 与 $$Q", &mode, false, true)
	want := "点 \\(P\\) 与 $$Q"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath opening double dollar = %q, want %q", got, want)
	}
	if mode != mathDoubleDollar {
		t.Fatalf("mode after opening double dollar = %v, want %v", mode, mathDoubleDollar)
	}

	got = rewriteLineOutsideMath("R$$ 和点 T", &mode, false, true)
	want = "R$$ 和点 \\(T\\)"
	if got != want {
		t.Fatalf("rewriteLineOutsideMath closing double dollar = %q, want %q", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after closing double dollar = %v, want %v", mode, mathNone)
	}
}

func TestRewriteOldTrigSymbols(t *testing.T) {
	tests := []struct {
		line string
		want string
	}{
		{`\operatorname{tg}x+\operatorname{ctgx}`, `\tan x+\cot x`},
		{`\mathrm{ctg}A+\text{arctg}x`, `\cot A+\arctan x`},
		{`tgA+ctgB+arctg x`, `\tan A+\cot B+\arctan x`},
		{`igA+cigB+arcig x`, `\tan A+\cot B+\arctan x`},
		{`\tanh u+\coth v`, `\tanh u+\coth v`},
	}
	for _, tt := range tests {
		got := rewriteOldTrigSymbols(tt.line)
		if got != tt.want {
			t.Fatalf("rewriteOldTrigSymbols(%q) = %q, want %q", tt.line, got, tt.want)
		}
	}
}

func TestRewriteUnderlineFillBlanks(t *testing.T) {
	got := rewriteUnderlineFillBlanks(`答案是 \underline{\qquad}，长度为 \underline{\hspace{2cm}}.`)
	want := `答案是 \fillinblank{}，长度为 \fillinblank{}.`
	if got != want {
		t.Fatalf("rewriteUnderlineFillBlanks = %q, want %q", got, want)
	}
}

func TestRewriteTextCommaOutsideMath(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	got := rewriteLineOutsideMath(`已知 \(z\) 为复数, 则 \(z+\overline{z}>2\).`, &mode, false, false)
	want := `已知 \(z\) 为复数，则 \(z+\overline{z}>2\).`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath comma = %q, want %q", got, want)
	}
}

func TestRewriteTextCommaKeepsMathComma(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	got := rewriteLineOutsideMath(`点 \(A(1,2)\), \(B(3,4)\) 在直线上.`, &mode, false, false)
	want := `点 \(A(1,2)\)，\(B(3,4)\) 在直线上.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath math comma = %q, want %q", got, want)
	}
}

func TestRewriteTextCommaBeforeNextMathSegment(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	got := rewriteLineOutsideMath(`当 \(\theta\) 在第一象限时, \(\sin\theta>0\).`, &mode, false, false)
	want := `当 \(\theta\) 在第一象限时，\(\sin\theta>0\).`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath comma before math = %q, want %q", got, want)
	}
}

func TestRewriteTextCommaSkipsLatexOptionsAndPaths(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	tests := []string{
		`\begin{enumerate}[label=（\arabic*）,leftmargin=*]`,
		`\includegraphics[page=1,pagebox=mediabox]{source/普通高考/2000/2000全国新课程理(江西,山西,天津).pdf}`,
	}
	for _, line := range tests {
		mode := mathNone
		if got := rewriteLineOutsideMath(line, &mode, false, false); got != line {
			t.Fatalf("rewriteLineOutsideMath(%q) = %q, want unchanged", line, got)
		}
	}
}

func TestRewriteBareNegativeNumber(t *testing.T) {
	oldNegative := enableNegativeNumbers
	defer func() { enableNegativeNumbers = oldNegative }()
	enableNegativeNumbers = true

	mode := mathNone
	got := rewriteLineOutsideMath(`{-26}`, &mode, false, false)
	want := `{\(-26\)}`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath negative number = %q, want %q", got, want)
	}
}

func TestRewriteBareNegativeNumberSkipsMathAndExpressions(t *testing.T) {
	oldNegative := enableNegativeNumbers
	defer func() { enableNegativeNumbers = oldNegative }()
	enableNegativeNumbers = true

	mode := mathNone
	got := rewriteLineOutsideMath(`\(x=-26\)，2020-2021 年，\(A(-1,2)\).`, &mode, false, false)
	want := `\(x=-26\)，2020-2021 年，\(A(-1,2)\).`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath negative protections = %q, want %q", got, want)
	}
}

func TestRewriteBareNegativeNumberSkipsZihao(t *testing.T) {
	oldNegative := enableNegativeNumbers
	defer func() { enableNegativeNumbers = oldNegative }()
	enableNegativeNumbers = true

	mode := mathNone
	line := `\bfseries\zihao{-4}参考题`
	if got := rewriteLineOutsideMath(line, &mode, false, false); got != line {
		t.Fatalf("rewriteLineOutsideMath zihao = %q, want unchanged", got)
	}
}

func TestRewriteQuadrantFillPosition(t *testing.T) {
	oldQuadrant := enableQuadrantFill
	defer func() { enableQuadrantFill = oldQuadrant }()
	enableQuadrantFill = true

	mode := mathNone
	got := rewriteLineOutsideMath(`则角 \(\alpha\) 的终边在第 象限 \fillinblank{}.`, &mode, false, false)
	want := `则角 \(\alpha\) 的终边在第\fillinblank{}象限.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath quadrant fill = %q, want %q", got, want)
	}
}

func TestRewriteFileTreatsExamDisplayCasesAsMath(t *testing.T) {
	oldNegative := enableNegativeNumbers
	oldPunctuation := enablePunctuation
	defer func() {
		enableNegativeNumbers = oldNegative
		enablePunctuation = oldPunctuation
	}()
	enableNegativeNumbers = true
	enablePunctuation = true

	input := "\\begin{solution}\n" +
		"\\examdisplaycases{g(x)=}{\n" +
		"\\(-4\\)，& x<-\\frac{3}{2},\\\\\n" +
		"4x+2, & -\\frac{3}{2}\\le x<\\frac{1}{2},\\\\\n" +
		"}\n" +
		"已知 \\(z\\) 为复数, 则成立.\n" +
		"\\end{solution}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{solution}\n" +
		"\\examdisplaycases{g(x)=}{\n" +
		"-4, & x<-\\frac{3}{2},\\\\\n" +
		"4x+2, & -\\frac{3}{2}\\le x<\\frac{1}{2},\\\\\n" +
		"}\n" +
		"已知 \\(z\\) 为复数，则成立.\n" +
		"\\end{solution}\n"
	if got != want {
		t.Fatalf("rewriteFile examdisplay cleanup = %q, want %q", got, want)
	}
}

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

func TestRewriteNumberUnitSpacing(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{
			name: "text unit",
			line: `生产一件产品 \(A\) 需要甲材料 \(1.5\text{kg}\).`,
			want: `生产一件产品 \(A\) 需要甲材料 \(1.5\text{ kg}\).`,
		},
		{
			name: "math roman unit",
			line: `底面边长为 \(4\mathrm{cm}\).`,
			want: `底面边长为 \(4 \mathrm{~cm}\).`,
		},
		{
			name: "already spaced text unit",
			line: `生产一件产品 \(A\) 需要甲材料 \(1.5\text{ kg}\).`,
			want: `生产一件产品 \(A\) 需要甲材料 \(1.5\text{ kg}\).`,
		},
		{
			name: "already spaced roman unit",
			line: `年收获量至少为 \(48 \mathrm{~kg}\).`,
			want: `年收获量至少为 \(48 \mathrm{~kg}\).`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rewriteNumberUnitSpacing(tt.line)
			if got != tt.want {
				t.Fatalf("rewriteNumberUnitSpacing = %q, want %q", got, tt.want)
			}
		})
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

func TestRewriteLineOutsideMathPreservesInvalidBytes(t *testing.T) {
	mode := mathNone
	input := "至少" + string([]byte{0xff}) + `\fillinblank{}`
	got := rewriteLineOutsideMath(input, &mode, false, false)
	if got != input {
		t.Fatalf("rewriteLineOutsideMath invalid bytes = %q, want %q", got, input)
	}
}

func TestRewriteFileSkipsBareNegativeNumbersInTikz(t *testing.T) {
	input := "\\begin{problem}\n" +
		"\\begin{tikzpicture}\n" +
		"\\draw (-0.12,0) -- (0.12,0);\n" +
		"\\end{tikzpicture}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got != input {
		t.Fatalf("rewriteFile tikz negative changed = %q, want unchanged", got)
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

func TestRewriteFillBlankSpacing(t *testing.T) {
	got := rewriteFillBlankSpacing(`离心率为 \fillinblank{}，且 \(a= \fillinblank{}\)，结果为\hfill\fillinblank{}.`)
	want := `离心率为\fillinblank{}，且 \(a=\fillinblank{}\)，结果为\fillinblank{}.`
	if got != want {
		t.Fatalf("rewriteFillBlankSpacing = %q, want %q", got, want)
	}
}

func TestRewriteFileAddsMissingFillBlankInFillblankSection(t *testing.T) {
	input := "\\section{填空题}\n\n" +
		"\\begin{problem}\n" +
		"若 \\(a>0\\)，则 \\(a\\) 的值是\n\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"如图，若体积为 \\(120\\)，则三棱锥的体积是\n\n" +
		"\\bitmapfigure[max width=0.42\\linewidth]{img/sample.png}\n\n" +
		"\\end{problem}\n\n" +
		"\\section{解答题}\n\n" +
		"\\begin{problem}\n" +
		"求 \\(a\\) 的值.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\section{填空题}\n\n" +
		"\\begin{problem}\n" +
		"若 \\(a>0\\)，则 \\(a\\) 的值是\\fillinblank{}\n\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"如图，若体积为 \\(120\\)，则三棱锥的体积是\\fillinblank{}\n\n" +
		"\\bitmapfigure[max width=0.42\\linewidth]{img/sample.png}\n\n" +
		"\\end{problem}\n\n" +
		"\\section{解答题}\n\n" +
		"\\begin{problem}\n" +
		"求 \\(a\\) 的值.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile missing fillblank = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsStandaloneCircledSubquestions(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干.\n\n" +
		"\\circled{1}当 \\(x=10\\) 时，求值\\fillinblank{}；\n\n" +
		"\\circled{2}求最大值\\fillinblank{}.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干.\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 当 \\(x=10\\) 时，求值\\fillinblank{}；\n" +
		"\\item 求最大值\\fillinblank{}.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile standalone circled subquestions = %q, want %q", got, want)
	}
}

func TestRewriteFileSeparatesTopLevelEnvironments(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干.\n" +
		"\\end{problem}\n" +
		"\\begin{solution}\n" +
		"解析.\n" +
		"\\end{solution}\n" +
		"\\begin{problem}\n" +
		"下一题.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干.\n" +
		"\\end{problem}\n\n" +
		"\\begin{solution}\n" +
		"解析.\n" +
		"\\end{solution}\n\n" +
		"\\begin{problem}\n" +
		"下一题.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile environment spacing = %q, want %q", got, want)
	}
}

func TestRewriteFileMovesSolutionFigureIntoFollowingSolution(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干.\n" +
		"\\end{problem}\n" +
		"\\begin{answer}\n" +
		"B\n" +
		"\\end{answer}\n\n" +
		"\\bitmapfigure[max width=3cm]{img/2099/sample/q9_solution_fig1.png}\n\n" +
		"\\begin{solution}\n" +
		"解析文字.\n" +
		"\\end{solution}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干.\n" +
		"\\end{problem}\n\n" +
		"\\begin{answer}\n" +
		"B\n" +
		"\\end{answer}\n\n" +
		"\\begin{solution}\n\n" +
		"\\bitmapfigure[max width=3cm]{img/2099/sample/q9_solution_fig1.png}\n\n" +
		"解析文字.\n" +
		"\\end{solution}\n"
	if got != want {
		t.Fatalf("rewriteFile solution figure placement = %q, want %q", got, want)
	}
}

func TestRewriteFileMovesSolutionFigureOutOfProblem(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干，取值范围是\n\n" +
		"\\bitmapfigure[max width=3cm]{img/2099/sample/q14_solution_fig1.png}\n\n" +
		"\\end{problem}\n\n" +
		"\\begin{answer}\n" +
		"\\(1<k<2\\)\n" +
		"\\end{answer}\n\n" +
		"\\begin{solution}\n" +
		"解析文字.\n" +
		"\\end{solution}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干，取值范围是\n\n" +
		"\\end{problem}\n\n" +
		"\\begin{answer}\n" +
		"\\(1<k<2\\)\n" +
		"\\end{answer}\n\n" +
		"\\begin{solution}\n\n" +
		"\\bitmapfigure[max width=3cm]{img/2099/sample/q14_solution_fig1.png}\n\n" +
		"解析文字.\n" +
		"\\end{solution}\n"
	if got != want {
		t.Fatalf("rewriteFile problem-contained solution figure = %q, want %q", got, want)
	}
}

func TestRewriteFileCollapsesProblemDisplayMath(t *testing.T) {
	input := "\\begin{problem}\n" +
		"设函数\n" +
		"\\[\n" +
		"f(x)=\\frac{x^2+(3a+1)x+c}{x+a},\\qquad a,c\\in\\R\n" +
		"\\]\n" +
		"\\begin{enumerate}\n" +
		"\\item 求值.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"设函数 \\(f(x)=\\frac{x^2+(3a+1)x+c}{x+a},\\qquad a,c\\in\\R\\)\n" +
		"\\begin{enumerate}\n" +
		"\\item 求值.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile problem display math = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsRawChoiceLines(t *testing.T) {
	input := "\\begin{problem}\n" +
		"则正确的是（\\quad）\n\n" +
		"A. 选项甲\n\n" +
		"B. 选项乙\n\n" +
		"C. 选项丙\n\n" +
		"D. 选项丁\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"则正确的是（\\quad）\n\n" +
		"\\choices\n" +
		"    {选项甲}\n" +
		"    {选项乙}\n" +
		"    {选项丙}\n" +
		"    {选项丁}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile raw choices = %q, want %q", got, want)
	}
}

func TestRewriteFileCleansManualChoiceLineBreaks(t *testing.T) {
	input := "\\begin{problem}\n" +
		"则正确的是（\\quad）\n\n" +
		"\\choices\n" +
		"    {有最大项，有最小项}\n" +
		"    {有最大项，无最小项}\n" +
		"    {无最大项，有最小项}\n" +
		"    {\\parbox[t]{3.2cm}{\\centering 无最大项，\\\\无最小项}}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"则正确的是（\\quad）\n\n" +
		"\\choices\n" +
		"    {有最大项，有最小项}\n" +
		"    {有最大项，无最小项}\n" +
		"    {无最大项，有最小项}\n" +
		"    {无最大项，无最小项}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile manual choice breaks = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsInlineMathCircledConditions(t *testing.T) {
	input := "\\begin{problem}\n" +
		"在条件 \\(\\circled{1}\\)\\(ac=\\sqrt{3}\\)，\\(\\circled{2}\\)\\(c\\sin A=3\\)，\\(\\circled{3}\\)\\(c=\\sqrt{3}b\\) 这三个条件中任选一个，补充在下面问题中.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"在条件\n" +
		"\\begin{circlelist}\n" +
		"\\item \\(ac=\\sqrt{3}\\)，\n" +
		"\\item \\(c\\sin A=3\\)，\n" +
		"\\item \\(c=\\sqrt{3}b\\)\n" +
		"\\end{circlelist}\n" +
		"这三个条件中任选一个，补充在下面问题中.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile inline math circled conditions = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsConditionEnumerateToCircleList(t *testing.T) {
	input := "\\begin{problem}\n" +
		"在\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item \\(ac=\\sqrt3\\)，\n" +
		"\\item \\(c\\sin A=3\\)，\n" +
		"\\item \\(c=\\sqrt3\\,b\\) 这三个条件中任选一个，补充在下面问题中.\n" +
		"\\end{enumerate}\n" +
		"问题：是否存在三角形？\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"在\n" +
		"\\begin{circlelist}\n" +
		"\\item \\(ac=\\sqrt3\\)\n" +
		"\\item \\(c\\sin A=3\\)\n" +
		"\\item \\(c=\\sqrt3\\,b\\)\n" +
		"\\end{circlelist}\n\n" +
		"这三个条件中任选一个，补充在下面问题中.\n" +
		"问题：是否存在三角形？\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition enumerate = %q, want %q", got, want)
	}
}

func TestRewriteFileSplitsPropertyListFromSubquestions(t *testing.T) {
	input := "\\begin{problem}\n" +
		"已知数列. 给出两个性质：\n\n" +
		"\\begin{enumerate}\n" +
		"\\item 性质甲；\n\n" +
		"\\item 性质乙.\n\n" +
		"\\item 若条件一，说明理由；\n" +
		"\\item 若条件二，说明理由.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"已知数列. 给出两个性质：\n\n" +
		"\\begin{circlelist}\n" +
		"\\item 性质甲；\n" +
		"\\item 性质乙.\n" +
		"\\end{circlelist}\n\n" +
		"\\begin{enumerate}\n" +
		"\\item 若条件一，说明理由；\n" +
		"\\item 若条件二，说明理由.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile property list = %q, want %q", got, want)
	}
}

func TestRewriteFileNormalizesRomanEnumerateList(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干：\n\n" +
		"\\begin{enumerate}[label={（\\roman*）},itemsep=0.2em]\n" +
		"\\item 第一问；\n" +
		"\\item 第二问.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干：\n\n" +
		"\\begin{enumerate}\n" +
		"\\item 第一问；\n" +
		"\\item 第二问.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile roman enumerate = %q, want %q", got, want)
	}
}

func TestRewriteFileRemovesExamOrganizationLines(t *testing.T) {
	input := "\\section{解答题}\n\n" +
		"\\section{选作题}\n" +
		"\\noindent\\textbf{【选修 4-4：坐标系与参数方程】}\n" +
		"\\begin{problem}\n题干.\n\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\section{解答题}\n\n" +
		"\\begin{problem}\n题干.\n\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile exam organization = %q, want %q", got, want)
	}
}

func TestRewriteFileRemovesManualEnumerateItemLabels(t *testing.T) {
	input := "\\begin{problem}\n" +
		"题干：\n" +
		"\\begin{enumerate}\n" +
		"\\item[(1)] 求逆矩阵；\n" +
		"\\item[(2)] 求点坐标.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"题干：\n" +
		"\\begin{enumerate}\n" +
		"\\item 求逆矩阵；\n" +
		"\\item 求点坐标.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile manual item labels = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsOptionalBracketLabels(t *testing.T) {
	input := "\\begin{problem}\n" +
		"三选一. 【A】求第一问. 【B】求第二问.\n\n" +
		"【\\(\\mathrm{C}\\)】求第三问.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"求第一问.\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"求第二问.\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"求第三问.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile optional labels = %q, want %q", got, want)
	}
}

func TestRewriteFileConvertsOptionListToProblems(t *testing.T) {
	input := "\\begin{problem}\n" +
		"\\begin{optionlist}\n" +
		"\\item[\\textbf{A.}] 第一问.\n\n" +
		"\\textbf{\n" +
		"\\item[\\textbf{B.}] }第二问.\n" +
		"\\end{optionlist}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"第一问.\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"第二问.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile optionlist = %q, want %q", got, want)
	}
}

func TestRewriteFillBlankChoiceParenthesesAfterEquals(t *testing.T) {
	input := "\\begin{problem}\n" +
		"当最小时，\\(BD=\\)（\\quad）.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"当最小时，\\(BD=\\)\\fillinblank{}。\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile fill blank parentheses = %q, want %q", got, want)
	}
}

func TestRewriteFileKeepsChoiceParenthesesInChoiceProblem(t *testing.T) {
	input := "\\begin{problem}\n" +
		"若 \\(\\sin x=\\)（\\quad）\n\n" +
		"\\choices\n" +
		"    {甲}\n" +
		"    {乙}\n" +
		"    {丙}\n" +
		"    {丁}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got != input {
		t.Fatalf("rewriteFile choice parentheses changed = %q, want unchanged", got)
	}
}

func TestRewriteFileEnlargesTinyConditionFigure(t *testing.T) {
	input := "\\begin{problem}\n" +
		"如图，求证.\n\n" +
		"\\bitmapinclude[max width=3.5cm,max totalheight=4.8cm]{img/2099/sample/q18_fig1.png}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"如图，求证.\n\n" +
		"\\bitmapinclude[max width=6.0cm,max totalheight=4.8cm]{img/2099/sample/q18_fig1.png}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile tiny condition figure = %q, want %q", got, want)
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

func TestRewriteTextColonAndSemicolonOutsideMath(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	got := rewriteLineOutsideMath(`求: 证明结论; 并求 \(A:B\).`, &mode, false, false)
	want := `求：证明结论；并求 \(A:B\).`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath punct = %q, want %q", got, want)
	}
}

func TestRewriteChineseFullStopOutsideMath(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	got := rewriteLineOutsideMath(`因此答案为 \(2\)。且 \(\text{当 }x>0。\) 不改数学内句号。`, &mode, false, false)
	want := `因此答案为 \(2\).且 \(\text{当 }x>0。\) 不改数学内句号.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath Chinese full stop = %q, want %q", got, want)
	}
}

func TestRewriteChineseFullStopsOnly(t *testing.T) {
	input := "因此成立。且逗号, 不应在窄模式改变。\n" +
		"数学内 \\(\\text{当 }x>0。\\) 不动。\n"
	got := rewriteChineseFullStops(input)
	want := "因此成立.且逗号, 不应在窄模式改变.\n" +
		"数学内 \\(\\text{当 }x>0.\\) 不动.\n"
	if got != want {
		t.Fatalf("rewriteChineseFullStops = %q, want %q", got, want)
	}
}

func TestRewriteTextColonKeepsClockTime(t *testing.T) {
	oldPunctuation := enablePunctuation
	defer func() { enablePunctuation = oldPunctuation }()
	enablePunctuation = true

	mode := mathNone
	line := `该物体在 10:00 到 14:00 之间温度最高.`
	if got := rewriteLineOutsideMath(line, &mode, false, false); got != line {
		t.Fatalf("rewriteLineOutsideMath clock time = %q, want unchanged", got)
	}
}

func TestRewriteInlineSubquestionsInProblemStem(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"已知函数 \\(f(x)\\). 求: (1) 证明单调性; (2) 求零点.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"已知函数 \\(f(x)\\). 求：\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 证明单调性；\n" +
		"\\item 求零点.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile inline subquestions = %q, want %q", got, want)
	}
}

func TestRewriteInlineSubquestionsIgnoresLaterReferences(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"已知函数. (1) 当 \\(a=1\\) 时求值；(2) 若恒成立求范围；(3) 在 (2) 的条件下求最值.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"已知函数.\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 当 \\(a=1\\) 时求值；\n" +
		"\\item 若恒成立求范围；\n" +
		"\\item 在 （2） 的条件下求最值.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile inline subquestions with references = %q, want %q", got, want)
	}
}

func TestRewriteInlineSubquestionsWithConditionCues(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"设数列. （1）如果 \\(c \\neq 0\\)，求证结论；（2）如果 \\(c = 0\\)，求常数值.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"设数列.\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 如果 \\(c \\neq 0\\)，求证结论；\n" +
		"\\item 如果 \\(c = 0\\)，求常数值.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition cue subquestions = %q, want %q", got, want)
	}
}

func TestRewriteInlineSubquestionsWithColonIntro(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"求该市的任 4 位申请人中： （1） 没有人申请 A 片区房源的概率；（2） 每个片区的房源都有人申请的概率.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"求该市的任 4 位申请人中：\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 没有人申请 A 片区房源的概率；\n" +
		"\\item 每个片区的房源都有人申请的概率.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile colon intro subquestions = %q, want %q", got, want)
	}
}

func TestRewriteInlineSubquestionsWithMathBeforeMarkers(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"设函数 \\( f(x) = ax^2 + bx + c (a \\neq 0) \\)，曲线 \\( y = f(x) \\) 通过点 (0, 2a + 3)，且在点 (\\(-1\\)，f(\\(-1\\))) 处的切线垂直于 \\( y \\) 轴. （1） 用 a 分别表示 b 和 c；（2） 当 \\(bc\\) 取得最小值时，求函数 \\(g(x) = -f(x)e^{-x}\\) 的单调区间.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got == input {
		line := "设函数 \\( f(x) = ax^2 + bx + c (a \\neq 0) \\)，曲线 \\( y = f(x) \\) 通过点 (0, 2a + 3)，且在点 (\\(-1\\)，f(\\(-1\\))) 处的切线垂直于 \\( y \\) 轴. （1） 用 a 分别表示 b 和 c；（2） 当 \\(bc\\) 取得最小值时，求函数 \\(g(x) = -f(x)e^{-x}\\) 的单调区间."
		markers := leadingSequentialMarkers(collectOrderedMarkersOutsideMath(line))
		t.Fatalf("rewriteFile math-before-marker subquestions stayed unchanged; markers=%#v cue=%v", markers, hasSubquestionCue(line, markers))
	}
}

func TestRewriteInlineSubquestionsIgnoresZeroParentheses(t *testing.T) {
	line := `曲线在点(0, f(0))处有切线. （1）求参数；（2）讨论单调性.`
	markers := leadingSequentialMarkers(collectOrderedMarkersOutsideMath(line))
	if !hasSequentialMarkers(markers) || markers[0].num != 1 {
		t.Fatalf("markers after zero parentheses = %#v, want sequence from 1", markers)
	}
}

func TestRewriteInlineSubquestionsWithFillBlanks(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"则（1）\\(P(A)=\\)\\fillinblank{}；（2）\\(P(B|A)=\\)\\fillinblank{}.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"则\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item \\(P(A)=\\)\\fillinblank{}；\n" +
		"\\item \\(P(B|A)=\\)\\fillinblank{}.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile fillblank subquestions = %q, want %q", got, want)
	}
}

func TestRewriteStandaloneSubquestionBlockInProblemStem(t *testing.T) {
	oldLabels := enableLabels
	defer func() { enableLabels = oldLabels }()
	enableLabels = true

	input := "\\begin{problem}\n" +
		"计算：\n\n" +
		"（1）求 \\(a\\)；\n\n" +
		"（2）求 \\(b\\).\n\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"计算：\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 求 \\(a\\)；\n" +
		"\\item 求 \\(b\\).\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile standalone subquestions = %q, want %q", got, want)
	}
}

func TestRewriteStandaloneSubquestionBlockIgnoresReferences(t *testing.T) {
	oldLabels := enableLabels
	defer func() { enableLabels = oldLabels }()
	enableLabels = true

	input := "\\begin{problem}\n" +
		"已知函数.\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 求范围；\n" +
		"\\item 在（1）的条件下求最值.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got != input {
		t.Fatalf("rewriteFile reference in existing list = %q, want unchanged", got)
	}
}

func TestRewriteNestedStandaloneSubquestionBlock(t *testing.T) {
	oldLabels := enableLabels
	defer func() { enableLabels = oldLabels }()
	enableLabels = true

	input := "\\begin{problem}\n" +
		"\\begin{enumerate}\n" +
		"\\item 若公共点存在，\n\n" +
		"\\quad（1）当 \\(a=0\\) 时，求 \\(b\\)；\n\n" +
		"\\quad（2）证明结论.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"\\begin{enumerate}\n" +
		"\\item 若公共点存在，\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 当 \\(a=0\\) 时，求 \\(b\\)；\n" +
		"\\item 证明结论.\n" +
		"\\end{enumerate}\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile nested standalone subquestions = %q, want %q", got, want)
	}
}

func TestRewriteInlineConditionListInProblemStem(t *testing.T) {
	oldPunctuation := enablePunctuation
	oldLabels := enableLabels
	defer func() {
		enablePunctuation = oldPunctuation
		enableLabels = oldLabels
	}()
	enablePunctuation = true
	enableLabels = true

	input := "\\begin{problem}\n" +
		"给出下列命题: \\circled{1} 正确; \\circled{2} 错误. 则正确的是（\\quad）\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"给出下列命题：\n" +
		"\\begin{circlelist}\n" +
		"\\item 正确；\n" +
		"\\item 错误.\n" +
		"\\end{circlelist}\n" +
		"则正确的是（\\quad）\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile inline conditions = %q, want %q", got, want)
	}
}

func TestRewriteInlineConditionListKeepsChoiceEntry(t *testing.T) {
	input := "\\begin{problem}\n" +
		"\\choices\n" +
		"\\choiceentry{E}{\\circled{1}与\\circled{2}中至少有一个既不是奇函数也不是偶函数}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got != input {
		t.Fatalf("rewriteFile choiceentry condition markers = %q, want unchanged", got)
	}
}

func TestRewriteInlineConditionListSplitsTrailingQuestion(t *testing.T) {
	input := "\\begin{problem}\n" +
		"设圆满足：\\circled{1} 截弦长为 2；\\circled{2} 圆心到直线距离为 1. 求该圆的方程.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"设圆满足：\n" +
		"\\begin{circlelist}\n" +
		"\\item 截弦长为 2；\n" +
		"\\item 圆心到直线距离为 1.\n" +
		"\\end{circlelist}\n" +
		"求该圆的方程.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition trailing question = %q, want %q", got, want)
	}
}

func TestRewriteInlineConditionListRequiresListContext(t *testing.T) {
	input := "\\begin{problem}\n" +
		"现打算用编号为 \\circled{1}、\\circled{2}、\\circled{3} 的仓库存放产品，则方法数为（\\quad）\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	if got != input {
		t.Fatalf("rewriteFile circled identifiers = %q, want unchanged", got)
	}
}

func TestRewriteInlineConditionListSplitsAfterLastSentence(t *testing.T) {
	input := "\\begin{problem}\n" +
		"有三种盖法：\\circled{1} 单向；\\circled{2} 双向；\\circled{3} 四向。记面积分别为 \\(P_1\\)、\\(P_2\\)、\\(P_3\\)，则（\\quad）\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"有三种盖法：\n" +
		"\\begin{circlelist}\n" +
		"\\item 单向；\n" +
		"\\item 双向；\n" +
		"\\item 四向。\n" +
		"\\end{circlelist}\n" +
		"记面积分别为 \\(P_1\\)、\\(P_2\\)、\\(P_3\\)，则（\\quad）\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition final sentence = %q, want %q", got, want)
	}
}

func TestRewriteInlineConditionListSplitsCommaThen(t *testing.T) {
	input := "\\begin{problem}\n" +
		"如果函数满足：（1）条件甲；（2）条件乙，那么称它为好函数.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"如果函数满足：\n" +
		"\\begin{circlelist}\n" +
		"\\item 条件甲；\n" +
		"\\item 条件乙，\n" +
		"\\end{circlelist}\n" +
		"那么称它为好函数.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition comma then = %q, want %q", got, want)
	}
}

func TestRewriteExistingCircleListTrailingQuestion(t *testing.T) {
	input := "\\begin{problem}\n" +
		"条件如下：\n" +
		"\\begin{circlelist}\n" +
		"\\item 条件甲；\n" +
		"\\item 条件乙，那么称它为好函数.\n" +
		"\\end{circlelist}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"条件如下：\n" +
		"\\begin{circlelist}\n" +
		"\\item 条件甲；\n" +
		"\\item 条件乙，\n" +
		"\\end{circlelist}\n" +
		"那么称它为好函数.\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile existing circlelist trailing question = %q, want %q", got, want)
	}
}

func TestRewriteExistingCircleListTrailingJi(t *testing.T) {
	input := "\\begin{problem}\n" +
		"包括两部分：\n" +
		"\\begin{circlelist}\n" +
		"\\item 甲；\n" +
		"\\item 乙；记总量为 \\(y\\).\n" +
		"\\end{circlelist}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"包括两部分：\n" +
		"\\begin{circlelist}\n" +
		"\\item 甲；\n" +
		"\\item 乙；\n" +
		"\\end{circlelist}\n" +
		"记总量为 \\(y\\).\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile existing circlelist trailing ji = %q, want %q", got, want)
	}
}

func TestRewriteProblemConditionFigureAfterSubquestions(t *testing.T) {
	input := "\\begin{problem}\n" +
		"如图，在四棱柱中，求证.\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 证明结论；\n" +
		"\\item 求角度.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n" +
		"如图，在四棱柱中，求证.\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 证明结论；\n" +
		"\\item 求角度.\n" +
		"\\end{enumerate}\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile condition figure placement = %q, want %q", got, want)
	}
}

func TestRewriteLeadingFigureAfterProblemText(t *testing.T) {
	input := "\\begin{problem}\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n\n" +
		"如图所示，输出值为 \\fillinblank{}.\n" +
		"\\end{problem}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{problem}\n\n" +
		"如图所示，输出值为 \\fillinblank{}.\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n" +
		"\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile leading figure placement = %q, want %q", got, want)
	}
}

func TestRewriteProblemMacroConditionFigureAfterSubquestions(t *testing.T) {
	input := "\\problem\n" +
		"如图，填写表格.\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 填频率；\n" +
		"\\item 求概率.\n" +
		"\\end{enumerate}\n" +
		"\\problem\n" +
		"下一题.\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\problem\n" +
		"如图，填写表格.\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）},itemsep=0.2em]\n" +
		"\\item 填频率；\n" +
		"\\item 求概率.\n" +
		"\\end{enumerate}\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n" +
		"\\problem\n" +
		"下一题.\n"
	if got != want {
		t.Fatalf("rewriteFile problem macro figure placement = %q, want %q", got, want)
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

func TestRewriteInlineLimitUsesDisplaystyle(t *testing.T) {
	mode := mathNone
	got := rewriteLineOutsideMath(`计算 \(\lim_{n\to\infty}\dfrac{2n^2-3n+1}{n^2-4n+1}=\)\fillinblank{}.`, &mode, false, false)
	want := `计算 \(\displaystyle\lim_{n\to\infty}\dfrac{2n^2-3n+1}{n^2-4n+1}=\)\fillinblank{}.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath inline lim = %q, want %q", got, want)
	}

	mode = mathNone
	already := `若 \(\displaystyle\lim_{x\to1} f(x)=2\)，则成立.`
	if got := rewriteLineOutsideMath(already, &mode, false, false); got != already {
		t.Fatalf("rewriteLineOutsideMath displaystyle lim changed = %q, want unchanged", got)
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

func TestRewriteFileSplitsSolutionSubquestionParagraphs(t *testing.T) {
	input := "\\begin{solution}\n" +
		"（1）由题意得\n" +
		"\\(AF_1+AF_2=4\\)，所以周长为 \\(6\\).\n" +
		"（2）设 \\(P(x_0,0)\\)，继续计算.\n" +
		"当 \\(x_0=2\\) 时取等号，所以最小值为 \\(-4\\).（3）另设 \\(M(x_1,y_1)\\).\n" +
		"\\end{solution}\n"
	got, _ := rewriteFile("content/2099/sample.tex", input)
	want := "\\begin{solution}\n" +
		"（1）由题意得\n" +
		"\\(AF_1+AF_2=4\\)，所以周长为 \\(6\\).\n\n" +
		"（2）设 \\(P(x_0,0)\\)，继续计算.\n" +
		"当 \\(x_0=2\\) 时取等号，所以最小值为 \\(-4\\).\n\n" +
		"（3）另设 \\(M(x_1,y_1)\\).\n" +
		"\\end{solution}\n"
	if got != want {
		t.Fatalf("rewriteFile solution subquestion paragraphs = %q, want %q", got, want)
	}
}

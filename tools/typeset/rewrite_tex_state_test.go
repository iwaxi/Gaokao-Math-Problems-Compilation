package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRewriteProseASCIIStopSpacingBindsInlineMath(t *testing.T) {
	input := "求数列的前 n 项和 \\(T_n\\) .\n"
	want := "求数列的前 n 项和 \\(T_n\\).\n"
	got, changes := rewriteProseASCIIStopSpacing("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("rewriteProseASCIIStopSpacing = %q, want %q", got, want)
	}
	if len(changes) != 1 || changes[0].kind != "ascii_stop_spacing" {
		t.Fatalf("changes = %#v, want one ascii_stop_spacing change", changes)
	}
}

func TestRewriteStandaloneConnectorBeforeDisplayJoinsPriorParagraph(t *testing.T) {
	input := strings.Join([]string{
		"由题意可知。",
		"",
		"因此",
		"",
		`\[x=1\]`,
	}, "\n") + "\n"
	want := strings.Join([]string{
		"由题意可知。",
		"因此",
		"",
		`\[x=1\]`,
	}, "\n") + "\n"
	got := rewriteStandaloneConnectorParagraphs(input)
	if got != want {
		t.Fatalf("connector/display rewrite = %q, want %q", got, want)
	}
}

func TestRewriteStandaloneConnectorBeforeEnumerateJoinsPriorParagraph(t *testing.T) {
	input := strings.Join([]string{
		"由样本数据可得。",
		"",
		"则",
		"",
		`\begin{enumerate}`,
		`\item 第一问`,
		`\end{enumerate}`,
	}, "\n") + "\n"
	want := strings.Join([]string{
		"由样本数据可得。",
		"则",
		"",
		`\begin{enumerate}`,
		`\item 第一问`,
		`\end{enumerate}`,
	}, "\n") + "\n"
	got := rewriteStandaloneConnectorParagraphs(input)
	if got != want {
		t.Fatalf("connector/enumerate rewrite = %q, want %q", got, want)
	}
}

func TestRewriteStandaloneConnectorDoesNotJoinWithoutDisplayOrList(t *testing.T) {
	input := "由题意可知。\n\n因此\n\n另有条件。\n"
	if got := rewriteStandaloneConnectorParagraphs(input); got != input {
		t.Fatalf("unrelated connector paragraph changed: %q", got)
	}
}

func TestRewriteFileStandaloneConnectorsOnlyBypassesOtherStages(t *testing.T) {
	old := onlyStandaloneConnectors
	defer func() { onlyStandaloneConnectors = old }()
	onlyStandaloneConnectors = true
	input := strings.Join([]string{
		"由题意可知。",
		"",
		"因此",
		"",
		`\[\operatorname{tg}x=1\]`,
	}, "\n") + "\n"
	want := strings.Join([]string{
		"由题意可知。",
		"因此",
		"",
		`\[\operatorname{tg}x=1\]`,
	}, "\n") + "\n"
	got, changes := rewriteFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("standalone-only rewrite = %q, want %q", got, want)
	}
	if len(changes) != 1 || changes[0].kind != "standalone_connector_paragraph" {
		t.Fatalf("standalone-only changes = %#v, want one connector change", changes)
	}
}

func TestRewriteDisplayOrphanFixMovesConnectorIntoRawDisplay(t *testing.T) {
	input := strings.Join([]string{
		"即",
		"",
		`\[`,
		"x=1",
		`\]`,
	}, "\n") + "\n"
	want := input
	got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("raw connector move = %q, want %q", got, want)
	}
	if len(changes) != 0 {
		t.Fatalf("raw connector changes = %#v, want none", changes)
	}
	if second, secondChanges := rewriteDisplayOrphanFix("content/2099/special.tex", got); second != got || len(secondChanges) != 0 {
		t.Fatalf("raw connector rewrite is not idempotent: second=%q changes=%#v", second, secondChanges)
	}
}

func TestRewriteDisplayOrphanFixMovesConnectorBeforeAlignedAmpersand(t *testing.T) {
	input := strings.Join([]string{
		"于是",
		`\begin{align*}`,
		`&x=1\\`,
		"&y=2",
		`\end{align*}`,
	}, "\n") + "\n"
	want := input
	got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("aligned connector move = %q, want %q", got, want)
	}
	if len(changes) != 0 {
		t.Fatalf("aligned connector changes = %#v", changes)
	}
}

func TestRewriteDisplayOrphanFixMovesConnectorIntoCustomDisplay(t *testing.T) {
	input := strings.Join([]string{
		"于是",
		`\examdisplayaligned{`,
		"a",
		"&=b",
		"}",
	}, "\n") + "\n"
	want := input
	got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("custom connector move = %q, want %q", got, want)
	}
	if len(changes) != 0 {
		t.Fatalf("custom connector changes = %#v", changes)
	}
}

func TestRewriteDisplayOrphanFixMovesConnectorIntoCustomCasesAndChain(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{
			name: "cases",
			input: strings.Join([]string{
				"由",
				`\examdisplaycases{}{x=1,\\}`,
			}, "\n") + "\n",
			want: strings.Join([]string{"由", `\examdisplaycases{}{x=1,\\}`}, "\n") + "\n",
		},
		{
			name: "chain",
			input: strings.Join([]string{
				"所以",
				`\examdisplaychain{a&=b}`,
			}, "\n") + "\n",
			want: strings.Join([]string{"所以", `\examdisplaychain{a&=b}`}, "\n") + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", tt.input)
			if got != tt.want {
				t.Fatalf("custom %s connector move = %q, want %q", tt.name, got, tt.want)
			}
			if len(changes) != 0 {
				t.Fatalf("custom %s connector changes = %#v", tt.name, changes)
			}
		})
	}
}

func TestRewriteDisplayOrphanFixMovesDisplayPunctuation(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{
			name:  "raw display",
			input: strings.Join([]string{`\[`, "x=1", `\]`, "."}, "\n") + "\n",
			want:  strings.Join([]string{`\[`, "x=1", `\]`}, "\n") + "\n",
		},
		{
			name:  "custom display",
			input: strings.Join([]string{`\examdisplaymath{x=1}`, "？"}, "\n") + "\n",
			want:  "\\examdisplaymath{x=1}\n",
		},
		{
			name:  "inline raw closure",
			input: "\\[x=1\\] .\n",
			want:  "\\[x=1\\] \n",
		},
		{
			name:  "inline custom closure",
			input: "\\examdisplaymath{x=1} .\n",
			want:  "\\examdisplaymath{x=1} \n",
		},
		{
			name:  "multiline custom closure",
			input: "\\examdisplaymath{\nx=1\n}.\n",
			want:  "\\examdisplaymath{\nx=1\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", tt.input)
			if got != tt.want {
				t.Fatalf("display punctuation move = %q, want %q", got, tt.want)
			}
			if len(changes) != 1 || changes[0].kind != "display_punctuation_delete" {
				t.Fatalf("display punctuation changes = %#v", changes)
			}
			if second, secondChanges := rewriteDisplayOrphanFix("content/2099/special.tex", got); second != got || len(secondChanges) != 0 {
				t.Fatalf("display punctuation rewrite is not idempotent: second=%q changes=%#v", second, secondChanges)
			}
		})
	}
}

func TestRewriteDisplayOrphanFixProtectsCommentsAndOrdinaryPunctuation(t *testing.T) {
	input := strings.Join([]string{
		`\examdisplaymath{x=1}`,
		`% . comment`,
		".",
		"ordinary prose.",
	}, "\n") + "\n"
	want := strings.Join([]string{
		`\examdisplaymath{x=1}`,
		`% . comment`,
		".",
		"ordinary prose.",
	}, "\n") + "\n"
	got, _ := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("display punctuation protection = %q, want %q", got, want)
	}
}

func TestRewriteDisplayOrphanFixBindsInlinePunctuationOutsideMath(t *testing.T) {
	input := strings.Join([]string{
		`正文 \(x\) ，继续；\(y\) ：说明，\(z\) ？`,
		`路径 img/foo.png 与小数 $1.5$、注释 % \(q\) ，保持原样`,
	}, "\n") + "\n"
	want := strings.Join([]string{
		`正文 \(x\)，继续；\(y\)：说明，\(z\)？`,
		`路径 img/foo.png 与小数 $1.5$、注释 % \(q\) ，保持原样`,
	}, "\n") + "\n"
	got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("inline punctuation binding = %q, want %q", got, want)
	}
	if len(changes) != 1 || changes[0].kind != "inline_punctuation_bind" {
		t.Fatalf("inline punctuation changes = %#v", changes)
	}
}

func TestRewriteDisplayOrphanFixMovesTerminalCommaOutsideInlineMath(t *testing.T) {
	input := strings.Join([]string{
		`保留内部逗号 \(x,y\)；末尾 ASCII 逗号 \(x, \) 后接正文`,
		`末尾全角逗号 \(x，\) 后接正文；内部多个逗号 \(x,y,z\) 保持`,
		`TeX 薄空格命令 \(x\,\) 保持不变`,
	}, "\n") + "\n"
	want := strings.Join([]string{
		`保留内部逗号 \(x,y\)；末尾 ASCII 逗号 \(x\)，后接正文`,
		`末尾全角逗号 \(x\)，后接正文；内部多个逗号 \(x,y,z\) 保持`,
		`TeX 薄空格命令 \(x\,\) 保持不变`,
	}, "\n") + "\n"
	got, changes := rewriteDisplayOrphanFix("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("terminal comma normalization = %q, want %q", got, want)
	}
	if len(changes) != 2 || changes[0].kind != "inline_terminal_comma_move" || changes[1].kind != "inline_terminal_comma_move" {
		t.Fatalf("terminal comma changes = %#v", changes)
	}
}

func TestRewriteProseASCIIStopSpacingProtectsMathPathsURLsAndComments(t *testing.T) {
	input := strings.Join([]string{
		`数学小数 $1.5$ 与路径 img/foo.png 保持原样。`,
		`URL https://example.test/a.png 保持原样。`,
		`% 注释 \\(T_n\\) . 不应改写`,
		`正文 \\(T_n\\) . 应改写`,
	}, "\n")
	want := strings.Join([]string{
		`数学小数 $1.5$ 与路径 img/foo.png 保持原样。`,
		`URL https://example.test/a.png 保持原样。`,
		`% 注释 \\(T_n\\) . 不应改写`,
		`正文 \\(T_n\\). 应改写`,
	}, "\n")
	got, changes := rewriteProseASCIIStopSpacing("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("protected rewrite = %q, want %q", got, want)
	}
	if len(changes) != 1 {
		t.Fatalf("protected changes = %#v, want one change", changes)
	}
}

func TestRewriteSpecialPunctuationOnlyTextParentheses(t *testing.T) {
	input := strings.Join([]string{
		`在“三位递增数”(如 137, 359 等).`,
		`内含 \(x(y)\) 的行不应改写。`,
		`\text{中文(命令括号)} 不应改写。`,
		`\bitmapfigure[max width=0.4\linewidth]{img/foo(bar).png}`,
		`ambiguous (a+b) pair.`,
		`% 注释中的 (括号) 不应改写`,
	}, "\n")
	want := strings.Join([]string{
		`在“三位递增数”（如 137, 359 等）.`,
		`内含 \(x(y)\) 的行不应改写。`,
		`\text{中文(命令括号)} 不应改写。`,
		`\bitmapfigure[max width=0.4\linewidth]{img/foo(bar).png}`,
		`ambiguous (a+b) pair.`,
		`% 注释中的 (括号) 不应改写`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2015/shandong_science.tex", input)
	if got != want {
		t.Fatalf("rewriteSpecialPunctuationFile text parentheses = %q, want %q", got, want)
	}
	for _, change := range changes {
		if change.kind != "text_halfwidth_paren" {
			t.Fatalf("unexpected change kind %q; want only text_halfwidth_paren", change.kind)
		}
	}
	if len(changes) != 1 {
		t.Fatalf("change count = %d, want 1", len(changes))
	}
}

func TestRewriteFileSpecialPunctuationOnlyBypassesDefaultStages(t *testing.T) {
	old := onlySpecialPunctuation
	onlySpecialPunctuation = true
	defer func() { onlySpecialPunctuation = old }()

	input := "\\chapter{1999年上海卷（秋）}\n" +
		"在“三位递增数”(如 137 等)，旧符号 tgA 不应触发默认阶段。\n"
	got, changes := rewriteFile("content/2099/special.tex", input)
	want := "\\chapter{1999年上海卷（秋）}\n" +
		"在“三位递增数”（如 137 等），旧符号 tgA 不应触发默认阶段。\n"
	if got != want {
		t.Fatalf("rewriteFile special-only bypass = %q, want %q", got, want)
	}
	if len(changes) != 1 || changes[0].kind != "text_halfwidth_paren" {
		t.Fatalf("special-only change list = %#v, want one text_halfwidth_paren change", changes)
	}
}

func TestRewriteSpecialPunctuationOnlyAtomicTextPairs(t *testing.T) {
	input := strings.Join([]string{
		`区间 [45,55) 内保持原样。`,
		`点 (3,0) 与点 (0, 2a+3) 保持原样。`,
		`公式 \(formula\) (x > 0) 保持原样。`,
		`椭圆 \(C: x = 1 (a>b>0)\) 尾部保持原样。`,
		`公式尾 \(x=1\) (其中 x>0) 保持原样。`,
		`含糊 (a+b) 配对保持原样。`,
		`未配对 (说明保持原样。`,
		`\text{命令(括号)} 与 \bitmapfigure{img/foo(bar).png} 保持原样。`,
		`\text {带空格的命令(括号)} 保持原样。`,
		`% 注释 (括号) 保持原样。`,
		`“递增数”(如 137, 359 等)`,
		`(用数字作答)`,
		`(i 是虚数单位)`,
		`(其中 \(x>0\))`,
	}, "\n")
	want := strings.Join([]string{
		`区间 [45,55) 内保持原样。`,
		`点 (3,0) 与点 (0, 2a+3) 保持原样。`,
		`公式 \(formula\) (x > 0) 保持原样。`,
		`椭圆 \(C: x = 1 (a>b>0)\) 尾部保持原样。`,
		`公式尾 \(x=1\) (其中 x>0) 保持原样。`,
		`含糊 (a+b) 配对保持原样。`,
		`未配对 (说明保持原样。`,
		`\text{命令(括号)} 与 \bitmapfigure{img/foo(bar).png} 保持原样。`,
		`\text {带空格的命令(括号)} 保持原样。`,
		`% 注释 (括号) 保持原样。`,
		`“递增数”（如 137, 359 等）`,
		`（用数字作答）`,
		`（i 是虚数单位）`,
		`（其中 \(x>0\)）`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2015/shandong_science.tex", input)
	if got != want {
		t.Fatalf("atomic text pair rewrite = %q, want %q", got, want)
	}
	if len(changes) != 4 {
		t.Fatalf("change count = %d, want 4 complete pairs", len(changes))
	}
	for _, change := range changes {
		if change.kind != "text_halfwidth_paren" {
			t.Fatalf("unexpected change kind %q, want only text_halfwidth_paren", change.kind)
		}
	}
}

func TestRewriteSpecialPunctuationOnlyTextCommaSemicolon(t *testing.T) {
	input := strings.Join([]string{
		`条件一, 条件二; 因此`,
		`\(x+y\), \(f(t)\); \(u-v\)`,
		`a, 中文`,
		`中文; a`,
		`若 \(a>0\), 则函数递增`,
		`数字 1,000 与数据 137, 359 保持原样。`,
		`ASCII alpha,beta 与 x=1; y=2 保持原样。`,
		`坐标 (1,2)、区间 [1,2) 与 f(x,y) 保持原样。`,
		`\(x,y;z\) 与 \[x,y;z\] 及 $x,y;z$ 保持原样。`,
		`\foo[label=a,b; c]{x,y;z} 与 img/a,b;c.png 保持原样。`,
		`https://a.example/x,y;z 保持原样。`,
		`\verb|中文,文本; (括号)| 保持原样。`,
		`img/中文(foo).png、img/中文(附图).png 与 img/中文,文本;图.png 保持原样。`,
		`% 注释中文, 中文; 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`条件一， 条件二； 因此`,
		`\(x+y\)， \(f(t)\)； \(u-v\)`,
		`a， 中文`,
		`中文； a`,
		`若 \(a>0\)， 则函数递增`,
		`数字 1,000 与数据 137, 359 保持原样。`,
		`ASCII alpha,beta 与 x=1; y=2 保持原样。`,
		`坐标 (1,2)、区间 [1,2) 与 f(x,y) 保持原样。`,
		`\(x\)，\(y;z\) 与 \[x,y;z\] 及 $x,y;z$ 保持原样。`,
		`\foo[label=a,b; c]{x,y;z} 与 img/a,b;c.png 保持原样。`,
		`https://a.example/x,y;z 保持原样。`,
		`\verb|中文,文本; (括号)| 保持原样。`,
		`img/中文(foo).png、img/中文(附图).png 与 img/中文,文本;图.png 保持原样。`,
		`% 注释中文, 中文; 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("text comma/semicolon rewrite = %q, want %q", got, want)
	}
	kindCounts := map[string]int{}
	for _, change := range changes {
		kindCounts[change.kind]++
	}
	if kindCounts["inline_math_object_list"] != 1 || kindCounts["text_halfwidth_comma"] != 4 || kindCounts["text_halfwidth_semicolon"] != 3 || len(kindCounts) != 3 {
		t.Fatalf("change kinds = %#v, want one inline-list, four comma, and three semicolon line changes", kindCounts)
	}
}

func TestRewriteSpecialPunctuationOnlyTextColon(t *testing.T) {
	input := strings.Join([]string{
		`条件一: 条件二`,
		`若 \(a>0\): 则函数递增`,
		`若 \(a>0\):\(b>0\) 则结论成立`,
		`条件为 \(P\):`,
		`\(A:B\) 与数值比 3:2 保持原样。`,
		`URL https://a.example/x:y 与路径 img/a:b.png 保持原样。`,
		`\foo[label=a:b]{x:y} 与 \label{sec:a}: 正文保持原样。`,
		`% 注释中文: 中文保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`条件一： 条件二`,
		`若 \(a>0\)： 则函数递增`,
		`若 \(a>0\)：\(b>0\) 则结论成立`,
		`条件为 \(P\)：`,
		`\(A:B\) 与数值比 3:2 保持原样。`,
		`URL https://a.example/x:y 与路径 img/a:b.png 保持原样。`,
		`\foo[label=a:b]{x:y} 与 \label{sec:a}: 正文保持原样。`,
		`% 注释中文: 中文保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("text colon rewrite = %q, want %q", got, want)
	}
	if len(changes) != 4 {
		t.Fatalf("change count = %d, want 4 colon changes", len(changes))
	}
	for _, change := range changes {
		if change.kind != "text_halfwidth_colon" {
			t.Fatalf("unexpected change kind %q, want text_halfwidth_colon", change.kind)
		}
	}
}

func TestRewriteSpecialPunctuationOnlyQuestionsAndExclamations(t *testing.T) {
	input := strings.Join([]string{
		`问题? 还有! 一行多个?！`,
		`公式 \(x=?\) 与流程 \(i<3?\) 和阶乘 \(n!\) 以及命令 \! 保持原样。`,
		`公式尾 \(x=1\)? 允许正文问号转换!`,
		`表格 & ? & ! & ? \\ 保持原样。`,
		`题面字迹模糊占位符 “?” 和 “!” 保持原样。`,
		`verbatim \verb|? !| 与路径 img/foo?bar.png 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`问题？ 还有！ 一行多个？！`,
		`公式 \(x=?\) 与流程 \(i<3?\) 和阶乘 \(n!\) 以及命令 \! 保持原样。`,
		`公式尾 \(x=1\)？ 允许正文问号转换！`,
		`表格 & ? & ! & ? \\ 保持原样。`,
		`题面字迹模糊占位符 “?” 和 “!” 保持原样。`,
		`verbatim \verb|? !| 与路径 img/foo?bar.png 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2011/shanghai_science.tex", input)
	if got != want {
		t.Fatalf("question/exclamation rewrite = %q, want %q", got, want)
	}
	counts := map[string]int{}
	for _, change := range changes {
		counts[change.kind]++
	}
	if counts["text_halfwidth_question"] != 2 || counts["text_halfwidth_exclamation"] != 2 {
		t.Fatalf("question/exclamation change kinds = %#v, want question=2 exclamation=2", counts)
	}
	second, secondChanges := rewriteSpecialPunctuationFile("content/2011/shanghai_science.tex", got)
	if second != got || len(secondChanges) != 0 {
		t.Fatalf("question/exclamation rewrite is not idempotent: second changes=%#v", secondChanges)
	}
}

func TestRewriteSpecialPunctuationOnlyTeXMathCommandsSeparatedByComma(t *testing.T) {
	input := `上述命题中的向量 \bs{b}, \bs{c} 和 \bs{\alpha} 在同一平面内.`
	want := `上述命题中的向量 \bs{b}， \bs{c} 和 \bs{\alpha} 在同一平面内.`
	got, changes := rewriteSpecialPunctuationFile("content/2013/guangdong_liberal.tex", input)
	if got != want {
		t.Fatalf("TeX math-command comma rewrite = %q, want %q", got, want)
	}
	if len(changes) != 1 || changes[0].kind != "text_halfwidth_comma" {
		t.Fatalf("TeX math-command comma changes = %#v, want one text_halfwidth_comma", changes)
	}
}

func TestRewriteSpecialPunctuationOnlyQuestionsAfterUnitsAndNumbers(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "unit slash before prose question",
			input: `\item 当汽车以 40 千米/小时的速度匀速行驶时，从甲地到乙地要耗油多少升?`,
			want:  `\item 当汽车以 40 千米/小时的速度匀速行驶时，从甲地到乙地要耗油多少升？`,
		},
		{
			name:  "numeric question",
			input: `\item ... 最大值是否超过 3? 说明理由.`,
			want:  `\item ... 最大值是否超过 3？ 说明理由.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", tt.input)
			if got != tt.want {
				t.Fatalf("question rewrite = %q, want %q", got, tt.want)
			}
			if len(changes) != 1 || changes[0].kind != "text_halfwidth_question" {
				t.Fatalf("question changes = %#v, want one text_halfwidth_question", changes)
			}
		})
	}
}

func TestRewriteSpecialInlineMathIntervalLists(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"mixed endpoints", `区间 \([20.5, 21.5), [21.5, 22.5), [22.5, 23.5]\)`, `区间 \([20.5, 21.5)\)，\([21.5, 22.5)\)，\([22.5, 23.5]\)`},
		{"no spaces and dots", `区间 \([1,2),[2,3],\dots,[4,5]\)`, `区间 \([1,2)\)，\([2,3]\)，\(\dots\)，\([4,5]\)`},
		{"single interval protected", `区间 \([1,2)\) 与坐标 \((1,2)\) 及函数 \(f(x,y)\) 保持原样`, `区间 \([1,2)\) 与坐标 \((1,2)\) 及函数 \(f(x,y)\) 保持原样`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rewriteSpecialInlineMathObjectLists(tt.input)
			if got != tt.want {
				t.Fatalf("interval list rewrite = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRewriteSpecialBareNumericIntervalLists(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{
			name:  "mixed separators and right parentheses",
			input: `成绩分组区间是：[40,50)，[50,60), [60,70), [70,80), [80,90), [90,100].`,
			want:  `成绩分组区间是：\([40,50)\)，\([50,60)\)，\([60,70)\)，\([70,80)\)，\([80,90)\)，\([90,100]\).`,
		},
		{
			name:  "space separated table intervals",
			input: `分数段 [50,60) [60,70) [70,80) [80,90)`,
			want:  `分数段 \([50,60)\)，\([60,70)\)，\([70,80)\)，\([80,90)\)`,
		},
		{
			name:  "ellipsis in interval list",
			input: `分组区间为 (490,495], (495,500], …, (510,515].`,
			want:  `分组区间为 \((490,495]\)，\((495,500]\)，…，\((510,515]\).`,
		},
		{
			name:  "single and protected objects",
			input: `单个 [1,2)；坐标 (1,2)；函数 f(1,2)；集合 {1,2}；公式 \([1,2), [2,3)\)。`,
			want:  `单个 [1,2)；坐标 (1,2)；函数 f(1,2)；集合 {1,2}；公式 \([1,2)\)，\([2,3)\)。`,
		},
		{
			name:  "command arguments and paths",
			input: `\foo{[1,2), [2,3)} img/[1,2),[2,3).`,
			want:  `\foo{[1,2), [2,3)} img/[1,2),[2,3).`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rewriteSpecialIntervalLists(tt.input)
			if got != tt.want {
				t.Fatalf("bare interval list rewrite = %q, want %q", got, tt.want)
			}
			if second := rewriteSpecialIntervalLists(got); second != got {
				t.Fatalf("bare interval list rewrite is not idempotent: %q", second)
			}
		})
	}
}

func TestRewriteSpecialBareNumericIntervalListsNormalizesFullwidthLeftAndEllipsisComma(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{
			name:  "ellipsis followed by fullwidth comma",
			input: `分组区间为 [1,2)，…，[3,4).`,
			want:  `分组区间为 \([1,2)\)，…，\([3,4)\).`,
		},
		{
			name:  "fullwidth left delimiters",
			input: `分组区间为 ［1,2），［2,3］`,
			want:  `分组区间为 \([1,2)\)，\([2,3]\)`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rewriteSpecialBareIntervalLists(tt.input)
			if got != tt.want {
				t.Fatalf("bare interval list rewrite = %q, want %q", got, tt.want)
			}
			if second := rewriteSpecialBareIntervalLists(got); second != got {
				t.Fatalf("bare interval list rewrite is not idempotent: %q", second)
			}
		})
	}
}

func TestRewriteSpecialPunctuationOnlyProtectsMultilineCommandArguments(t *testing.T) {
	input := strings.Join([]string{
		`\foo[可选参数一:参数二,参数三;参数四(括号)]{`,
		`命令参数一:命令参数二,命令参数三;命令参数四(括号)`,
		`嵌套{内层:值,另一值;还有值}`,
		`}闭合后正文一: 正文二, 正文三; 正文四(说明)`,
		`正文五: 正文六, 正文七; 正文八(说明)`,
	}, "\n")
	want := strings.Join([]string{
		`\foo[可选参数一:参数二,参数三;参数四(括号)]{`,
		`命令参数一:命令参数二,命令参数三;命令参数四(括号)`,
		`嵌套{内层:值,另一值;还有值}`,
		`}闭合后正文一： 正文二， 正文三； 正文四（说明）`,
		`正文五： 正文六， 正文七； 正文八（说明）`,
	}, "\n")

	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("multiline command argument protection = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlyProtectsStarredCommandArguments(t *testing.T) {
	input := strings.Join([]string{
		`\foo*{参数一:参数二,参数三;参数四(括号)}`,
		`\includegraphics*{`,
		`跨行参数一:跨行参数二,跨行参数三;跨行参数四(括号)`,
		`}闭合后正文一: 正文二, 正文三; 正文四(说明)`,
	}, "\n")
	want := strings.Join([]string{
		`\foo*{参数一:参数二,参数三;参数四(括号)}`,
		`\includegraphics*{`,
		`跨行参数一:跨行参数二,跨行参数三;跨行参数四(括号)`,
		`}闭合后正文一： 正文二， 正文三； 正文四（说明）`,
	}, "\n")

	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("starred command argument protection = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlyProtectsPendingCommandArguments(t *testing.T) {
	input := strings.Join([]string{
		`\foo`,
		`{参数一:参数二,参数三;参数四(括号)}`,
		`闭合后正文一: 正文二, 正文三; 正文四(说明)`,
		`{独立正文一: 独立正文二, 独立正文三; 独立正文四(说明)}`,
		`\foo*[可选参数:保持]`,
		`{跨行参数一:跨行参数二,跨行参数三;跨行参数四(括号)}`,
		`闭合后正文五: 正文六, 正文七; 正文八(说明)`,
		`\item`,
		`{普通正文: 普通正文, 普通正文; 普通正文(说明)}`,
		`\choices`,
		`{\( \left[-\frac{3}{2\e},1\right) \)}`,
		`后续正文: 后续正文, 后续正文; 后续正文(说明)}`,
	}, "\n")
	want := strings.Join([]string{
		`\foo`,
		`{参数一:参数二,参数三;参数四(括号)}`,
		`闭合后正文一： 正文二， 正文三； 正文四（说明）`,
		`{独立正文一： 独立正文二， 独立正文三； 独立正文四（说明）}`,
		`\foo*[可选参数:保持]`,
		`{跨行参数一:跨行参数二,跨行参数三;跨行参数四(括号)}`,
		`闭合后正文五： 正文六， 正文七； 正文八（说明）`,
		`\item`,
		`{普通正文： 普通正文， 普通正文； 普通正文（说明）}`,
		`\choices`,
		`{\( \left[-\frac{3}{2\e},1\right) \)}`,
		`后续正文： 后续正文， 后续正文； 后续正文（说明）}`,
	}, "\n")

	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("pending command argument protection = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlySimpleMathObjectLists(t *testing.T) {
	input := strings.Join([]string{
		`点 \(A, M, B, N\) 共线。`,
		`标签 \(A_{1}, B_2, C'\) 依次排列。`,
		`空白 \( A, B, C \) 必须保留。`,
		`无分隔空格 \(A,M\) 保持原样。`,
		`坐标 \((1,2)\) 保持原样。`,
		`区间 \([1,2)\) 保持原样。`,
		`向量分量 \((x,y,z)\) 保持原样。`,
		`函数 \(f(x,y)\) 保持原样。`,
		`数值对 \(1,2\) 保持原样。`,
		`集合 \(\{A,B\}\) 保持原样。`,
		`矩阵 \(\begin{pmatrix}1,2\\3,4\end{pmatrix}\) 保持原样。`,
		`小写变量 \(x,y\) 保持原样。`,
		`歧义表达 \(A+B,C\) 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`点 \(A\)，\(M\)，\(B\)，\(N\) 共线。`,
		`标签 \(A_{1}\)，\(B_2\)，\(C'\) 依次排列。`,
		`空白 \(A\)，\(B\)，\(C\) 必须保留。`,
		`无分隔空格 \(A\)，\(M\) 保持原样。`,
		`坐标 \((1,2)\) 保持原样。`,
		`区间 \([1,2)\) 保持原样。`,
		`向量分量 \((x,y,z)\) 保持原样。`,
		`函数 \(f(x,y)\) 保持原样。`,
		`数值对 \(1,2\) 保持原样。`,
		`集合 \(\{A,B\}\) 保持原样。`,
		`矩阵 \(\begin{pmatrix}1,2\\3,4\end{pmatrix}\) 保持原样。`,
		`小写变量 \(x\)，\(y\) 保持原样。`,
		`歧义表达 \(A+B\)，\(C\) 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("simple math object list rewrite = %q, want %q", got, want)
	}
	if len(changes) != 6 {
		t.Fatalf("change count = %d, want 6 inline-math list changes", len(changes))
	}
	for _, change := range changes {
		if change.kind != "inline_math_object_list" {
			t.Fatalf("unexpected change kind %q, want inline_math_object_list", change.kind)
		}
	}
}

func TestRewriteSpecialPunctuationOnlyCompoundMathObjectListsAndTrimSingle(t *testing.T) {
	input := strings.Join([]string{
		`点 \(AB, AD, DD_{1}, BB_{1}, A_{1}B_{1}, A_{1}D_{1}\) 共线。`,
		`单项 \( F\) 应去除边界空格。`,
		`非简单 \(AB+CD, EF\) 保持原样。`,
		`坐标 \((A,B)\)、集合 \(\{AB, CD\}\)、函数 \(f(AB, CD)\) 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`点 \(AB\)，\(AD\)，\(DD_{1}\)，\(BB_{1}\)，\(A_{1}B_{1}\)，\(A_{1}D_{1}\) 共线。`,
		`单项 \(F\) 应去除边界空格。`,
		`非简单 \(AB+CD\)，\(EF\) 保持原样。`,
		`坐标 \((A,B)\)、集合 \(\{AB, CD\}\)、函数 \(f(AB, CD)\) 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("compound math object rewrite = %q, want %q", got, want)
	}
	if len(changes) != 3 {
		t.Fatalf("change count = %d, want 3 inline_math_object_list changes", len(changes))
	}
	for _, change := range changes {
		if change.kind != "inline_math_object_list" {
			t.Fatalf("unexpected change kind %q, want inline_math_object_list", change.kind)
		}
	}
}

func TestRewriteSpecialPunctuationOnlyTopLevelMathExpressionLists(t *testing.T) {
	input := strings.Join([]string{
		`字母 \(a, b, c\)。`,
		`下标 \(x_0, y_0\)。`,
		`希腊字母 \(\alpha, \beta\)。`,
		`方程 \(x=1, y=2\)。`,
		`三角函数 \(\tan \alpha=\frac12, \tan \beta=\frac13\)。`,
		`集合和元素 \(\{a,b\}, c\)。`,
	}, "\n")
	want := strings.Join([]string{
		`字母 \(a\)，\(b\)，\(c\)。`,
		`下标 \(x_0\)，\(y_0\)。`,
		`希腊字母 \(\alpha\)，\(\beta\)。`,
		`方程 \(x=1\)，\(y=2\)。`,
		`三角函数 \(\tan \alpha=\frac12\)，\(\tan \beta=\frac13\)。`,
		`集合和元素 \(\{a,b\}\)，\(c\)。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("top-level math expression list rewrite = %q, want %q", got, want)
	}
	if len(changes) != 6 {
		t.Fatalf("change count = %d, want 6 inline-math list changes", len(changes))
	}
}

func TestRewriteSpecialPunctuationOnlyProtectsNestedMathCommasAndMalformedLists(t *testing.T) {
	input := strings.Join([]string{
		`坐标 \((1,2)\) 保持原样。`,
		`区间 \([1,2]\) 保持原样。`,
		`函数 \(f(x,y)\) 保持原样。`,
		`矩阵 \(\begin{pmatrix}1,2\\3,4\end{pmatrix}\) 保持原样。`,
		`分段 \(\begin{cases}x=1,y=2\\x=3,y=4\end{cases}\) 保持原样。`,
		`对齐 \(\begin{aligned}a,b\\c,d\end{aligned}\) 保持原样。`,
		`数组 \(\begin{array}{cc}1,2\\3,4\end{array}\) 保持原样。`,
		`尖括号 \(\langle x,y\rangle, z\) 保持外层列举。`,
		`绝对值 \(\lvert x,y\rvert, z\) 保持外层列举。`,
		`范数 \(\Vert x,y\Vert, z\) 保持外层列举。`,
		`界符 \(\left\langle x,y\right\rangle, z\)、\(\lbrace x,y\rbrace, z\)、\(\lbrack x,y\rbrack, z\)。`,
		`地板 \(\lfloor x,y\rfloor, z\)、天花板 \(\lceil x,y\rceil, z\)。`,
		`竖线 \(\vert x,y\vert, z\)、\(\|x,y\|, z\)。`,
		`未配平 \(\langle x,y, z\) 保持原样。`,
		`千分位 \(1,000,000\) 保持原样。`,
		`尾逗号 \(a,b,\) 保持原样。`,
		`不配平 \((a,b\) 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`坐标 \((1,2)\) 保持原样。`,
		`区间 \([1,2]\) 保持原样。`,
		`函数 \(f(x,y)\) 保持原样。`,
		`矩阵 \(\begin{pmatrix}1,2\\3,4\end{pmatrix}\) 保持原样。`,
		`分段 \(\begin{cases}x=1,y=2\\x=3,y=4\end{cases}\) 保持原样。`,
		`对齐 \(\begin{aligned}a,b\\c,d\end{aligned}\) 保持原样。`,
		`数组 \(\begin{array}{cc}1,2\\3,4\end{array}\) 保持原样。`,
		`尖括号 \(\langle x,y\rangle\)，\(z\) 保持外层列举。`,
		`绝对值 \(\lvert x,y\rvert\)，\(z\) 保持外层列举。`,
		`范数 \(\Vert x,y\Vert\)，\(z\) 保持外层列举。`,
		`界符 \(\left\langle x,y\right\rangle\)，\(z\)、\(\lbrace x,y\rbrace\)，\(z\)、\(\lbrack x,y\rbrack\)，\(z\)。`,
		`地板 \(\lfloor x,y\rfloor\)，\(z\)、天花板 \(\lceil x,y\rceil\)，\(z\)。`,
		`竖线 \(\vert x,y\vert\)，\(z\)、\(\|x,y\|\)，\(z\)。`,
		`未配平 \(\langle x,y, z\) 保持原样。`,
		`千分位 \(1,000,000\) 保持原样。`,
		`尾逗号 \(a,b,\) 保持原样。`,
		`不配平 \((a,b\) 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("protected or malformed math list changed = %q, want %q", got, want)
	}
	if len(changes) != 6 {
		t.Fatalf("change count = %d, want 6", len(changes))
	}
}

func TestRewriteSpecialPunctuationOnlyNumericTextLists(t *testing.T) {
	input := strings.Join([]string{
		`近三年数据为 140, 110, 160。`,
		`测量值为 1.5, 2.0, 3.25。`,
		`报价 1,000 元保持原样。`,
		`数对 (140, 110, 160) 保持原样。`,
		`区间 [140, 110, 160) 保持原样。`,
		`函数 f(140, 110, 160) 保持原样。`,
		`两个数 140, 110 保持原样。`,
		`混合列表 2, 3, 3, 7, a, b, 12, 13.7, 18.3, 20 保持原样。`,
		`数学 \(140, 110, 160\) 保持原样。`,
		`\foo{140, 110, 160} 保持原样。`,
		`img/140, 110, 160.png 保持原样。`,
		`% 注释 140, 110, 160 保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`近三年数据为 140， 110， 160。`,
		`测量值为 1.5， 2.0， 3.25。`,
		`报价 1,000 元保持原样。`,
		`数对 (140, 110, 160) 保持原样。`,
		`区间 [140, 110, 160) 保持原样。`,
		`函数 f(140, 110, 160) 保持原样。`,
		`两个数 140, 110 保持原样。`,
		`混合列表 2, 3, 3, 7, a, b, 12, 13.7, 18.3, 20 保持原样。`,
		`数学 \(140\)，\(110\)，\(160\) 保持原样。`,
		`\foo{140, 110, 160} 保持原样。`,
		`img/140, 110, 160.png 保持原样。`,
		`% 注释 140, 110, 160 保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("numeric text list rewrite = %q, want %q", got, want)
	}
	if len(changes) != 3 {
		t.Fatalf("change count = %d, want 3 numeric-list line changes", len(changes))
	}
	kindCounts := map[string]int{}
	for _, change := range changes {
		kindCounts[change.kind]++
	}
	if kindCounts["inline_math_object_list"] != 1 || kindCounts["text_halfwidth_comma"] != 2 {
		t.Fatalf("unexpected numeric-list change kinds: %#v", kindCounts)
	}
}

func TestRewriteSpecialPunctuationOnlyFormulaLineEndContinuation(t *testing.T) {
	input := strings.Join([]string{
		`若 \(a>0\),`,
		`则函数递增。`,
		`条件为 \(P\);`,
		`因此结论成立。`,
		`若 \(b>0\), % 注释保持`,
		`则另一函数递增。`,
		`路径 img/formula\(x\),`,
		`下一行保持原样。`,
	}, "\n")
	want := strings.Join([]string{
		`若 \(a>0\)，`,
		`则函数递增。`,
		`条件为 \(P\)；`,
		`因此结论成立。`,
		`若 \(b>0\), % 注释保持`,
		`则另一函数递增。`,
		`路径 img/formula\(x\),`,
		`下一行保持原样。`,
	}, "\n")

	got, changes := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("formula line-end continuation rewrite = %q, want %q", got, want)
	}
	if len(changes) != 2 {
		t.Fatalf("change count = %d, want comma and semicolon line changes", len(changes))
	}
}

func TestRewriteSpecialPunctuationOnlyFormulaLineEndIsAlwaysTextPunctuation(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "EOF",
			input: `结论为 \(P\),`,
			want:  `结论为 \(P\)，`,
		},
		{
			name:  "blank next line",
			input: "结论为 \\(P\\);\n\n下一段。",
			want:  "结论为 \\(P\\)；\n\n下一段。",
		},
		{
			name:  "item next line",
			input: "条件为 \\(P\\),\n\\item 下一项。",
			want:  "条件为 \\(P\\)，\n\\item 下一项。",
		},
		{
			name:  "command next line",
			input: "条件为 \\(P\\);\n\\begin{answer}",
			want:  "条件为 \\(P\\)；\n\\begin{answer}",
		},
		{
			name:  "trailing comment protected",
			input: "条件为 \\(P\\), % 注释保持\n\\item 下一项。",
			want:  "条件为 \\(P\\), % 注释保持\n\\item 下一项。",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", tt.input)
			if got != tt.want {
				t.Fatalf("formula line-end rewrite = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRewriteSpecialPunctuationOnlyHanTextLineEndPunctuation(t *testing.T) {
	input := strings.Join([]string{
		`数据的茎叶图如下:`,
		`条件如下;`,
		`答案为,`,
		`结论为 \(P\):`,
		`URL https://a.example/x:y:`,
		`路径 img/a:b.png:`,
		`\(A:B\):`,
		`ASCII alpha;`,
		`% 注释中文:`,
	}, "\n")
	want := strings.Join([]string{
		`数据的茎叶图如下：`,
		`条件如下；`,
		`答案为，`,
		`结论为 \(P\)：`,
		`URL https://a.example/x:y:`,
		`路径 img/a:b.png:`,
		`\(A:B\)：`,
		`ASCII alpha;`,
		`% 注释中文:`,
	}, "\n")

	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("Han text line-end punctuation = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlyLineEndUsesWholeTextContext(t *testing.T) {
	input := strings.Join([]string{
		`前3项依次为5,3,2;`,
		`...平面 BDE;`,
		`充要条件\fillinblank{};`,
		`ASCII 123;`,
		`路径 img/a:b.png;`,
		`结论为 \[x\]:`,
	}, "\n")
	want := strings.Join([]string{
		`前3项依次为5,3,2；`,
		`...平面 BDE；`,
		`充要条件\fillinblank{}；`,
		`ASCII 123;`,
		`路径 img/a:b.png;`,
		`结论为 \[x\]:`,
	}, "\n")

	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("whole text context line-end punctuation = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlyLineEndInsideEnumerate(t *testing.T) {
	input := strings.Join([]string{
		`\begin{enumerate}`,
		`\item 证明下列结论;`,
		`\end{enumerate}`,
	}, "\n")
	want := strings.Join([]string{
		`\begin{enumerate}`,
		`\item 证明下列结论；`,
		`\end{enumerate}`,
	}, "\n")
	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("enumerate line-end punctuation = %q, want %q", got, want)
	}
}

func TestRewriteSpecialPunctuationOnlyNumericCirclelistLineEnd(t *testing.T) {
	input := strings.Join([]string{
		`\begin{circlelist}`,
		`\item 7, 34, 61, 88;`,
		`\item 5, 9, 100, 107;`,
		`\end{circlelist}`,
	}, "\n")
	want := strings.Join([]string{
		`\begin{circlelist}`,
		`\item 7, 34, 61, 88；`,
		`\item 5, 9, 100, 107；`,
		`\end{circlelist}`,
	}, "\n")
	got, _ := rewriteSpecialPunctuationFile("content/2099/special.tex", input)
	if got != want {
		t.Fatalf("numeric circlelist line-end punctuation = %q, want %q", got, want)
	}
}

func TestSpecialPunctuationAmbiguityReport(t *testing.T) {
	input := strings.Join([]string{
		`坐标 \((1, 2)\)。`,
		`区间 \([1, 2)\)。`,
		`函数 \(f(x, y)\)。`,
		`集合 \(\{A, B\}\)。`,
		`数对 \(1, 2\)。`,
		`一般 \(x, y\)。`,
		`无空格 \(A,M\)。`,
		`可改 \(A, M\)。`,
		`\text{忽略 \(x, y\)}。`,
		`% 忽略 \(x, y\)`,
	}, "\n")
	rows := collectSpecialPunctuationAmbiguities("content/2099/special.tex", input)
	wantReasons := []string{"coordinate", "interval", "function", "set", "numeric_pair"}
	if len(rows) != len(wantReasons) {
		t.Fatalf("ambiguity rows = %#v, want %d rows", rows, len(wantReasons))
	}
	for i, reason := range wantReasons {
		if rows[i].path != "content/2099/special.tex" || rows[i].line != i+1 || rows[i].reason != reason {
			t.Fatalf("ambiguity row %d = %#v, want path/line/reason %q/%d/%q", i, rows[i], "content/2099/special.tex", i+1, reason)
		}
	}

	reportPath := filepath.Join(t.TempDir(), "ambiguities.tsv")
	if err := writeSpecialPunctuationReport(reportPath, rows); err != nil {
		t.Fatal(err)
	}
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	wantReport := "content_path\tline\treason\n"
	for i, reason := range wantReasons {
		wantReport += "content/2099/special.tex\t" + strconv.Itoa(i+1) + "\t" + reason + "\n"
	}
	if string(reportBytes) != wantReport {
		t.Fatalf("ambiguity report = %q, want %q", string(reportBytes), wantReport)
	}
}

func TestSpecialPunctuationOnlyCLIPrintsStableCounts(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := filepath.Join(tmpDir, "sample.tex")
	reportPath := filepath.Join(tmpDir, "ambiguities.tsv")
	input := "点 \\(A, M\\) 共线。\n一般 \\(x, y\\)。\n条件一, 条件二\n"
	if err := os.WriteFile(inputPath, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := "rewrite_tex_state.go"
	if _, err := os.Stat(sourcePath); err != nil {
		sourcePath = filepath.Join("tools", "typeset", "rewrite_tex_state.go")
	}
	cmd := exec.Command("go", "run", sourcePath,
		"-root", inputPath,
		"-special-punctuation-only",
		"-special-punctuation-report", reportPath,
		"-max", "0",
	)
	outputBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("special-only CLI failed: %v\n%s", err, outputBytes)
	}
	output := string(outputBytes)
	wantLines := []string{
		"changes=3\n",
		"inline_math_object_list=2\n",
		"text_halfwidth_paren=0\n",
		"text_halfwidth_comma=1\n",
		"text_halfwidth_semicolon=0\n",
		"text_halfwidth_colon=0\n",
		"text_halfwidth_question=0\n",
		"text_halfwidth_exclamation=0\n",
		"ambiguity_count=0\n",
	}
	for _, want := range wantLines {
		if !strings.Contains(output, want) {
			t.Fatalf("special-only CLI output missing %q:\n%s", want, output)
		}
	}
	kindTotal := 0
	for _, kind := range specialPunctuationChangeKinds {
		kindTotal += parseSummaryCount(t, output, kind)
	}
	if kindTotal != parseSummaryCount(t, output, "changes") {
		t.Fatalf("per-kind total = %d, changes = %d\n%s", kindTotal, parseSummaryCount(t, output, "changes"), output)
	}
	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(reportBytes) != "content_path\tline\treason\n" {
		t.Fatalf("CLI report = %q", reportBytes)
	}

	defaultCmd := exec.Command("go", "run", sourcePath, "-root", inputPath, "-max", "0")
	defaultOutput, err := defaultCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("default CLI failed: %v\n%s", err, defaultOutput)
	}
	if strings.Contains(string(defaultOutput), "inline_math_object_list=") || strings.Contains(string(defaultOutput), "ambiguity_count=") {
		t.Fatalf("default CLI output gained special-only summary:\n%s", defaultOutput)
	}
}

func TestSpecialTextPunctuationOnlyCLIExcludesInlineMathLists(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := filepath.Join(tmpDir, "sample.tex")
	input := "点 \\(A, M\\) 共线。\n问题?\n"
	if err := os.WriteFile(inputPath, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := "rewrite_tex_state.go"
	if _, err := os.Stat(sourcePath); err != nil {
		sourcePath = filepath.Join("tools", "typeset", "rewrite_tex_state.go")
	}
	cmd := exec.Command("go", "run", sourcePath, "-root", inputPath,
		"-special-text-punctuation-only", "-max", "0")
	outputBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("special-text-only CLI failed: %v\n%s", err, outputBytes)
	}
	output := string(outputBytes)
	if !strings.Contains(output, "inline_math_object_list=0\n") {
		t.Fatalf("special-text-only CLI reported inline list changes:\n%s", output)
	}
	if !strings.Contains(output, "text_halfwidth_question=1\n") {
		t.Fatalf("special-text-only CLI missing question count:\n%s", output)
	}
}

func TestSpecialIntervalListOnlyCLIExcludesSimpleLists(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := filepath.Join(tmpDir, "sample.tex")
	input := "区间 \\([1,2), [2,3]\\)；点 \\(A, M\\) 共线。\n"
	if err := os.WriteFile(inputPath, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := "rewrite_tex_state.go"
	if _, err := os.Stat(sourcePath); err != nil {
		sourcePath = filepath.Join("tools", "typeset", "rewrite_tex_state.go")
	}
	cmd := exec.Command("go", "run", sourcePath, "-root", inputPath,
		"-special-interval-list-only", "-max", "0")
	outputBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("special-interval-only CLI failed: %v\n%s", err, outputBytes)
	}
	output := string(outputBytes)
	if !strings.Contains(output, "inline_math_interval_list=1\n") || strings.Contains(output, "inline_math_object_list=1\n") {
		t.Fatalf("special-interval-only CLI counts =\n%s", output)
	}
}

func parseSummaryCount(t *testing.T, output, key string) int {
	t.Helper()
	prefix := key + "="
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		value, err := strconv.Atoi(strings.TrimPrefix(line, prefix))
		if err != nil {
			t.Fatalf("invalid %s summary line %q: %v", key, line, err)
		}
		return value
	}
	t.Fatalf("missing %s summary in %q", key, output)
	return 0
}

func TestRewriteSpecialPunctuationOnlyAllChangesAtomic(t *testing.T) {
	contentRoot := "content"
	if _, err := os.Stat(contentRoot); err != nil {
		contentRoot = "../../content"
	}
	files, err := collectRewriteFiles(contentRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		inputBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		input := string(inputBytes)
		output, changes := rewriteSpecialPunctuationFile(path, input)
		if (output == input) != (len(changes) == 0) {
			t.Fatalf("%s output/change-list disagreement: changed=%t changes=%d", path, output != input, len(changes))
		}
		secondOutput, secondChanges := rewriteSpecialPunctuationFile(path, output)
		if secondOutput != output || len(secondChanges) != 0 {
			t.Fatalf("%s special punctuation rewrite is not idempotent: second changes=%d", path, len(secondChanges))
		}
		kindCounts := make(map[string]int)
		for _, change := range changes {
			kindCounts[change.kind]++
		}
		kindTotal := 0
		for _, kind := range specialPunctuationChangeKinds {
			kindTotal += kindCounts[kind]
		}
		if kindTotal != len(changes) || len(kindCounts) > len(specialPunctuationChangeKinds) {
			t.Fatalf("%s per-kind total=%d, changes=%d, kinds=%#v", path, kindTotal, len(changes), kindCounts)
		}
		asciiCommaDelta := strings.Count(input, ",") - strings.Count(output, ",")
		fullCommaDelta := strings.Count(output, "，") - strings.Count(input, "，")
		bareIntervalFullCommaDelta := 0
		for _, change := range changes {
			if change.kind == "text_bare_interval_list" {
				fullDelta := strings.Count(change.after, "，") - strings.Count(change.before, "，")
				asciiDelta := strings.Count(change.before, ",") - strings.Count(change.after, ",")
				bareIntervalFullCommaDelta += fullDelta - asciiDelta
			}
		}
		if asciiCommaDelta+bareIntervalFullCommaDelta != fullCommaDelta || asciiCommaDelta < 0 {
			t.Fatalf("%s invalid aggregate comma delta: ascii=%d bare-list=%d fullwidth=%d", path, asciiCommaDelta, bareIntervalFullCommaDelta, fullCommaDelta)
		}
		asciiSemicolonDelta := strings.Count(input, ";") - strings.Count(output, ";")
		fullSemicolonDelta := strings.Count(output, "；") - strings.Count(input, "；")
		if asciiSemicolonDelta != fullSemicolonDelta || asciiSemicolonDelta < 0 {
			t.Fatalf("%s invalid aggregate semicolon delta: ascii=%d fullwidth=%d", path, asciiSemicolonDelta, fullSemicolonDelta)
		}
		asciiColonDelta := strings.Count(input, ":") - strings.Count(output, ":")
		fullColonDelta := strings.Count(output, "：") - strings.Count(input, "：")
		if asciiColonDelta != fullColonDelta || asciiColonDelta < 0 {
			t.Fatalf("%s invalid aggregate colon delta: ascii=%d fullwidth=%d", path, asciiColonDelta, fullColonDelta)
		}
		asciiQuestionDelta := strings.Count(input, "?") - strings.Count(output, "?")
		fullQuestionDelta := strings.Count(output, "？") - strings.Count(input, "？")
		if asciiQuestionDelta != fullQuestionDelta || asciiQuestionDelta < 0 {
			t.Fatalf("%s invalid aggregate question delta: ascii=%d fullwidth=%d", path, asciiQuestionDelta, fullQuestionDelta)
		}
		asciiExclamationDelta := strings.Count(input, "!") - strings.Count(output, "!")
		fullExclamationDelta := strings.Count(output, "！") - strings.Count(input, "！")
		if asciiExclamationDelta != fullExclamationDelta || asciiExclamationDelta < 0 {
			t.Fatalf("%s invalid aggregate exclamation delta: ascii=%d fullwidth=%d", path, asciiExclamationDelta, fullExclamationDelta)
		}
		for _, change := range changes {
			switch change.kind {
			case "inline_math_object_list":
				if rewriteSpecialInlineMathObjectLists(change.before) != change.after {
					t.Fatalf("%s:%d inline-math list record contains unrelated changes", path, change.line)
				}
				assertSpecialInlineMathObjectListOnly(t, path, change)
			case "inline_math_interval_list":
				if rewriteSpecialIntervalLists(change.before) != change.after {
					t.Fatalf("%s:%d inline-math interval record contains unrelated changes", path, change.line)
				}
				assertSpecialInlineMathObjectListOnly(t, path, change)
			case "text_bare_interval_list":
				if rewriteSpecialBareIntervalLists(change.before) != change.after {
					t.Fatalf("%s:%d bare interval record contains unrelated changes", path, change.line)
				}
			case "text_halfwidth_paren":
				before, after := normalizeSpecialParenPairText(change.before), normalizeSpecialParenPairText(change.after)
				if before != after {
					t.Fatalf("%s:%d changed non-parenthesis text", path, change.line)
				}
				asciiOpen := strings.Count(change.before, "(") - strings.Count(change.after, "(")
				asciiClose := strings.Count(change.before, ")") - strings.Count(change.after, ")")
				fullOpen := strings.Count(change.after, "（") - strings.Count(change.before, "（")
				fullClose := strings.Count(change.after, "）") - strings.Count(change.before, "）")
				if asciiOpen <= 0 || asciiOpen != asciiClose || asciiOpen != fullOpen || asciiOpen != fullClose {
					t.Fatalf("%s:%d non-atomic parenthesis delta: open=%d close=%d full-open=%d full-close=%d", path, change.line, asciiOpen, asciiClose, fullOpen, fullClose)
				}
			case "text_halfwidth_comma":
				assertSpecialPunctuationOnly(t, path, change, ",", "，")
			case "text_halfwidth_semicolon":
				assertSpecialPunctuationOnly(t, path, change, ";", "；")
			case "text_halfwidth_colon":
				assertSpecialPunctuationOnly(t, path, change, ":", "：")
			case "text_halfwidth_question":
				assertSpecialPunctuationOnly(t, path, change, "?", "？")
			case "text_halfwidth_exclamation":
				assertSpecialPunctuationOnly(t, path, change, "!", "！")
			default:
				t.Fatalf("%s:%d emitted unexpected change kind %q", path, change.line, change.kind)
			}
		}
	}
}

func assertSpecialInlineMathObjectListOnly(t *testing.T, path string, change rewriteChange) {
	t.Helper()
	asciiDelta := strings.Count(change.before, ",") - strings.Count(change.after, ",")
	fullwidthDelta := strings.Count(change.after, "，") - strings.Count(change.before, "，")
	openMathDelta := strings.Count(change.after, `\(`) - strings.Count(change.before, `\(`)
	closeMathDelta := strings.Count(change.after, `\)`) - strings.Count(change.before, `\)`)
	if asciiDelta == 0 && fullwidthDelta == 0 && openMathDelta == 0 && closeMathDelta == 0 {
		trimmed := normalizeSpecialInlineMathSingleObjectSpaces(change.before)
		if trimmed != change.after {
			t.Fatalf("%s:%d inline-math single-object trim contains unrelated changes", path, change.line)
		}
		return
	}
	if asciiDelta <= 0 || asciiDelta != fullwidthDelta || asciiDelta != openMathDelta || asciiDelta != closeMathDelta {
		t.Fatalf("%s:%d inline-math list deltas: ascii=%d fullwidth=%d open-math=%d close-math=%d",
			path, change.line, asciiDelta, fullwidthDelta, openMathDelta, closeMathDelta)
	}
}

func normalizeSpecialInlineMathSingleObjectSpaces(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		start := strings.Index(s[i:], `\(`)
		if start < 0 {
			out.WriteString(s[i:])
			break
		}
		start += i
		out.WriteString(s[i:start])
		relEnd := strings.Index(s[start+len(`\(`):], `\)`)
		if relEnd < 0 {
			out.WriteString(s[start:])
			break
		}
		end := start + len(`\(`) + relEnd
		body := s[start+len(`\(`) : end]
		trimmed := strings.TrimSpace(body)
		if trimmed != body && isSimpleMathObject(trimmed) {
			out.WriteString(`\(`)
			out.WriteString(trimmed)
			out.WriteString(`\)`)
		} else {
			out.WriteString(s[start : end+len(`\)`)])
		}
		i = end + len(`\)`)
	}
	return out.String()
}

func assertSpecialPunctuationOnly(t *testing.T, path string, change rewriteChange, ascii, fullwidth string) {
	t.Helper()
	normalize := func(s string) string { return strings.ReplaceAll(s, fullwidth, ascii) }
	if normalize(change.before) != normalize(change.after) {
		t.Fatalf("%s:%d changed characters other than %q/%q", path, change.line, ascii, fullwidth)
	}
	asciiDelta := strings.Count(change.before, ascii) - strings.Count(change.after, ascii)
	fullwidthDelta := strings.Count(change.after, fullwidth) - strings.Count(change.before, fullwidth)
	if asciiDelta <= 0 || asciiDelta != fullwidthDelta {
		t.Fatalf("%s:%d invalid %q/%q delta: ascii=%d fullwidth=%d", path, change.line, ascii, fullwidth, asciiDelta, fullwidthDelta)
	}
}

func normalizeSpecialParenPairText(s string) string {
	s = strings.ReplaceAll(s, "（", "(")
	return strings.ReplaceAll(s, "）", ")")
}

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
		"\\section{选作题}\n" +
		"\\begin{problem}\n题干.\n\\end{problem}\n"
	if got != want {
		t.Fatalf("rewriteFile exam organization = %q, want %q", got, want)
	}
}

func TestRewriteExamOrganizationLinesPreservesStandardSpecialSections(t *testing.T) {
	input := strings.Join([]string{
		`\section{附加题}`,
		`\section{选做题：选择题}`,
		`\section{选作题：填空题}`,
		`\section{选考题：解答题}`,
		`\section{选答题：单选题}`,
		`\section{参考题：多选题}`,
	}, "\n") + "\n"
	if got := rewriteExamOrganizationLines(input); got != input {
		t.Fatalf("standard special sections changed: %q", got)
	}
}

func TestRewriteExamOrganizationLinesRemovesNonstandardOrganization(t *testing.T) {
	input := strings.Join([]string{
		`\additionalproblemsection`,
		`\referenceproblemsection`,
		`\optionalproblemsection`,
		`\section*{选作题}`,
		`\subsection{选考题}`,
		`\subsection*{参考题}`,
		`\section{必考题}`,
		`\section{选作题（10分）}`,
		`\section{附加题：任选一题}`,
		`请考生任选一题作答。`,
		`三选一`,
		`\section{解答题}`,
	}, "\n") + "\n"
	want := "\\section{解答题}\n"
	if got := rewriteExamOrganizationLines(input); got != want {
		t.Fatalf("nonstandard organization rewrite = %q, want %q", got, want)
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
	got := rewriteLineOutsideMath(`计算 \(\lim\limits_{n\to\infty}\dfrac{2n^2-3n+1}{n^2-4n+1}=\)\fillinblank{}.`, &mode, false, false)
	want := `计算 \(\displaystyle\lim\limits_{n\to\infty}\dfrac{2n^2-3n+1}{n^2-4n+1}=\)\fillinblank{}.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath inline lim = %q, want %q", got, want)
	}

	mode = mathNone
	already := `若 \(\displaystyle\lim\limits_{x\to1} f(x)=2\)，则成立.`
	if got := rewriteLineOutsideMath(already, &mode, false, false); got != already {
		t.Fatalf("rewriteLineOutsideMath displaystyle lim changed = %q, want unchanged", got)
	}

	mode = mathNone
	got = rewriteLineOutsideMath(`计算 \(\lim_{n\to\infty}n^{-1}=\)\fillinblank{}.`, &mode, false, false)
	want = `计算 \(\displaystyle\lim_{n\to\infty}n^{-1}=\)\fillinblank{}.`
	if got != want {
		t.Fatalf("rewriteLineOutsideMath inline lim underscore = %q, want %q", got, want)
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

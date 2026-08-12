package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestFindNakedLatinTokensExamples(t *testing.T) {
	tests := []struct {
		name string
		line string
		want []string
	}{
		{
			name: "base face uppercase",
			line: `底面 ABC 与平面 \(\alpha\) 垂直`,
			want: []string{"ABC"},
		},
		{
			name: "point and axis variable",
			line: `点 C 在坐标轴 x 上`,
			want: []string{"C", "x"},
		},
		{
			name: "spaced axis variable",
			line: `点在 x 轴上`,
			want: []string{"x"},
		},
		{
			name: "compact axis variable",
			line: `点在 x轴上`,
			want: []string{"x"},
		},
		{
			name: "subscripted face name",
			line: `侧面 A_1ABB_1 与底面垂直`,
			want: []string{"A_1ABB_1"},
		},
		{
			name: "two segment names",
			line: `AB 与 CD 平行`,
			want: []string{"AB", "CD"},
		},
		{
			name: "then variable equals",
			line: `则 a=2`,
			want: []string{"a"},
		},
		{
			name: "coordinate point",
			line: `圆心 A(0,4) 到直线的距离为 1`,
			want: []string{"A"},
		},
		{
			name: "function notation",
			line: `函数 f(x) 在区间上单调递增`,
			want: []string{"f"},
		},
		{
			name: "corresponding points are not option verdicts",
			line: `点 A 对应点 B`,
			want: []string{"A", "B"},
		},
		{
			name: "base face and side face objects",
			line: `侧面 A_1AC_1 与底面 ABC 垂直，点 C 到侧面 A_1ABB_1 的距离为 1`,
			want: []string{"A_1AC_1", "ABC", "C", "A_1ABB_1"},
		},
		{
			name: "triangular prism stem objects",
			line: `已知斜三棱柱 ABC-A_1B_1C_1 的侧面 A_1AC_1 与底面 ABC 垂直`,
			want: []string{"ABC", "A_1B_1C_1", "A_1AC_1", "ABC"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := findNakedLatinTokens(tt.line)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("findNakedLatinTokens(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestFindNakedLatinTokensSkipsFalsePositives(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "english unit",
			line: `该图宽 5 cm，高 3 mm`,
		},
		{
			name: "tex command line",
			line: `\includegraphics[width=5cm]{img/2024/national_paper_1/ABC.png}`,
		},
		{
			name: "choice label",
			line: `（A）由题意可知`,
		},
		{
			name: "choice explanation colon label",
			line: `A：函数单调递增，A 对.`,
		},
		{
			name: "choice explanation comma labels",
			line: `A、C 错误，B、D 正确.`,
		},
		{
			name: "choice explanation verdict after cue",
			line: `故 A、C 错误，B 对.`,
		},
		{
			name: "choice explanation figure label",
			line: `A 图散点分布比较集中.`,
		},
		{
			name: "choice explanation branch label",
			line: `B 中，设 \(x=1\).`,
		},
		{
			name: "choice item verdict",
			line: `故 A 项正确，C 项错误.`,
		},
		{
			name: "choice option branch label",
			line: `选项 A 中，函数单调递增.`,
		},
		{
			name: "school text labels",
			line: `某市 A, B 两所中学的学生组队参加辩论赛.`,
		},
		{
			name: "standard text labels",
			line: `其中 \(X\geqslant5\) 为标准 A，\(X\geqslant3\) 为标准 B.`,
		},
		{
			name: "material text labels",
			line: `某企业生产甲、乙两种产品均需用 A、B 两种原料.`,
		},
		{
			name: "choice branch with preposition",
			line: `对于 A，因为函数单调递增，故 A 有可能.`,
		},
		{
			name: "choice negative judgement",
			line: `C 不一定成立，D 不成立.`,
		},
		{
			name: "choice answer letters",
			line: `故选 ABC.}`,
		},
		{
			name: "unit slash tokens",
			line: `声源 & 与声源的距离/m & 单位（m/s）`,
		},
		{
			name: "roman label",
			line: `（i）求函数值`,
		},
		{
			name: "plain english word",
			line: `max width`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := findNakedLatinTokens(tt.line)
			if len(got) != 0 {
				t.Fatalf("findNakedLatinTokens(%q) = %v, want no hits", tt.line, got)
			}
		})
	}
}

func TestContainsTextCommaOutsideMath(t *testing.T) {
	mode := mathNone
	if !containsTextCommaOutsideMath(`已知 \(z\) 为复数, 则 \(z+\overline{z}>2\).`, &mode) {
		t.Fatalf("expected Chinese prose halfwidth comma hit")
	}

	mode = mathNone
	if containsTextCommaOutsideMath(`点 \(A(1,2)\) 在直线上.`, &mode) {
		t.Fatalf("coordinate comma inside math should not be reported")
	}

	mode = mathNone
	if containsTextCommaOutsideMath(`\begin{enumerate}[label=（\arabic*）,leftmargin=*]`, &mode) {
		t.Fatalf("environment option comma should not be reported")
	}
}

func TestContainsTextHalfwidthPunctOutsideMath(t *testing.T) {
	tests := []string{
		`已知函数 \(f(x)\). (1) 求周期; (2) 求最大值.`,
		`注: 把正确的序号填上.`,
		`若 \(x\in\R\); 则成立.`,
	}
	for _, tt := range tests {
		mode := mathNone
		if !containsTextHalfwidthPunctOutsideMath(tt, &mode) {
			t.Fatalf("expected halfwidth punctuation hit for %q", tt)
		}
	}

	mode := mathNone
	if containsTextHalfwidthPunctOutsideMath(`点 \(A(1,2)\) 满足 \(f(x)=0\).`, &mode) {
		t.Fatalf("punctuation inside math should not be reported")
	}

	mode = mathNone
	if containsTextHalfwidthPunctOutsideMath(`\item \(\sqrt{14\times24\times39\times91}+4\sqrt{27}\times(-\sqrt{3})\);`, &mode) {
		t.Fatalf("math-only item terminator should not be reported as Chinese prose punctuation")
	}

	mode = mathNone
	if containsTextHalfwidthPunctOutsideMath(`该物体在 10:00 到 14:00 的温度最高.`, &mode) {
		t.Fatalf("time colon should not be reported")
	}
}

func TestContainsTextCommaOutsideMathBetweenInlineMathObjects(t *testing.T) {
	mode := mathNone
	if !containsTextCommaOutsideMath(`点 \(A\), \(B\) 在直线上.`, &mode) {
		t.Fatal("expected comma between separated inline math objects to be reported")
	}

	mode = mathNone
	if !containsTextCommaOutsideMath(`点 \(A\), \(B\), \(C\) 共线.`, &mode) {
		t.Fatal("expected multiple commas between separated inline math objects to be reported")
	}
}

func TestScanFileReportsProseQuestionsAndExclamationsOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"问题? 还有! 公式尾 \\(x=1\\)?\n" +
		"公式 \\(x=?\\) 与流程 \\(i<3?\\) 和阶乘 \\(n!\\) 以及命令 \\! 保持原样。\n" +
		"表格 & ? & ! & ? \\\\ 保持原样。\n" +
		"题面字迹模糊占位符 “?” 和 “!” 保持原样。\n" +
		"verbatim \\verb|? !| 与路径 img/foo?bar.png 保持原样。\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, h := range hits {
		if h.category == "text_halfwidth_question" || h.category == "text_halfwidth_exclamation" {
			counts[h.category]++
		}
	}
	if counts["text_halfwidth_question"] != 1 || counts["text_halfwidth_exclamation"] != 1 {
		t.Fatalf("question/exclamation scan counts = %#v, want one question line and one exclamation line", counts)
	}
}

func TestContainsChineseFullStopOutsideMath(t *testing.T) {
	mode := mathNone
	if !containsChineseFullStopOutsideMath(`因此答案为 \(2\)。`, &mode) {
		t.Fatal("Chinese full stop in prose should be reported")
	}

	mode = mathNone
	if !containsChineseFullStopOutsideMath(`点满足 \(\text{当 }x>0。\)`, &mode) {
		t.Fatal("Chinese full stop inside math text should also be reported")
	}
}

func TestContainsQuadrantFillLayout(t *testing.T) {
	if !containsQuadrantFillLayout(`则角 \(\alpha\) 的终边在第 象限 \fillinblank{}.`) {
		t.Fatalf("expected quadrant fill layout hit")
	}
	if containsQuadrantFillLayout(`则角 \(\alpha\) 的终边在第\fillinblank{}象限.`) {
		t.Fatalf("normalized quadrant fill should not be reported")
	}
}

func TestContainsBareNegativeNumberOutsideMath(t *testing.T) {
	mode := mathNone
	if !containsBareNegativeNumberOutsideMath(`{-18}`, &mode) {
		t.Fatalf("expected bare negative number hit")
	}

	mode = mathNone
	if containsBareNegativeNumberOutsideMath(`{\(-18\)}`, &mode) {
		t.Fatalf("negative number inside math should not be reported")
	}

	mode = mathNone
	if containsBareNegativeNumberOutsideMath(`2020-2021 年`, &mode) {
		t.Fatalf("date range should not be reported")
	}
}

func TestScanFileReportsFillblankSectionProblemMissingFillinblank(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\section{填空题}\n\n" +
		"\\begin{problem}\n" +
		"若 \\(a>0\\)，则 \\(a\\) 的值是\n" +
		"\\end{problem}\n\n" +
		"\\section{解答题}\n\n" +
		"\\begin{problem}\n" +
		"求 \\(a\\) 的值.\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var missing []hit
	for _, h := range hits {
		if h.category == "missing_fillinblank_in_fillblank_section" {
			missing = append(missing, h)
		}
	}
	if len(missing) != 1 {
		t.Fatalf("missing fillinblank hits = %#v, want exactly one", missing)
	}
}

func TestScanFileReportsStandaloneCircledSubquestions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"题干.\n\n" +
		"\\circled{1}求第一空\\fillinblank{}；\n\n" +
		"\\circled{2}求第二空\\fillinblank{}.\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var circled []hit
	for _, h := range hits {
		if h.category == "standalone_circled_subquestion" {
			circled = append(circled, h)
		}
	}
	if len(circled) != 2 {
		t.Fatalf("standalone circled hits = %#v, want two", circled)
	}
}

func TestScanFileReportsManualPageBreaks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"第一题.\n" +
		"\\end{problem}\n\n" +
		"\\newpage\n" +
		"\\begin{problem}\n" +
		"第二题.\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var pagebreaks []hit
	for _, h := range hits {
		if h.category == "manual_pagebreak" {
			pagebreaks = append(pagebreaks, h)
		}
	}
	if len(pagebreaks) != 1 {
		t.Fatalf("manual pagebreak hits = %#v, want exactly one", pagebreaks)
	}
}

func TestContainsExamOrganizationLineReportsChoiceCountLines(t *testing.T) {
	for _, line := range []string{`三选二.`, `三选一. 【A】不等式`, `二选一。`} {
		if !containsExamOrganizationLine(line) {
			t.Fatalf("expected exam organization hit for %q", line)
		}
	}
	if containsExamOrganizationLine(`从中任选一人，求概率.`) {
		t.Fatalf("ordinary probability wording should not be reported")
	}
}

func TestScanFileReportsOptionalBracketLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"三选一. 【A】求第一问. 【B】求第二问.\n\n" +
		"【\\(\\mathrm{C}\\)】求第三问.\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "optional_bracket_label" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("optional_bracket_label hits = %d, want 2", count)
	}
}

func TestScanFileReportsOptionListLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"\\begin{optionlist}\n" +
		"\\item[\\textbf{A.}] 求第一问.\n" +
		"\\item[\\textbf{B.}] 求第二问.\n" +
		"\\end{optionlist}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	envCount := 0
	itemCount := 0
	for _, h := range hits {
		if h.category == "optionlist_environment" {
			envCount++
		}
		if h.category == "optional_item_label" {
			itemCount++
		}
	}
	if envCount != 2 {
		t.Fatalf("optionlist_environment hits = %d, want 2", envCount)
	}
	if itemCount != 2 {
		t.Fatalf("optional_item_label hits = %d, want 2", itemCount)
	}
}

func TestScanFileReportsManualEnumerateItemLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"\\begin{enumerate}\n" +
		"\\item[(1)] 求逆矩阵；\n" +
		"\\item[(2)] 求点坐标.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "manual_enumerate_item_label" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("manual_enumerate_item_label hits = %d, want 2", count)
	}
}

func TestScanLineOutsideMathKeepsMathStateAcrossLines(t *testing.T) {
	mode := mathNone

	if got := findNakedLatinTokensWithMode(`\begin{align}`, &mode); len(got) != 0 {
		t.Fatalf("opening math env should not report tokens, got %v", got)
	}
	if mode != mathEnv {
		t.Fatalf("mode after begin align = %v, want %v", mode, mathEnv)
	}

	if got := findNakedLatinTokensWithMode(`AB &= CD`, &mode); len(got) != 0 {
		t.Fatalf("tokens inside math env should be skipped, got %v", got)
	}
	if mode != mathEnv {
		t.Fatalf("mode inside align = %v, want %v", mode, mathEnv)
	}

	got := findNakedLatinTokensWithMode(`\end{align} 点 C 在直线 l 上`, &mode)
	want := []string{"C", "l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens after math env close = %v, want %v", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after end align = %v, want %v", mode, mathNone)
	}
}

func TestScanLineOutsideMathSkipsDollarMath(t *testing.T) {
	mode := mathNone

	if got := findNakedLatinTokensWithMode(`$AB=CD$ 点 P 在直线 l 上`, &mode); !reflect.DeepEqual(got, []string{"P", "l"}) {
		t.Fatalf("inline dollar math scan = %v, want [P l]", got)
	}
	if mode != mathNone {
		t.Fatalf("mode after inline dollar = %v, want %v", mode, mathNone)
	}

	if got := findNakedLatinTokensWithMode(`$$`, &mode); len(got) != 0 {
		t.Fatalf("opening double dollar should not report tokens, got %v", got)
	}
	if mode != mathDoubleDollar {
		t.Fatalf("mode after opening double dollar = %v, want %v", mode, mathDoubleDollar)
	}
	if got := findNakedLatinTokensWithMode(`AB=CD`, &mode); len(got) != 0 {
		t.Fatalf("tokens inside double dollar should be skipped, got %v", got)
	}
	got := findNakedLatinTokensWithMode(`$$ 点 C 在直线 l 上`, &mode)
	want := []string{"C", "l"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens after double dollar close = %v, want %v", got, want)
	}
	if mode != mathNone {
		t.Fatalf("mode after closing double dollar = %v, want %v", mode, mathNone)
	}
}

func TestListAndUnitLayoutScans(t *testing.T) {
	if !containsBadSubnumFullwidth(`（1）已知 \(\lg 2=0.3010\)，求 \(\lg 35\).`) {
		t.Fatal("fullwidth subquestion label in stem should be reported")
	}
	if !containsBadSubnumFullwidth(`（a）证明结论成立.`) {
		t.Fatal("letter subquestion label in stem should be reported")
	}
	if containsBadSubnumFullwidth(`图（1）表示平均气温，图（2）表示用电量.`) {
		t.Fatal("figure references should not be reported as subquestion labels")
	}
	if containsBadSubnumFullwidth(`已知韦恩（Venn）图如图所示.`) {
		t.Fatal("parenthesized words should not be reported as subquestion labels")
	}
	if containsBadSubnumFullwidth(`\item 在（2）的条件下求最值.`) {
		t.Fatal("subquestion references should not be reported as labels")
	}
	if containsBadSubnumFullwidth(`若 \(a\) 取（2）中确定的范围内的最小整数，求最大项.`) {
		t.Fatal("subquestion references after verbs should not be reported as labels")
	}
	if containsBadSubnumDun(`从条件（1）、条件（2）中选择一个.`) {
		t.Fatal("condition references should not be reported as dun subquestion labels")
	}
	if !containsInlineSubquestionList(`已知函数 \(f(x)\). （1）求最小正周期；（2）求最大值.`) {
		t.Fatal("inline subquestion list should be reported")
	}
	if containsInlineSubquestionList(`已知函数 \(f(x)\).\begin{enumerate}\item 求最小正周期；\item 求最大值.\end{enumerate}`) {
		t.Fatal("enumerate subquestion list should not be reported")
	}
	if !containsInlineConditionList(`关于函数 \(f(x)\)，有下列命题 \(\circled{1}\) 正确；\(\circled{2}\) 错误.`) {
		t.Fatal("inline circled condition list should be reported")
	}
	if containsInlineConditionList(`已知两个圆：\(x^2+y^2=1\)\circled{1} 与 \(x^2+(y-3)^2=1\)\circled{2}，则由\circled{1}式减去\circled{2}式可得对称轴方程.`) {
		t.Fatal("equation labels should not be reported as inline condition lists")
	}
	if containsInlineConditionList(`关于函数 \(f(x)\)，有下列命题：\begin{circlelist}\item 正确；\item 错误.\end{circlelist}`) {
		t.Fatal("circlelist condition list should not be reported")
	}
	if containsInlineChoiceOption(`\begin{circlelist}\item \(A \subseteq B\)；\item \(A = B\).\end{circlelist}`) {
		t.Fatal("circlelist items should not be reported as inline choices")
	}
	if containsInlineChoiceOption(`已知事件 \(A,B\) 相互独立，\(P(A)=\frac12\)，\(P(B)=\frac12\).`) {
		t.Fatal("math labels A/B should not be reported as inline choices")
	}
	if !containsInlineChoiceOption(`下列判断正确的是（A）正确（B）错误`) {
		t.Fatal("inline text choice labels should be reported")
	}
	if !containsUnitFillBlankLayout(`侧面积是 \(\mathrm{cm}^2\)\fillinblank{}.`) {
		t.Fatal("unit before fillinblank should be reported")
	}
	if !containsUnitFillBlankLayout(`侧面积为 \(\mathrm{cm}^2\) \fillinblank{}.`) {
		t.Fatal("spaced unit before fillinblank should be reported")
	}
	if containsUnitFillBlankLayout(`侧面积是 \fillinblank{}\(\mathrm{cm}^2\).`) {
		t.Fatal("unit after fillinblank should not be reported")
	}
	if containsUnitFillBlankLayout(`侧棱长为 \(3\mathrm{cm}\)，底面边长为 \(4\mathrm{cm}\) 的正四棱锥的体积为 \fillinblank{}\(\mathrm{cm}^3\).`) {
		t.Fatal("earlier units in the sentence should not be reported when answer unit follows the blank")
	}
	if containsUnitFillBlankLayout(`若直线垂直，则 \(m = \) \fillinblank{}.`) {
		t.Fatal("variable m before fillinblank should not be mistaken for a unit")
	}
	if containsUnitFillBlankLayout(`已知 \(\sin^{2}\gamma = 1\)，最大值等于 \fillinblank{}.`) {
		t.Fatal("tex command text should not be mistaken for a unit")
	}
	if containsFillBlankMisuse(`方程的根 \(x\approx\fillinblank{}\).`) {
		t.Fatal("command before fillinblank should not be reported as adjacent Latin text")
	}
	if containsFillBlankMisuse(`\item\fillinblank{}；`) {
		t.Fatal("item command before fillinblank should not be reported as adjacent Latin text")
	}
	if !containsFillBlankSpacing(`离心率为 \fillinblank{}.`) {
		t.Fatal("space before fillinblank should be reported")
	}
	if !containsFillBlankSpacing(`离心率为\hfill\fillinblank{}.`) {
		t.Fatal("hfill before fillinblank should be reported")
	}
	if containsFillBlankSpacing(`离心率为\fillinblank{}.`) {
		t.Fatal("adjacent fillinblank should not be reported")
	}
	if !containsBareUnitText(`底面边长为 4 cm，侧面积为 3cm^2`) {
		t.Fatal("bare text units should be reported")
	}
	if containsBareUnitText(`设斜率为 k，证明：2m - k 为定值.`) {
		t.Fatal("algebraic term 2m should not be mistaken for a unit")
	}
	if !containsNumberUnitWithoutSpace(`生产一件产品 \(A\) 需要甲材料 \(1.5\text{kg}\).`) {
		t.Fatal("number followed by text unit without a space should be reported")
	}
	if !containsNumberUnitWithoutSpace(`底面边长为 \(4\mathrm{cm}\).`) {
		t.Fatal("number followed by math roman unit without a space should be reported")
	}
	if containsNumberUnitWithoutSpace(`生产一件产品 \(A\) 需要甲材料 \(1.5\text{ kg}\).`) {
		t.Fatal("text unit with an internal leading space should not be reported")
	}
	if containsNumberUnitWithoutSpace(`年收获量至少为 \(48 \mathrm{~kg}\).`) {
		t.Fatal("math roman unit with an explicit preceding space should not be reported")
	}
	if containsNumberUnitWithoutSpace(`若 \(x \geqslant -2\) 时，\(f(x) \leqslant kg(x)\).`) {
		t.Fatal("kg as an algebraic product or function should not be reported")
	}
}

func TestContainsSolutionMarkerBoundaries(t *testing.T) {
	for _, line := range []string{
		`解：设 \(x=1\).`,
		`（1）解：设 \(x=1\).`,
		`\item 解：设 \(x=1\).`,
	} {
		if !containsSolutionMarker(line) {
			t.Fatalf("solution marker should be reported for %q", line)
		}
	}
	for _, line := range []string{
		`二、求下列方程的通解：`,
		`因式分解：\(x^2-1\)。`,
	} {
		if containsSolutionMarker(line) {
			t.Fatalf("solution marker false positive for %q", line)
		}
	}
}

func TestScanFileReportsSolutionSubquestionMissingParagraph(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{solution}\n" +
		"（1）由题意得\n" +
		"\\(AF_1+AF_2=4\\)，所以周长为 \\(6\\).\n" +
		"（2）设 \\(P(x_0,0)\\)，继续计算.\n" +
		"\n" +
		"（3）另设 \\(M(x_1,y_1)\\).\n" +
		"结论成立.（4）再分情况讨论.\n" +
		"由（2）知结论成立.\n" +
		"\\end{solution}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}

	var paragraphHits []hit
	for _, h := range hits {
		if h.category == "solution_subquestion_missing_paragraph" {
			paragraphHits = append(paragraphHits, h)
		}
	}
	if len(paragraphHits) != 2 {
		t.Fatalf("solution_subquestion_missing_paragraph hits = %#v, want exactly two", paragraphHits)
	}
	if paragraphHits[0].line != 4 {
		t.Fatalf("solution paragraph hit line = %d, want 4", paragraphHits[0].line)
	}
	if paragraphHits[1].line != 7 {
		t.Fatalf("solution inline paragraph hit line = %d, want 7", paragraphHits[1].line)
	}
}

func TestScanFileReportsInlineTexDrawingEnvironment(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"如图.\n" +
		"\\begin{tikzpicture}\n" +
		"\\draw (0,0) -- (1,0);\n" +
		"\\end{tikzpicture}\n" +
		"\\texfigure{img_repaint/2099/sample/q1_fig1.tex}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}

	var drawingHits []hit
	for _, h := range hits {
		if h.category == "inline_tex_drawing_environment" {
			drawingHits = append(drawingHits, h)
		}
	}
	if len(drawingHits) != 1 {
		t.Fatalf("inline_tex_drawing_environment hits = %#v, want exactly one", drawingHits)
	}
	if drawingHits[0].line != 3 {
		t.Fatalf("inline tex drawing line = %d, want 3", drawingHits[0].line)
	}
}

func TestScanFileReportsTextWrappedNumericInterval(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"相关系数在（\\( -1,0 \\)）、（\\( 0,1 \\)）、（\\( 1,2 \\)）哪个区间内？\n" +
		"正确写法为 \\((-1,0)\\)、\\((0,1)\\)、\\((1,2)\\).\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}

	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}

	var intervalHits []hit
	for _, h := range hits {
		if h.category == "text_wrapped_numeric_interval" {
			intervalHits = append(intervalHits, h)
		}
	}
	if len(intervalHits) != 1 {
		t.Fatalf("text_wrapped_numeric_interval hits = %#v, want exactly one", intervalHits)
	}
	if intervalHits[0].line != 2 {
		t.Fatalf("text-wrapped interval hit line = %d, want 2", intervalHits[0].line)
	}
}

func TestScanFileReportsBareNumericIntervalLists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"成绩分组区间是：[40,50)，[50,60), [60,70), [70,80), [80,90), [90,100].\n" +
		"单个 [1,2)；坐标 (1,2)；公式 \\([1,2), [2,3)\\)。\n" +
		"\\foo{[1,2), [2,3)} img/[1,2),[2,3).\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var bare []hit
	for _, h := range hits {
		if h.category == "text_bare_interval_list" {
			bare = append(bare, h)
		}
	}
	if len(bare) != 1 || bare[0].line != 2 {
		t.Fatalf("text_bare_interval_list hits = %#v, want one hit on line 2", bare)
	}
}

func TestScanFileReportsBareNumericIntervalListsWithFullwidthLeftAndEllipsisComma(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"分组区间为 [1,2)，…，[3,4).\n" +
		"分组区间为 ［1,2），［2,3］。\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var bare []hit
	for _, h := range hits {
		if h.category == "text_bare_interval_list" {
			bare = append(bare, h)
		}
	}
	if len(bare) != 2 {
		t.Fatalf("text_bare_interval_list hits = %#v, want one hit per interval-list line", bare)
	}
}

func TestContainsTextBareNumericIntervalListProtectsSingleAndObjects(t *testing.T) {
	for _, line := range []string{
		`单个 [1,2)`,
		`坐标 (1,2) 与函数 f(1,2) 及集合 {1,2}`,
		`公式 \([1,2), [2,3)\)`,
		`\foo{[1,2), [2,3)}`,
		`img/[1,2),[2,3).`,
	} {
		mode := mathNone
		if containsTextBareNumericIntervalList(line, &mode) {
			t.Fatalf("containsTextBareNumericIntervalList(%q) = true, want false", line)
		}
	}
	if mode := mathNone; !containsTextBareNumericIntervalList(`列表 [1,2), [2,3]`, &mode) {
		t.Fatal("expected bare numeric interval list hit")
	}
}

func TestContainsOldTrigSymbol(t *testing.T) {
	tests := []string{
		`\operatorname{tg}x`,
		`\operatorname{ig}x`,
		`ctgA+\operatorname{arcig}x`,
		`arctg x`,
		`cig B`,
	}
	for _, tt := range tests {
		if !containsOldTrigSymbol(tt) {
			t.Fatalf("containsOldTrigSymbol(%q) = false, want true", tt)
		}
	}

	for _, tt := range []string{`\tan x`, `\cot A`, `\arctan x`, `img/paper_1959/q1.png`} {
		if containsOldTrigSymbol(tt) {
			t.Fatalf("containsOldTrigSymbol(%q) = true, want false", tt)
		}
	}
}

func TestContainsExamOrganizationLine(t *testing.T) {
	hits := []string{
		`\subsection*{（一）必考题}`,
		`\subsection*{（二）选考题}`,
		`\section*{选考题}`,
		`\additionalproblemsection`,
		`\optionalproblemsection`,
		`\noindent\textbf{【选修 4-4：坐标系与参数方程】}`,
		`请考生在第 22、23 题中任选一题作答.`,
	}
	for _, line := range hits {
		if !containsExamOrganizationLine(line) {
			t.Fatalf("containsExamOrganizationLine(%q) = false, want true", line)
		}
	}

	for _, line := range []string{
		`某班有 \(50\) 名学生，其中 \(15\) 人选修 \(A\) 课程.`,
		`\section{解答题}`,
		`\section{选作题}`,
		`\begin{problem}`,
	} {
		if containsExamOrganizationLine(line) {
			t.Fatalf("containsExamOrganizationLine(%q) = true, want false", line)
		}
	}
}

func TestStandardSpecialSectionsAreAllowedAndNotOrganizationLines(t *testing.T) {
	bases := []string{"附加题", "选做题", "选作题", "选考题", "选答题", "参考题"}
	suffixes := []string{"", "：选择题", "：单选题", "：多选题", "：填空题", "：解答题"}
	for _, base := range bases {
		for _, suffix := range suffixes {
			name := base + suffix
			if !allowedSection(name) {
				t.Errorf("allowedSection(%q) = false, want true", name)
			}
			if !isSpecialProblemSection(name) {
				t.Errorf("isSpecialProblemSection(%q) = false, want true", name)
			}
			if line := `\section{` + name + `}`; containsExamOrganizationLine(line) {
				t.Errorf("containsExamOrganizationLine(%q) = true, want false", line)
			}
		}
	}
}

func TestScanFileAllowsStandardSpecialSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	var input strings.Builder
	for _, base := range []string{"附加题", "选做题", "选作题", "选考题", "选答题", "参考题"} {
		for _, suffix := range []string{"", "：选择题", "：单选题", "：多选题", "：填空题", "：解答题"} {
			input.WriteString(`\section{` + base + suffix + "}\n")
		}
	}
	if err := os.WriteFile(path, []byte(input.String()), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		if h.category == "numbered_special_section" || h.category == "exam_organization_line" {
			t.Fatalf("standard special section reported: %#v", h)
		}
	}
}

func TestSpecialSectionLegacyFormsAndOrganizationTitlesRemainReported(t *testing.T) {
	for _, line := range []string{
		`\section*{附加题}`,
		`\section*{选答题：解答题}`,
		`\subsection{参考题}`,
		`\subsection*{（一）必考题}`,
		`\section{必考题}`,
		`\section{必考部分}`,
	} {
		if !containsExamOrganizationLine(line) {
			t.Errorf("containsExamOrganizationLine(%q) = false, want true", line)
		}
	}
	for _, line := range []string{
		`本题满分 5 分，共 4 题.`,
		`答题说明：请将答案写在答题卡上.`,
	} {
		if !containsScoreNote(line) {
			t.Errorf("containsScoreNote(%q) = false, want true", line)
		}
	}
	if !containsExamOrganizationLine(`请考生在第 22、23 题中任选一题作答.`) {
		t.Fatal("正文选考导语 should be reported")
	}
	for _, name := range []string{"必考题", "必考部分", "选作题：判断题"} {
		if allowedSection(name) {
			t.Errorf("allowedSection(%q) = true, want false", name)
		}
	}
}

func TestScanFileSkipsExamDisplayMathBodies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{solution}\n" +
		"\\examdisplaycases{g(x)=}{\n" +
		"-4, & x<-\\frac{3}{2},\\\\\n" +
		"}\n" +
		"已知 \\(z\\) 为复数, 则成立.\n" +
		"\\end{solution}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		if h.category == "bare_negative_number_solution" || h.category == "text_halfwidth_comma_solution" && h.line == 3 {
			t.Fatalf("custom display math body should be skipped, got hit %#v", h)
		}
	}
}

func TestScanFileSkipsStandardDisplayMathBodies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{solution}\n" +
		"\\begin{align*}\n" +
		"x_1&=\\frac{-7\\pm\\sqrt{145}}{4},\\\\\n" +
		"A'B'^2&=\\frac{m^2+n^2}{(m+n)^2}.\n" +
		"\\end{align*}\n" +
		"\\end{solution}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		switch h.category {
		case "bare_negative_number_solution", "bare_unit_text_solution", "naked_latin_math":
			t.Fatalf("display math body should not produce %s hit: %#v", h.category, h)
		}
	}
}

func TestScanFileSkipsMultilineInlineMathAndFontCommands(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{solution}\n" +
		"\\(p_j\\log_2 p_j+p_{2m+1-j}\\log_2 p_{2m+1-j}\n" +
		"+p_k\\log_2 p_k\\)\n" +
		"\\bfseries\\zihao{-4}参考题：（由考生选作，25岁以上的考生必作）\n" +
		"\\end{solution}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		switch h.category {
		case "bare_unit_text_solution", "bare_negative_number_solution", "naked_latin_math":
			t.Fatalf("math/font command line should not produce %s hit: %#v", h.category, h)
		}
	}
}

func TestScanFileSkipsLayoutCommandFalsePositives(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"\\begin{enumerate}[label=（\\arabic*）,leftmargin=*]\n" +
		"\\draw[->] (-0.15,0) -- (3.1,0) node[right] {\\(x\\)};\n" +
		"(0,1) (0.35,1.72) (0.95,0.1) (1.55,-1.8) (2.22,-0.05) (2.82,1.05)\n" +
		"\\begin{minipage}{9.3cm}\n" +
		"\\end{minipage}\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		switch h.category {
		case "text_halfwidth_comma", "text_halfwidth_punct", "bare_negative_number", "bare_unit_text", "naked_latin_math":
			t.Fatalf("layout command should not produce %s hit: %#v", h.category, h)
		}
	}
}

func TestScanFileDoesNotTreatProblemPrefixMacroAsProblem(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"题干文字.\n" +
		"\\makebox[\\linewidth][r]{\\problemconsumeinlineblockprefix\\originalincludegraphics[width=5.6cm]{source/a.pdf}}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	for _, h := range hits {
		switch h.category {
		case "bare_unit_text", "naked_latin_math":
			t.Fatalf("problem prefix macro should not produce %s hit: %#v", h.category, h)
		}
	}
}

func TestScanFileReportsOldProblemCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\chapter{测试卷}\n\n" +
		"\\problem\n" +
		"旧题目命令.\n\n" +
		"\\begin{problem}\n" +
		"环境写法.\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var oldProblemHits []hit
	for _, h := range hits {
		if h.category == "old_problem_command" {
			oldProblemHits = append(oldProblemHits, h)
		}
	}
	if len(oldProblemHits) != 1 {
		t.Fatalf("old_problem_command hits = %#v, want exactly one", oldProblemHits)
	}
	if oldProblemHits[0].line != 3 {
		t.Fatalf("old problem hit line = %d, want 3", oldProblemHits[0].line)
	}
}

func TestScanFileReportsFigureBeforeProblemText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/2012/zhejiang_liberal/q20_fig1.png}\n\n" +
		"如图，在四棱柱 \\(ABCD-A_1B_1C_1D_1\\) 中，求证.\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"如图，在四棱柱 \\(ABCD-A_1B_1C_1D_1\\) 中，求证.\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/ok.png}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var figureHits []hit
	for _, h := range hits {
		if h.category == "figure_before_problem_text" {
			figureHits = append(figureHits, h)
		}
	}
	if len(figureHits) != 1 {
		t.Fatalf("figure_before_problem_text hits = %#v, want exactly one", figureHits)
	}
	if figureHits[0].line != 2 {
		t.Fatalf("figure hit line = %d, want 2", figureHits[0].line)
	}
}

func TestContainsDisplayMathDoesNotFlagInlineAligned(t *testing.T) {
	if containsDisplayMath(`曲线 \(C:\left\{\begin{aligned}x&=1,\\y&=2\end{aligned}\right.\) 的焦点坐标是 \fillinblank{}.`) {
		t.Fatalf("inline aligned/cases-like structures should not be reported as stem display math")
	}
	if !containsDisplayMath(`已知 \[x+y=1\] 求值.`) {
		t.Fatalf("display bracket math should be reported")
	}
	if !containsDisplayMath(`\begin{align}x+y&=1\end{align}`) {
		t.Fatalf("align environment should be reported")
	}
}

func TestScanFileReportsConditionFigureBeforeSubquestions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"如图，在四棱柱 \\(ABCD-A_1B_1C_1D_1\\) 中，求证.\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/bad.png}\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）}]\n" +
		"\\item 证明结论；\n" +
		"\\item 求角度.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"如图，在四棱柱 \\(ABCD-A_1B_1C_1D_1\\) 中，求证.\n\n" +
		"\\begin{enumerate}[label={（\\arabic*）}]\n" +
		"\\item 证明结论；\n" +
		"\\item 求角度.\n" +
		"\\end{enumerate}\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/ok.png}\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"如图，函数图象满足条件，则正确的是\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/choice-stem.png}\n\n" +
		"\\choices\n" +
		"\\choiceentry{A}{正确}\n" +
		"\\choiceentry{B}{错误}\n" +
		"\\end{problem}\n\n" +
		"\\begin{problem}\n" +
		"三选一. 【A】如图，证明结论.\n" +
		"\\begin{enumerate}[label={（\\arabic*）}]\n" +
		"\\item 证明结论；\n" +
		"\\item 求角度.\n" +
		"\\end{enumerate}\n\n" +
		"\\bitmapfigure[max width=0.6\\linewidth]{img/option-a.png}\n\n" +
		"【B】已知曲线，求参数.\n" +
		"\\begin{enumerate}[label={（\\arabic*）}]\n" +
		"\\item 求参数；\n" +
		"\\item 求面积.\n" +
		"\\end{enumerate}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	var figureHits []hit
	for _, h := range hits {
		if h.category == "condition_figure_before_subquestions" {
			figureHits = append(figureHits, h)
		}
	}
	if len(figureHits) != 1 {
		t.Fatalf("condition_figure_before_subquestions hits = %#v, want exactly one", figureHits)
	}
	if figureHits[0].line != 4 {
		t.Fatalf("condition figure hit line = %d, want 4", figureHits[0].line)
	}
}

func TestEnvironmentStructuralSplits(t *testing.T) {
	_, zone := splitStemLine(`\begin{answer}`)
	if zone == nil || *zone != zoneAnswer {
		t.Fatalf("begin answer split = %v, want zoneAnswer", zone)
	}
	_, zone = splitStemLine(`\begin{solution}`)
	if zone == nil || *zone != zoneSolution {
		t.Fatalf("begin solution split = %v, want zoneSolution", zone)
	}
	_, zone = splitStemLine(`\end{problem}`)
	if zone == nil || *zone != zoneOther {
		t.Fatalf("end problem split = %v, want zoneOther", zone)
	}
}

func TestFormatHitsJSONLIncludesMachineReadableZone(t *testing.T) {
	hits := []hit{
		{category: "stem_display_math", zone: "problem", path: "content/2000/guangdong.tex", line: 17, text: `\[\cos x=1\]`},
		{category: "text_halfwidth_punct_solution", zone: "solution", path: "content/2000/guangdong.tex", line: 18, text: `证明: 成立.`},
	}

	out, err := formatHitsJSONL(hits)
	if err != nil {
		t.Fatalf("formatHitsJSONL returned error: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("JSONL line count = %d, want 2: %q", len(lines), out)
	}

	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
		t.Fatalf("first JSONL row is invalid JSON: %v", err)
	}
	if row["category"] != "stem_display_math" || row["zone"] != "problem" || row["path"] != "content/2000/guangdong.tex" {
		t.Fatalf("unexpected first JSONL row: %#v", row)
	}
}

func TestScanFileReportsStructuredMathLayoutResidues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"约束条件 \\(\\left\\{\\begin{array}{l}x+y\\leqslant 5, \\\\ x\\geqslant 0\\end{array}\\right.\\).\n" +
		"\\[\\begin{array}{c|cc}X&1&2\\\\\\hline P&p&q\\end{array}\\]\n" +
		"函数 \\(f(x)=\\begin{cases}x^2,x\\leqslant 0,-x^2,x>0.\\end{cases}\\).\n" +
		"行列式 \\(\\left|\\begin{array}{cc}a&b\\\\c&d\\end{array}\\right|\\).\n" +
		"孤立结束环境 \\end{array}\n" +
		"同源码行系统 \\(\\begin{cases}x=1,\\\\y=2.\\end{cases}\\).\n" +
		"合法系统 \\(\\begin{cases}\nx=1,\\\\\ny=2.\n\\end{cases}\\).\n" +
		"\\begin{center}\\begin{tabular}{c|cc}\\(X\\)&\\(1\\)&\\(2\\)\\\\\\hline\\end{tabular}\\end{center}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, h := range hits {
		counts[h.category]++
	}
	if counts["array_environment"] != 7 {
		t.Fatalf("array_environment hits = %d, want 7; all hits=%#v", counts["array_environment"], hits)
	}
	if counts["cases_missing_row_break"] != 1 {
		t.Fatalf("cases_missing_row_break hits = %d, want 1; all hits=%#v", counts["cases_missing_row_break"], hits)
	}
	if counts["cases_rows_same_source_line"] != 1 {
		t.Fatalf("cases_rows_same_source_line hits = %d, want 1; all hits=%#v", counts["cases_rows_same_source_line"], hits)
	}
}

func TestScanFileReportsUncontrolledFigureMacrosAndOptionLetterMath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "\\begin{problem}\n" +
		"正文后\\bitmapinclude{img/a.png}\n" +
		"\\begin{figure}[h]\\includegraphics{img/b.png}\\captionof{figure}{}\\end{figure}\n" +
		"故选\\(A\\)。\n" +
		"\\examfiguregroup{img/c.png}{\\bitmapinclude{img/c.png}}\n" +
		"\\end{problem}\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, h := range hits {
		counts[h.category]++
	}
	if counts["low_level_figure_macro"] != 1 || counts["raw_includegraphics"] != 1 || counts["raw_figure_environment"] != 1 || counts["manual_figure_caption"] != 1 {
		t.Fatalf("figure macro hits = %#v; all hits=%#v", counts, hits)
	}
	if counts["option_letter_in_math"] != 1 {
		t.Fatalf("option-letter hits = %#v; all hits=%#v", counts, hits)
	}
}

func TestScanFileReportsForbiddenFigureHeightLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := strings.Join([]string{
		`\bitmapfigure[height=3cm]{img/a.png}`,
		`\choicebitmap[width=3cm,max height=4cm]{img/b.png}`,
		`\bitmapfigure[max width=5cm,max totalheight=6cm]{img/c.png}`,
		`\bitmapfigure[max width=5cm]{img/valid.png}`,
		`% \bitmapfigure[max height=4cm]{img/commented.png}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "forbidden_figure_height_limit" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("forbidden_figure_height_limit hits = %d, want 3; all hits=%#v", count, hits)
	}
}

func TestScanFileReportsHiddenAutomaticFigureCaptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := strings.Join([]string{
		`\captionsetup[figure]{labelformat=empty,labelsep=none}`,
		`\captionsetup{textformat=empty}`,
		`\captionsetup[figure]{`,
		`  labelformat=empty,`,
		`  labelsep=none`,
		`}`,
		`\captionsetup[table]{labelformat=empty,labelsep=none}`,
		`% \captionsetup[figure]{labelformat=empty}`,
		`% \captionsetup[figure]{`,
		`%   labelformat=empty`,
		`% }`,
	}, "\n")
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "hidden_automatic_figure_caption" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("hidden_automatic_figure_caption hits = %d, want 3; all hits=%#v", count, hits)
	}
}

func TestScanFileReportsExtraLowLevelFigureCloser(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := strings.Join([]string{
		`\bitmapfigure[max width=3cm]{img/a.png}}`,
		`\texfigure{img/a.tex}}`,
		`\sourcefigure{source/a.pdf}}`,
		`\examfiguregroup{caption}{\bitmapinclude{img/a.png}}}`,
		`\bitmapfigure{img/valid.png}`,
		`\solutionfigure{\bitmapfigure{img/marker.png}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "extra_low_level_figure_closer" {
			count++
		}
	}
	if count != 4 {
		t.Fatalf("extra_low_level_figure_closer hits = %d, want 4; all=%#v", count, hits)
	}
}

func TestScanFileReportsInvalidTemperatureUnit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := "温度为 \\(8^\\circC\\)，标准写法为 \\(8^{\\circ}\\mathrm{C}\\)。% \\circC\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "invalid_temperature_unit" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("invalid_temperature_unit hits = %d, want 1; all=%#v", count, hits)
	}
}

func TestScanFileReportsDoubledEnvironmentCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := strings.Join([]string{
		`\\begin{answer}A\\end{answer}`,
		`\begin{answer}B\end{answer}`,
		`\\\begin{answer}C\\\end{answer}`,
		`% \\begin{answer}ignored\\end{answer}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, h := range hits {
		if h.category == "doubled_environment_command" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("doubled_environment_command hits = %d, want 1; all=%#v", count, hits)
	}
}

func TestScanOptionLetterDoesNotFlagMathematicalVariables(t *testing.T) {
	if hit := scanOptionLetterUsage("sample.tex", 1, `设点 A，B，C 为顶点，矩阵 \mathrm{A}x=b。`); hit != nil {
		t.Fatalf("mathematical letters should not be flagged: %#v", hit)
	}
	if hit := scanOptionLetterUsage("sample.tex", 2, `答案为 \text{A}`); hit == nil || hit.category != "option_letter_redundant_math" {
		t.Fatalf("explicit answer letter should be flagged: %#v", hit)
	}
}

func TestScanSolutionFigureUsage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tex")
	input := strings.Join([]string{
		`\begin{solution}`,
		`\solutionfigure{\bitmapfigure[max width=3cm]{img/a.png}}`,
		`\bitmapfigure[max width=3cm]{img/b.png}`,
		`\solutionfigure{\bitmapinlinefigure[0.4\linewidth]{img/c.png}}`,
		`\solutionfigure{\solutionfigure{\bitmapfigure{img/d.png}}}`,
		`\end{solution}`,
		`\solutionfigure{\texfigure{img/e.tex}}`,
		`\begin{answer}`,
		`\sourcefigure[float=inline]{source/a.pdf}`,
		`\end{answer}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(input), 0644); err != nil {
		t.Fatal(err)
	}
	var hits []hit
	if err := scanFile(path, &hits); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, h := range hits {
		counts[h.category]++
	}
	for category, want := range map[string]int{
		"solution_figure_naked":               1,
		"solution_figure_marker_malformed":    1,
		"solution_figure_marker_nested":       1,
		"solution_figure_marker_outside_body": 1,
	} {
		if counts[category] != want {
			t.Fatalf("%s hits = %d, want %d (all=%v)", category, counts[category], want, counts)
		}
	}
}

func TestCasesUseCompactIntercolumnGlue(t *testing.T) {
	path := "styles.tex"
	if _, err := os.Stat(path); err != nil {
		path = filepath.Join("..", "..", "styles.tex")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `\array{@{}l@{\quad}l@{}}`) {
		t.Fatal("cases intercolumn glue must not retain trailing \\quad")
	}
	if !strings.Contains(string(data), `\array{@{}l@{\enspace}l@{}}`) {
		t.Fatal("cases intercolumn glue declaration missing compact \\enspace")
	}
}

// Keep the visual-continuity contract mechanically visible even though the
// final placement is verified by the isolated TeX fixture in tmp/.
func TestSolutionFigureSlicesRemainContinuous(t *testing.T) {
	path := "styles.tex"
	if _, err := os.Stat(path); err != nil {
		path = filepath.Join("..", "..", "styles.tex")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	styles := string(data)
	for _, want := range []string{
		"examanswermarkerfirst/.style",
		"examanswermarkermiddle/.style",
		"examanswermarkerlast/.style",
		"examanswermarkerfigure/.style",
		"bottomrule=0pt",
		"toprule=0pt",
		"sharp corners",
		"boxsep=0.5pt",
		"after skip=0.1em",
		"\\global\\exam@marker@floatcontexttrue",
		"\\global\\intextsep=0pt",
		"\\global\\textfloatsep=0pt",
		"\\global\\floatsep=0pt",
		"\\global\\floatsep=\\exam@marker@savedfloatsep",
		"\\csname examfigure@markertopfloat@\\number\\@currbox\\endcsname",
		"\\def\\examfigure@tracked@comflelt#1",
		"\\ifexamfigure@lasttopmarker\\else\\vskip\\textfloatsep\\fi",
		"\\exam@marker@endfloatglue",
		"\\exam_marker_if_segment_blank:n",
		"\\tl_set:Nn \\l_tmpa_tl {##1}",
		"\\tl_remove_all:Nn \\l_tmpa_tl {\\par}",
		"\\exam_marker_if_segment_blank:nTF {#2}",
	} {
		if !strings.Contains(styles, want) {
			t.Errorf("styles.tex missing solutionfigure continuity guard %q", want)
		}
	}
	if strings.Contains(styles, "sharp corners=north") || strings.Contains(styles, "sharp corners=south") {
		t.Error("directional sharp-corner keys are unsupported by the installed tcolorbox")
	}
}

var answerEnumerateBBoxWordRE = regexp.MustCompile(`<word xMin="([0-9.]+)"[^>]*>([^<]+)</word>`)
var answerEnumerateBBoxBoxRE = regexp.MustCompile(`<word xMin="([0-9.]+)" yMin="([0-9.]+)" xMax="([0-9.]+)"[^>]*>([^<]+)</word>`)

type answerEnumerateBBox struct {
	xMin float64
	yMin float64
	xMax float64
	text string
}

// Removing the answer-local enumerate override must break this test: answer
// continuation lines would become hanging-list text again, and nested labels
// would no longer run into their parent labels as ordinary prose.
func TestAnswerEnumerateUsesProseParagraphLayout(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "styles.tex")); err != nil {
		repo, err = os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
	}

	tmpRoot := filepath.Join(repo, "tmp")
	if err := os.MkdirAll(tmpRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp(tmpRoot, "answer-enumerate-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	tex := filepath.Join(tmp, "answer_enumerate_layout.tex")
	source := `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\pagestyle{empty}
\begin{document}
\chapter{测试}
\begin{solution}
\begin{enumerate}
\item 甲
\item
\begin{enumerate}
\item 乙
\item 丙
\item[NESTANCHOR]\hspace{6pt}丁
\end{enumerate}
\item\hspace{6pt}\texttt{WRAPSTART} 一二三四五六七八九十\linebreak WRAPCONT
\item 段首

PARAANCHOR
\end{enumerate}

\noindent FLUSHANCHOR
\end{solution}

\begin{answer}
\begin{enumerate}[itemsep=9em,topsep=9em]
\item 戊
\item
\begin{enumerate}
\item 己
\item 庚
\end{enumerate}
\end{enumerate}
\end{answer}

\begin{answer}
手写间距对照：\par
\indent（9）（v）GAPREFERENCE
\end{answer}

\begin{problem}
框外枚举保持原样：
\begin{enumerate}
\item\hspace{6pt}\texttt{OUTSTART} 一二三四五六七八九十\linebreak OUTCONT
\end{enumerate}
\end{problem}
\end{document}
`
	if err := os.WriteFile(tex, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("xelatex", "-interaction=nonstopmode", "-halt-on-error", "-output-directory", tmp, tex)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("answer enumerate fixture failed: %v\n%s", err, out)
	}

	pdf := filepath.Join(tmp, "answer_enumerate_layout.pdf")
	layoutPath := filepath.Join(tmp, "answer_enumerate_layout.txt")
	cmd = exec.Command("pdftotext", "-layout", pdf, layoutPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pdftotext -layout failed: %v\n%s", err, out)
	}
	layoutBytes, err := os.ReadFile(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	layout := string(layoutBytes)
	for _, want := range []string{
		"【解析】（1）甲",
		"（2）（i）乙",
		"（ii）丙",
		"【答案】（1）戊",
		"（2）（i）己",
		"（ii）庚",
	} {
		if !answerEnumerateLayoutHasLine(layout, want) {
			t.Errorf("layout missing adjacent answer labels %q\n--- layout ---\n%s", want, layout)
		}
	}
	if strings.Contains(layout, "itemsep") || strings.Contains(layout, "topsep") {
		t.Errorf("answer enumerate options leaked into output\n--- layout ---\n%s", layout)
	}

	bboxPath := filepath.Join(tmp, "answer_enumerate_layout.html")
	cmd = exec.Command("pdftotext", "-bbox", pdf, bboxPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pdftotext -bbox failed: %v\n%s", err, out)
	}
	bboxBytes, err := os.ReadFile(bboxPath)
	if err != nil {
		t.Fatal(err)
	}
	words := answerEnumerateWordXPositions(string(bboxBytes))
	boxes := answerEnumerateWordBoxes(string(bboxBytes))
	x := func(word string) float64 {
		t.Helper()
		positions := words[word]
		if len(positions) != 1 {
			t.Fatalf("want one bbox for %s, got %v\n--- bbox ---\n%s", word, positions, bboxBytes)
		}
		return positions[0]
	}
	near := func(left, right string, tolerance float64) {
		t.Helper()
		if delta := math.Abs(x(left) - x(right)); delta > tolerance {
			t.Errorf("%s and %s x positions differ by %.3fpt", left, right, delta)
		}
	}

	if delta := x("WRAPSTART") - x("WRAPCONT"); delta < 5 {
		t.Errorf("answer continuation is still hanging: WRAPSTART-WRAPCONT=%.3fpt", delta)
	}
	near("WRAPCONT", "FLUSHANCHOR", 1.5)
	if indent := x("PARAANCHOR") - x("FLUSHANCHOR"); indent < 15 || indent > 35 {
		t.Errorf("item-internal paragraph indent = %.3fpt, want ordinary 2em", indent)
	}
	near("NESTANCHOR", "PARAANCHOR", 1.5)
	if gap := x("OUTSTART") - x("OUTCONT"); gap < 4.5 || gap > 7.5 {
		t.Errorf("outside enumerate lost hanging layout: explicit 6pt gap measured %.3fpt", gap)
	}
	referenceGaps := answerEnumerateAdjacentGaps(boxes, "（9）", "（v）")
	if len(referenceGaps) != 1 {
		t.Fatalf("want one manual nested-label gap, got %v", referenceGaps)
	}
	for _, gap := range answerEnumerateAdjacentGaps(boxes, "（2）", "（i）") {
		if delta := math.Abs(gap - referenceGaps[0]); delta > 1.5 {
			t.Errorf("nested labels add horizontal space: gap %.3fpt, manual adjacency %.3fpt", gap, referenceGaps[0])
		}
	}
}

func answerEnumerateWordXPositions(bbox string) map[string][]float64 {
	positions := make(map[string][]float64)
	for _, match := range answerEnumerateBBoxWordRE.FindAllStringSubmatch(bbox, -1) {
		x, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			panic(fmt.Sprintf("parse bbox xMin %q: %v", match[1], err))
		}
		positions[match[2]] = append(positions[match[2]], x)
	}
	return positions
}

func answerEnumerateLayoutHasLine(layout, want string) bool {
	for _, line := range strings.Split(layout, "\n") {
		compact := strings.NewReplacer(" ", "", "\t", "").Replace(line)
		if strings.Contains(compact, want) {
			return true
		}
	}
	return false
}

func answerEnumerateWordBoxes(bbox string) []answerEnumerateBBox {
	var boxes []answerEnumerateBBox
	for _, match := range answerEnumerateBBoxBoxRE.FindAllStringSubmatch(bbox, -1) {
		values := make([]float64, 3)
		for i := range values {
			value, err := strconv.ParseFloat(match[i+1], 64)
			if err != nil {
				panic(fmt.Sprintf("parse bbox value %q: %v", match[i+1], err))
			}
			values[i] = value
		}
		boxes = append(boxes, answerEnumerateBBox{xMin: values[0], yMin: values[1], xMax: values[2], text: match[4]})
	}
	return boxes
}

func answerEnumerateAdjacentGaps(boxes []answerEnumerateBBox, left, right string) []float64 {
	var gaps []float64
	for _, leftBox := range boxes {
		if leftBox.text != left {
			continue
		}
		for _, rightBox := range boxes {
			if rightBox.text == right && math.Abs(leftBox.yMin-rightBox.yMin) < 0.1 {
				gaps = append(gaps, rightBox.xMin-leftBox.xMax)
			}
		}
	}
	return gaps
}

func findNakedLatinTokens(line string) []string {
	mode := mathNone
	return findNakedLatinTokensWithMode(line, &mode)
}

func findNakedLatinTokensWithMode(line string, mode *mathMode) []string {
	if !latinScanAllowed(line) {
		return nil
	}
	var tokens []string
	scanLineOutsideMath(line, mode, func(token string, prior string, after string) {
		if canScanLatin(prior, after, token) {
			tokens = append(tokens, token)
		}
	})
	return tokens
}

package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestFigureFloatOrder compiles the real styles.tex and bitmapfigure macro.
// It catches the regression where an answer-mode condition figure is emitted
// at the top of the page before its own section/question stem, while retaining
// the intended in-place and next-page-top placement modes.
func TestFigureFloatOrder(t *testing.T) {
	repo := figureFloatRepoRoot(t)
	out, err := os.MkdirTemp(filepath.Join(repo, "tmp"), "figure_float_order_regression-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(out) })

	answerFixture := filepath.Join(out, "answer_order.tex")
	prefix := strings.Join([]string{
		"content/2009/new_curriculum_science.tex",
		"content/2009/new_curriculum_liberal.tex",
		"content/2009/syllabus_paper_1_science.tex",
		"content/2009/syllabus_paper_1_liberal.tex",
		"content/2009/syllabus_paper_2_science.tex",
		"content/2009/syllabus_paper_2_liberal.tex",
		"content/2009/beijing_science.tex",
		"content/2009/beijing_liberal.tex",
		"content/2009/tianjin_science.tex",
		"content/2009/tianjin_liberal.tex",
		"content/2009/liaoning_science.tex",
		"content/2009/liaoning_liberal.tex",
		"content/2009/shanghai_science.tex",
		"content/2009/shanghai_liberal.tex",
		"content/2009/shanghai_spring.tex",
	}, "}\n\\input{")
	answerBody := `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswertrue
\tallpagefalse
\begin{document}
\input{` + prefix + `}
\end{document}`

	writeFigureFloatFixture(t, answerFixture, answerBody)
	answerPDF := compileFigureFloatFixture(t, repo, answerFixture, out)
	answerText := pdfText(t, answerPDF)
	assertAnswerFigurePages(t, answerText)

	compactFixture := filepath.Join(out, "answer_compact.tex")
	writeFigureFloatFixture(t, compactFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswertrue
\tallpagefalse
\begin{document}
\chapter{Compact answer float}
\section{解答题}
\vspace*{0.72\textheight}
\begin{problem}
COMPACT-STEM 页尾题干后条件图应延后到下一页，解析标记仍回填题干页。
\bitmapfigure[max width=0.38\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
\end{problem}
\begin{solution}
COMPACT-SOLUTION 一行短解析。
\end{solution}
\end{document}
`)
	compactText := pdfText(t, compileFigureFloatFixture(t, repo, compactFixture, out))
	assertCompactAnswerPages(t, compactText)

	explicitNewpageFixture := filepath.Join(out, "explicit_newpage.tex")
	writeFigureFloatFixture(t, explicitNewpageFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswertrue
\tallpagefalse
\begin{document}
\chapter{Explicit newpage float}
\section{解答题}
\vspace*{0.84\textheight}
\begin{problem}
EXPLICIT-STEM 页尾题干后条件图，显式换页后解析仍须位于题图之后。
\bitmapfigure[max width=0.38\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
\end{problem}
\newpage
\begin{solution}
EXPLICIT-SOLUTION 显式换页后的短解析。
\end{solution}
\end{document}
`)
	explicitText := pdfText(t, compileFigureFloatFixture(t, repo, explicitNewpageFixture, out))
	assertExplicitNewpagePages(t, explicitText)

	consumeBeforeTcbFixture := filepath.Join(out, "consume_before_tcb.tex")
	writeFigureFloatFixture(t, consumeBeforeTcbFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswertrue
\tallpagefalse
\begin{document}
\chapter{Float consumed before tcolorbox}
\section{解答题}
\vspace*{0.84\textheight}
\begin{problem}
CONSUME-STEM 页尾题干后条件图，解析跨页时由输出例程在新页页首消费。
\bitmapfigure[max width=0.38\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
\end{problem}
\begin{solution}
CONSUME-SOLUTION 解析跨页时浮图已经在页首消费，解析不得覆盖图。\par
\newcount\consumecount
\consumecount=0
\loop
\ifnum\consumecount<40
CONSUME-SOLUTION-LINE \the\consumecount. 这是一段可分页的解析文字，用于覆盖连续分页状态。\par
\advance\consumecount by 1
\repeat
CONSUME-SOLUTION-END
\end{solution}
\end{document}
`)
	consumeText := pdfText(t, compileFigureFloatFixture(t, repo, consumeBeforeTcbFixture, out))
	assertConsumeBeforeTcbPages(t, consumeText)

	inPlaceFixture := filepath.Join(out, "in_place.tex")
	writeFigureFloatFixture(t, inPlaceFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswerfalse
\tallpagefalse
\begin{document}
\chapter{In-place}
\section{解答题}
\begin{problem}
STEM-INLINE 条件题干应先出现，图片在剩余空间足够时原位紧跟。
\bitmapfigure[max width=0.18\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
\texfigure[max width=0.12\linewidth]{img_repaint/2009/fujian_science/q6_fig1.tex}
\end{problem}
\end{document}
`)
	inPlaceText := pdfText(t, compileFigureFloatFixture(t, repo, inPlaceFixture, out))
	assertMarkerPage(t, inPlaceText, "STEM-INLINE", "第 1 题图", true)

	fallbackFixture := filepath.Join(out, "next_page_top.tex")
	writeFigureFloatFixture(t, fallbackFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswerfalse
\tallpagefalse
\begin{document}
\chapter{Next-page top}
\section{解答题}
\vspace*{0.72\textheight}
\begin{problem}
STEM-FALLBACK 条件题干先占据本页末端，图片空间不足时允许下一页页首。
\bitmapfigure[max width=0.38\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
FOLLOWING-CONTENT 后续短正文应继续填充当前页，而不是被图片占据。
\end{problem}
\end{document}
`)
	fallbackText := pdfText(t, compileFigureFloatFixture(t, repo, fallbackFixture, out))
	assertFallbackPages(t, fallbackText)

	stressFixture := filepath.Join(out, "synthetic_stress.tex")
	writeFigureFloatFixture(t, stressFixture, `\documentclass[12pt,oneside,UTF8]{ctexbook}
\input{styles.tex}
\showanswerfalse
\tallpagefalse
\begin{document}
\chapter{Synthetic figure stress}
\section{解答题}
\vspace*{0.62\textheight}
\begin{problem}
SYNTH-STEM-1 连续多图压力测试的第一道题干。
\bitmapfigure[max width=0.20\linewidth]{img/2009/shanghai_spring/q11_fig1.png}
SYNTH-AFTER-1 第一题图后正文。
\end{problem}
\newpage
\vspace*{0.62\textheight}
\begin{problem}
SYNTH-STEM-2 第二道题在页尾，图片高度不同。
\bitmapfigure[max width=0.30\linewidth]{img/2009/shanghai_spring/q16_fig1.png}
SYNTH-AFTER-2 第二题图后正文。
\end{problem}
\newpage
\vspace*{0.62\textheight}
\begin{problem}
SYNTH-STEM-3 第三道题继续压测，使用 TeX 图。
\texfigure[max width=0.12\linewidth]{img_repaint/2009/fujian_science/q6_fig1.tex}
SYNTH-AFTER-3 第三题图后正文。
\end{problem}
\newpage
\vspace*{0.50\textheight}
\begin{problem}
SYNTH-STEM-4 第四道题使用第三种位图高度。
\bitmapfigure[max width=0.34\linewidth]{img/2009/shanghai_spring/q19_fig1.png}
SYNTH-AFTER-4 第四题图后正文。
\end{problem}
\end{document}
`)
	stressText := pdfText(t, compileFigureFloatFixture(t, repo, stressFixture, out))
	t.Logf("synthetic pages=%d", len(strings.Split(stressText, "\f")))
	for i, page := range strings.Split(stressText, "\f") {
		if strings.Contains(page, "SYNTH-") || strings.Contains(page, "题图") {
			t.Logf("page %d: %s", i, strings.Join(strings.Fields(page), " "))
		}
	}
	assertSyntheticFigurePages(t, stressText, 4)
}

func figureFloatRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller unavailable")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func writeFigureFloatFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func compileFigureFloatFixture(t *testing.T, repo, fixture, out string) string {
	t.Helper()
	cmd := exec.Command("latexmk", "-xelatex", "-interaction=nonstopmode", "-halt-on-error", "-outdir="+out, fixture)
	cmd.Dir = repo
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("latexmk failed for %s: %v\n%s", fixture, err, output)
	}
	base := strings.TrimSuffix(filepath.Base(fixture), filepath.Ext(fixture))
	return filepath.Join(out, base+".pdf")
}

func pdfText(t *testing.T, pdf string) string {
	t.Helper()
	cmd := exec.Command("pdftotext", "-layout", pdf, "-")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("pdftotext failed for %s: %v", pdf, err)
	}
	return string(output)
}

func assertMarkerPage(t *testing.T, text, stem, caption string, samePage bool) {
	t.Helper()
	pages := strings.Split(text, "\f")
	stemPage, captionPage := -1, -1
	for i, page := range pages {
		if strings.Contains(page, stem) {
			stemPage = i
		}
		if strings.Contains(page, caption) {
			captionPage = i
		}
	}
	if stemPage < 0 || captionPage < 0 {
		t.Fatalf("markers missing: stem page=%d caption page=%d", stemPage, captionPage)
	}
	if samePage {
		if stemPage != captionPage {
			t.Fatalf("figure did not remain in place: stem page=%d caption page=%d", stemPage, captionPage)
		}
		stemOffset := strings.Index(pages[stemPage], stem)
		captionOffset := strings.Index(pages[captionPage], caption)
		if stemOffset < 0 || captionOffset < 0 || captionOffset < stemOffset {
			t.Fatalf("figure precedes stem on same page: stem offset=%d caption offset=%d", stemOffset, captionOffset)
		}
		return
	}
	if captionPage <= stemPage {
		t.Fatalf("fallback figure precedes stem: stem page=%d caption page=%d", stemPage, captionPage)
	}
}

func assertAnswerFigurePages(t *testing.T, text string) {
	t.Helper()
	pages := strings.Split(text, "\f")
	find := func(marker string) (int, int) {
		for i, page := range pages {
			if offset := strings.Index(page, marker); offset >= 0 {
				return i, offset
			}
		}
		return -1, -1
	}
	stemPage, stemOffset := find("16. 如图")
	findAfter := func(marker string) (int, int) {
		for i := stemPage; i < len(pages); i++ {
			if offset := strings.Index(pages[i], marker); offset >= 0 {
				return i, offset
			}
		}
		return -1, -1
	}
	captionPage, captionOffset := findAfter("第 16 题图")
	q16SolutionPage, q16SolutionOffset := findAfter("【解析】在 Rt")
	nextPage, nextOffset := findAfter("17. 已知数列")
	continuationPage, continuationOffset := findAfter("（2）由（1）知")
	q18Page, q18Offset := findAfter("18. 我国计划发射")
	if stemPage < 0 || captionPage < 0 || q16SolutionPage < 0 || nextPage < 0 || continuationPage < 0 || q18Page < 0 {
		t.Fatalf("answer fixture markers missing: stem=%d caption=%d q16solution=%d next=%d continuation=%d q18=%d", stemPage, captionPage, q16SolutionPage, nextPage, continuationPage, q18Page)
	}
	if captionPage == stemPage {
		if captionOffset <= stemOffset {
			t.Logf("answer page %d: %s", stemPage, strings.Join(strings.Fields(pages[stemPage]), " "))
			t.Fatalf("condition figure precedes stem on same page: stem=%d caption=%d", stemOffset, captionOffset)
		}
		return
	}
	if captionPage != stemPage+1 {
		t.Fatalf("condition figure not on stem page or immediate next page: stem=%d caption=%d", stemPage, captionPage)
	}
	if q16SolutionPage == captionPage && q16SolutionOffset <= captionOffset {
		t.Fatalf("Q16 solution precedes top condition figure: caption=%d q16solution=%d", captionOffset, q16SolutionOffset)
	}
	if nextPage == captionPage && nextOffset <= captionOffset {
		t.Fatalf("next problem precedes top condition figure: caption=%d next=%d", captionOffset, nextOffset)
	}
	if continuationPage == captionPage && continuationOffset <= captionOffset {
		t.Fatalf("solution continuation precedes top condition figure: caption=%d continuation=%d", captionOffset, continuationOffset)
	}
	if q18Page == captionPage && q18Offset <= captionOffset {
		t.Fatalf("Q18 text precedes top condition figure: caption=%d q18=%d", captionOffset, q18Offset)
	}
}

func assertCompactAnswerPages(t *testing.T, text string) {
	t.Helper()
	pages := strings.Split(text, "\f")
	stemPage, stemOffset := findMarker(pages, "COMPACT-STEM")
	solutionPage, solutionOffset := findMarker(pages, "COMPACT-SOLUTION")
	captionPage, captionOffset := findMarker(pages, "第 1 题图")
	if stemPage < 0 || solutionPage < 0 || captionPage < 0 {
		t.Fatalf("compact markers missing: stem=%d solution=%d caption=%d", stemPage, solutionPage, captionPage)
	}
	if solutionPage != stemPage || solutionOffset <= stemOffset {
		t.Fatalf("compact solution did not remain after stem on stem page: stem=%d@%d solution=%d@%d", stemPage, stemOffset, solutionPage, solutionOffset)
	}
	if captionPage != stemPage+1 {
		t.Fatalf("compact condition figure drifted: stem=%d caption=%d", stemPage, captionPage)
	}
	if captionPage == solutionPage && captionOffset <= solutionOffset {
		t.Fatalf("compact caption precedes solution marker: caption=%d solution=%d", captionOffset, solutionOffset)
	}
}

func assertConsumeBeforeTcbPages(t *testing.T, text string) {
	t.Helper()
	pages := strings.Split(text, "\f")
	stemPage, _ := findMarker(pages, "CONSUME-STEM")
	solutionPage, solutionOffset := findMarker(pages, "CONSUME-SOLUTION")
	captionPage, captionOffset := findMarker(pages, "第 1 题图")
	endPage, endOffset := findMarker(pages, "CONSUME-SOLUTION-END")
	if stemPage < 0 || solutionPage < 0 || captionPage < 0 || endPage < 0 {
		t.Fatalf("consume markers missing: stem=%d solution=%d caption=%d end=%d", stemPage, solutionPage, captionPage, endPage)
	}
	if captionPage != stemPage+1 || solutionPage != captionPage {
		t.Fatalf("consume pages = stem %d caption %d solution %d, want caption+solution on immediate next page", stemPage, captionPage, solutionPage)
	}
	if captionOffset >= solutionOffset {
		t.Fatalf("top condition figure follows tcolorbox solution: caption=%d solution=%d", captionOffset, solutionOffset)
	}
	if endPage < solutionPage || (endPage == solutionPage && endOffset <= solutionOffset) {
		t.Fatalf("solution continuation markers misplaced: solution=%d@%d end=%d@%d", solutionPage, solutionOffset, endPage, endOffset)
	}
}

func assertExplicitNewpagePages(t *testing.T, text string) {
	t.Helper()
	pages := strings.Split(text, "\f")
	stemPage, stemOffset := findMarker(pages, "EXPLICIT-STEM")
	captionPage, captionOffset := findMarker(pages, "第 1 题图")
	solutionPage, solutionOffset := findMarker(pages, "EXPLICIT-SOLUTION")
	if stemPage < 0 || captionPage < 0 || solutionPage < 0 {
		t.Fatalf("explicit-newpage markers missing: stem=%d caption=%d solution=%d", stemPage, captionPage, solutionPage)
	}
	if captionPage < stemPage || captionPage > stemPage+1 {
		t.Fatalf("explicit-newpage caption drifted: stem=%d caption=%d", stemPage, captionPage)
	}
	if solutionPage < captionPage || (solutionPage == captionPage && solutionOffset <= captionOffset) {
		t.Fatalf("explicit-newpage solution precedes caption: caption=%d@%d solution=%d@%d", captionPage, captionOffset, solutionPage, solutionOffset)
	}
	if captionPage == stemPage && captionOffset <= stemOffset {
		t.Fatalf("explicit-newpage caption precedes stem: stem=%d caption=%d", stemOffset, captionOffset)
	}
}

func assertFallbackPages(t *testing.T, text string) {
	t.Helper()
	pages := strings.Split(text, "\f")
	stemPage, followingPage, captionPage := -1, -1, -1
	for i, page := range pages {
		if strings.Contains(page, "STEM-FALLBACK") {
			stemPage = i
		}
		if strings.Contains(page, "FOLLOWING-CONTENT") {
			followingPage = i
		}
		if strings.Contains(page, "第 1 题图") {
			captionPage = i
		}
	}
	if stemPage < 0 || followingPage < 0 || captionPage < 0 {
		t.Fatalf("fallback markers missing: stem=%d following=%d caption=%d", stemPage, followingPage, captionPage)
	}
	if followingPage != stemPage || captionPage != stemPage+1 {
		t.Fatalf("fallback pages = stem %d following %d caption %d, want following on stem page and caption next page", stemPage, followingPage, captionPage)
	}
}

func assertSyntheticFigurePages(t *testing.T, text string, count int) {
	t.Helper()
	pages := strings.Split(text, "\f")
	for i := 1; i <= count; i++ {
		stem := fmt.Sprintf("SYNTH-STEM-%d", i)
		after := fmt.Sprintf("SYNTH-AFTER-%d", i)
		caption := fmt.Sprintf("第 %d 题图", i)
		stemPage, stemOffset := findMarker(pages, stem)
		captionPage, captionOffset := findMarker(pages, caption)
		afterPage, afterOffset := findMarker(pages, after)
		if stemPage < 0 || captionPage < 0 || afterPage < 0 {
			t.Fatalf("synthetic markers missing for %d: stem=%d caption=%d after=%d", i, stemPage, captionPage, afterPage)
		}
		if captionPage < stemPage || captionPage > stemPage+1 {
			t.Fatalf("synthetic figure %d drifted beyond next page: stem=%d caption=%d", i, stemPage, captionPage)
		}
		if captionPage == stemPage {
			if captionOffset <= stemOffset {
				t.Fatalf("synthetic figure %d precedes stem: stem=%d caption=%d", i, stemOffset, captionOffset)
			}
		} else if afterPage == captionPage && afterOffset <= captionOffset {
			t.Fatalf("synthetic figure %d caption follows its continuation: caption=%d after=%d", i, captionOffset, afterOffset)
		}
	}
}

func findMarker(pages []string, marker string) (int, int) {
	for i, page := range pages {
		if offset := strings.Index(page, marker); offset >= 0 {
			return i, offset
		}
	}
	return -1, -1
}

func TestCLIExitSemanticsAndSummary(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "flow.tex"), []byte(`\begin{tikzpicture}
\node (a) at (0,0) {开始};
\node (b) at (1,0) {结束};
\draw[->] (a) to[bend left] (b);
\end{tikzpicture}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"-root", root}, &out, &errOut); code != 0 {
		t.Fatalf("review-only default exit=%d, stderr=%s, stdout=%s", code, errOut.String(), out.String())
	}
	if !strings.Contains(out.String(), "scanned_sources=1") || !strings.Contains(out.String(), "reviews=") || !strings.Contains(out.String(), "verdict=PASS") {
		t.Fatalf("summary=%q", out.String())
	}
	out.Reset()
	if code := run([]string{"-root", root, "-strict-review"}, &out, &errOut); code != 1 {
		t.Fatalf("strict-review exit=%d, stdout=%s", code, out.String())
	}
}

func TestBaselineFixtureReportsGeometryHardErrors(t *testing.T) {
	src := `\begin{tikzpicture}[x=1cm,y=1cm]
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (init) at (0,-1.12) {开始};
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (sum) at (0,-2.28) {处理};
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (test) at (0,-4.62) {判断};
\node[draw,rectangle,minimum width=.68cm,minimum height=.74cm] (output) at (2.80,-5.02) {结束};
\coordinate (merge) at (0,-1.55);
\coordinate (loopLeft) at (-2.35,-1.55);
\draw (init.south)--(merge);
\draw[->] (loopLeft)--(merge);
\draw[->] (merge)--(sum.north);
\draw[->] (test.east)--(2.80,-4.62)--(output.north);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_non_target_clearance"); got == 0 || !hasMeasureNear(result.Issues, "flow_non_target_clearance", 0.9) {
		t.Fatalf("clearance hits = %d, want measure≈0.9; issues=%#v", got, result.Issues)
	}
	if got := countCategory(result.Issues, "flow_short_final_segment"); got == 0 || !hasMeasureNear(result.Issues, "flow_short_final_segment", 0.3) {
		t.Fatalf("short-final hits = %d, want measure≈0.3; issues=%#v", got, result.Issues)
	}
	if got := countCategory(result.Issues, "flow_arrow_at_shared_junction"); got != 0 {
		t.Fatalf("shared-junction proximity hits = %d, want none; issues=%#v", got, result.Issues)
	}
}

func TestRevisedFixturePasses(t *testing.T) {
	src := `\begin{tikzpicture}[x=1cm,y=1cm]
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (init) at (0,-1.12) {开始};
\coordinate (merge) at (0,-1.74);
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (sum) at (0,-2.40) {处理};
\node[draw,rectangle,minimum width=.68cm,minimum height=.74cm] (output) at (2.80,-5.42) {结束};
\coordinate (loopStart) at (-1.80,-1.74);
\node[draw,rectangle,minimum width=.68cm,minimum height=.68cm] (test) at (0,-4.62) {判断};
\draw[->] (loopStart)--(merge);
\draw[->] (merge)--(sum.north);
\draw[->] (test.east)--(2.80,-4.62)--(output.north);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if len(result.HardErrors()) != 0 {
		t.Fatalf("hard errors = %#v, want none; all issues=%#v", result.HardErrors(), result.Issues)
	}
}

func TestMultipleArrowheadsAtJunction(t *testing.T) {
	src := `\begin{tikzpicture}
\node (a) at (-1,0) {开始};
\node (b) at (1,0) {处理};
\coordinate (merge) at (0,0);
\node (end) at (0,-1) {结束};
\draw[->] (a)--(merge);
\draw[->] (b)--(merge);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_multiple_arrowheads_at_junction"); got == 0 {
		t.Fatalf("multiple-arrow review = %d, want at least one; issues=%#v", got, result.Issues)
	}
	if hard := result.HardErrors(); len(hard) != 0 {
		t.Fatalf("hard errors=%#v, want multi-direction review-only; all issues=%#v", hard, result.Issues)
	}
}

func TestSameDirectionMultipleArrowheadsAtJunctionAreHard(t *testing.T) {
	src := `\begin{tikzpicture}
\node (a) at (-2,0) {开始};\node (b) at (-1,0) {处理};
\coordinate (merge) at (0,0);
\node (end) at (0,-1) {结束};
\draw[->] (a)--(merge);
\draw[->] (b)--(merge);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_multiple_arrowheads_at_junction"); got == 0 {
		t.Fatalf("same-direction multiple-arrow hits=%d, want one; issues=%#v", got, result.Issues)
	}
	if hard := result.HardErrors(); len(hard) == 0 {
		t.Fatalf("hard errors=%#v, want duplicate-arrow hard error", hard)
	}
}

func TestComplexGeometryIsReviewOnly(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (0,0) {开始};
\node (e) at (1,1) {结束};
\draw[->] (s) to[bend left] (e);
\draw[->] (s) .. controls (0,1) and (1,0) .. (e);
\draw[myarrow] (s)--(e);
\tikzset{myarrow/.style={->}}
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if len(result.HardErrors()) != 0 {
		t.Fatalf("hard errors = %#v, want none; issues=%#v", result.HardErrors(), result.Issues)
	}
	if got := countCategory(result.Issues, "flow_unresolved_geometry"); got < 2 {
		t.Fatalf("review hits = %d, want at least 2; issues=%#v", got, result.Issues)
	}
}

func TestOnlyFlowSourcesAreScanned(t *testing.T) {
	if result := scanSource("fixture.tex", `\begin{tikzpicture}\node {开始};\end{tikzpicture}`); result.Scanned {
		t.Fatalf("source with only 开始 should not be scanned")
	}
	if result := scanSource("fixture.tex", `\begin{tikzpicture}\node {开始};\node {结束};\draw (0,0)--(1,0);\end{tikzpicture}`); !result.Scanned {
		t.Fatalf("source containing 开始 and 结束 should be scanned")
	}
}

func TestBalancedMultilineDrawCollection(t *testing.T) {
	src := strings.Join([]string{
		`\begin{tikzpicture}`,
		`\node (a) at (0,0) {开始};`,
		`\node (b) at (1,0) {结束};`,
		`\draw[->] (a)`,
		`  -- (0.5,0)`,
		`  -- (b);`,
		`\end{tikzpicture}`,
	}, "\n")
	result := scanSource("fixture.tex", src)
	if result.DrawCount != 1 {
		t.Fatalf("draw count = %d, want 1; issues=%#v", result.DrawCount, result.Issues)
	}
}

func TestPathBoundingBoxAndStraightArrowAreNotHardErrors(t *testing.T) {
	src := `\begin{tikzpicture}
\node (a) at (0,0) {开始};
\node (b) at (1,0) {结束};
\path[use as bounding box] (-100,-100) rectangle (100,100);
\draw[->] (a)--(b);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if len(result.HardErrors()) != 0 {
		t.Fatalf("hard errors=%#v", result.HardErrors())
	}
}

func TestArrowStyleVariantsAndUnsupportedShape(t *testing.T) {
	styles := parseStyles(`\tikzset{a/.style={-{Latex[length=3pt]}},b/.style={-{Stealth[length=3pt]}},c/.style={-Latex},d/.style={-Stealth}}`)
	for _, name := range []string{"a", "b", "c", "d"} {
		if !hasArrow(name, styles) {
			t.Fatalf("style %s was not recognized as arrow", name)
		}
	}
	src := `\begin{tikzpicture}
\tikzset{flowarrow/.style={-{Latex[length=3pt 2pt]}}}
\node[draw,diamond,minimum width=1cm,minimum height=1cm] (a) at (0,0) {开始};
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (b) at (0,1) {结束};
\draw[flowarrow] (a)--(0,0.7)--(b);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if len(result.HardErrors()) != 0 {
		t.Fatalf("hard errors=%#v", result.HardErrors())
	}
}

func TestThresholdBoundaryMath(t *testing.T) {
	if got := segmentRectDistance(Point{0, 2.5}, Point{10, 2.5}, Rect{0, 0, 10, 0}); math.Abs(got-2.5) > 1e-9 {
		t.Fatalf("clearance=%v, want 2.5", got)
	}
	if got := distance(Point{0, 0}, Point{3, 0}); math.Abs(got-3) > 1e-9 {
		t.Fatalf("final segment=%v, want 3", got)
	}
}

func TestPathReferencedNodeExcludedFromClearance(t *testing.T) {
	src := `\begin{tikzpicture}
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (a) at (0,0) {开始};
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (b) at (2,0) {结束};
\draw[->] (a.south)--(0,-0.6)--(a.east);
\end{tikzpicture}`
	if got := scanSource("fixture.tex", src).HardErrors(); len(got) != 0 {
		t.Fatalf("hard errors=%#v", got)
	}
}

func TestArrowTipSharedJunctionProximityAloneIsNotHard(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (2,0) {结束};
\coordinate (j) at (0,0);\coordinate (c) at (0,1);\coordinate (d) at (0,-1);
\draw[->] (s)--(0.2,0);
\draw (j)--(c);\draw (j)--(d);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_arrow_at_shared_junction"); got != 0 {
		t.Fatalf("shared-junction proximity hits=%d, want none; issues=%#v", got, result.Issues)
	}
}

func TestArrowBeforeVisibleEndpointAcrossDrawsIsHard(t *testing.T) {
	tests := map[string]string{
		"named coordinate": `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (1,0) {结束};
\coordinate (tip) at (0,0);
\draw[->] (s)--(tip);
\draw (tip)--(e);
\end{tikzpicture}`,
		"direct coordinate": `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (1,0) {结束};
\draw[->] (s)--(0,0);
\draw (0,0)--(e);
\end{tikzpicture}`,
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			result := scanSource("fixture.tex", src)
			if got := countCategory(result.Issues, "flow_arrow_before_visible_endpoint"); got == 0 {
				t.Fatalf("arrow-before-endpoint hits=%d, want hard error; issues=%#v", got, result.Issues)
			}
			if hard := result.HardErrors(); len(hard) == 0 {
				t.Fatalf("hard errors=%#v, want at least one", hard)
			}
		})
	}
}

func TestArrowAtJunctionWithIndependentTrunkPasses(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (0,-1) {结束};
\coordinate (merge) at (0,0);
\draw[->] (s)--(merge);
\draw[->] (merge)--(e);
\draw (merge)--(0.8,0.4);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if hard := result.HardErrors(); len(hard) != 0 {
		t.Fatalf("hard errors=%#v, want none; all issues=%#v", hard, result.Issues)
	}
}

func TestArrowWithReverseCollinearContinuationIsNotSameDirectionHard(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (-2,0) {结束};
\draw[->] (s)--(0,0);
\draw (0,0)--(e);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_arrow_before_visible_endpoint"); got != 0 {
		t.Fatalf("reverse continuation hard/review hits=%d, want none; issues=%#v", got, result.Issues)
	}
	if hard := result.HardErrors(); len(hard) != 0 {
		t.Fatalf("hard errors=%#v, want none; all issues=%#v", hard, result.Issues)
	}
}

func TestArrowBeforeUnresolvedContinuationIsReview(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (1,0) {结束};
\coordinate (tip) at (0,0);
\draw[->] (s)--(tip);
\draw (tip) to[bend left] (e);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_arrow_before_visible_endpoint"); got == 0 {
		t.Fatalf("arrow-before-endpoint review=%d, want one; issues=%#v", got, result.Issues)
	}
	if hard := result.HardErrors(); len(hard) != 0 {
		t.Fatalf("hard errors=%#v, want review-only; all issues=%#v", hard, result.Issues)
	}
}

func TestArrowTipInsideStraightPathIsReview(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (-1,0) {开始};\node (e) at (1,0) {结束};
\coordinate (tip) at (0,0);
\draw[->] (s)--(tip);
\draw (-1,0)--(1,0);
\end{tikzpicture}`
	result := scanSource("fixture.tex", src)
	if got := countCategory(result.Issues, "flow_arrow_on_straight_path"); got == 0 {
		t.Fatalf("straight-path reviews=%d, want one; issues=%#v", got, result.Issues)
	}
	if hard := result.HardErrors(); len(hard) != 0 {
		t.Fatalf("hard errors=%#v, want review-only; all issues=%#v", hard, result.Issues)
	}
}

func TestRelativeAndCalcCoordinatesAreReviewOnly(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (0,0) {开始};\node (e) at (2,0) {结束};
\draw[->] (s)-- ++(1.25,0) |- (e);
\draw[->] (s)--($(s)!0.5!(e)$)--(e);
\end{tikzpicture}`
	r := scanSource("fixture.tex", src)
	if len(r.HardErrors()) != 0 || countCategory(r.Issues, "flow_unresolved_geometry") < 2 {
		t.Fatalf("issues=%#v, want review-only unresolved paths", r.Issues)
	}
}

func TestNamedCoordinateProjectionIsResolvable(t *testing.T) {
	src := `\begin{tikzpicture}
\coordinate (a) at (0,0);\coordinate (b) at (1,1);
\node (s) at (0,0) {开始};\node (e) at (1,1) {结束};
\draw (s)--(a |- b)--(e);
\end{tikzpicture}`
	if got := countCategory(scanSource("fixture.tex", src).Issues, "flow_unresolved_geometry"); got != 0 {
		t.Fatalf("projection review=%d", got)
	}
}

func TestTopLevelOrthogonalOperatorIsReviewOnly(t *testing.T) {
	src := `\begin{tikzpicture}\node (s) at (0,0) {开始};\node (e) at (1,1) {结束};\draw[->] (s) |- (e);\end{tikzpicture}`
	r := scanSource("fixture.tex", src)
	if len(r.HardErrors()) != 0 || countCategory(r.Issues, "flow_unresolved_geometry") == 0 {
		t.Fatalf("issues=%#v", r.Issues)
	}
}

func TestUnsupportedCommandsAndArrowVariantsReviewSafely(t *testing.T) {
	src := `\begin{tikzpicture}
\node[label={[rotate=30]x}] (s) at (0,0) {开始};\node (e) at (1,0) {结束};
\draw[->] (s) plot coordinates {(0,0) (1,1)};
\draw[-{latex}] (s)--(e);
\end{tikzpicture}`
	r := scanSource("fixture.tex", src)
	if len(r.HardErrors()) != 0 || countCategory(r.Issues, "flow_unresolved_geometry") == 0 {
		t.Fatalf("issues=%#v", r.Issues)
	}
}

func TestFlowSourceRequiresTikzStructure(t *testing.T) {
	if r := scanSource("fixture.tex", "% 开始 结束\n普通正文"); r.Scanned {
		t.Fatal("comment/text should not scan")
	}
	if r := scanSource("fixture.tex", `\node {开始};\node {结束};`); r.Scanned {
		t.Fatal("nodes outside tikzpicture should not scan")
	}
	if r := scanSource("fixture.tex", `\begin{tikzpicture}\node (s) at (0,0) {开始};\node (e) at (1,0) {结束};\draw (s)--(e);\end{tikzpicture}`); !r.Scanned {
		t.Fatal("valid tikz flow should scan")
	}
}

func TestNodeAnchorDegreeIsNotSharedCoordinateJunction(t *testing.T) {
	src := `\begin{tikzpicture}
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (s) at (0,0) {开始};
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (d) at (0,-1) {判断};
\node[draw,rectangle,minimum width=1cm,minimum height=1cm] (e) at (0,-2) {结束};
\draw[->] (s)--(d.north);\draw[->] (d.south)--(e);\draw (d.east)--(1,-1);\draw (d.west)--(-1,-1);
\end{tikzpicture}`
	if got := countCategory(scanSource("fixture.tex", src).Issues, "flow_arrow_at_shared_junction"); got != 0 {
		t.Fatalf("node-anchor junction hits=%d", got)
	}
}

func TestPicturesAreParsedIndependently(t *testing.T) {
	src := `\begin{tikzpicture}
\node (s) at (0,0) {开始};\node (e) at (1,0) {结束};\draw[->] (s)--(0,-0.1)--(e);
\end{tikzpicture}
\begin{tikzpicture}
\node (x) at (100,100) {无关};\draw (x)--(101,100);
\end{tikzpicture}`
	r := scanSource("fixture.tex", src)
	if !r.Scanned || r.DrawCount != 1 {
		t.Fatalf("result=%#v", r)
	}
	for _, issue := range r.Issues {
		if issue.Line < 1 || issue.Line > 3 {
			t.Fatalf("cross-picture line=%#v", issue)
		}
	}
}

func TestXShiftDoesNotForceReviewButScopeTransformDoes(t *testing.T) {
	plain := `\begin{tikzpicture}[xshift=2cm]
\node (s) at (0,0) {开始};\node (e) at (1,0) {结束};\draw (s)--(e);\end{tikzpicture}`
	if got := countCategory(scanSource("fixture.tex", plain).Issues, "flow_unresolved_geometry"); got != 0 {
		t.Fatalf("xshift reviews=%d", got)
	}
	transformed := `\begin{tikzpicture}
\begin{scope}[shift={(1,0)}]\node (s) at (0,0) {开始};\node (e) at (1,0) {结束};\draw (s)--(e);\end{scope}\end{tikzpicture}`
	if got := countCategory(scanSource("fixture.tex", transformed).Issues, "flow_unresolved_geometry"); got == 0 {
		t.Fatal("scope shift should review")
	}
}

func TestDiamondNodeThreeBranchesNoSharedHardError(t *testing.T) {
	src := `\begin{tikzpicture}
\node[draw,diamond,minimum width=1cm,minimum height=1cm] (d) at (0,0) {开始};
\node (e) at (0,-1) {结束};\draw[->] (d.north)--(0,1);\draw (d.east)--(1,0);\draw (d.west)--(-1,0);\draw (d.south)--(e);
\end{tikzpicture}`
	if got := countCategory(scanSource("fixture.tex", src).Issues, "flow_arrow_at_shared_junction"); got != 0 {
		t.Fatalf("diamond node junction=%d", got)
	}
}

func countCategory(issues []Issue, category string) int {
	n := 0
	for _, issue := range issues {
		if issue.Category == category {
			n++
		}
	}
	return n
}

func hasMeasureNear(issues []Issue, category string, want float64) bool {
	for _, issue := range issues {
		if issue.Category == category && issue.MeasureMM >= want-0.15 && issue.MeasureMM <= want+0.15 {
			return true
		}
	}
	return false
}

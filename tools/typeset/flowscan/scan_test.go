package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

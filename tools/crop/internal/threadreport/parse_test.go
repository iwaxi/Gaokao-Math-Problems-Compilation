package threadreport

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/typeset/baseline"
)

func TestParseLeadingDecisionToken(t *testing.T) {
	tests := []struct {
		report string
		phase  Phase
		event  string
	}{
		{"PASS 整卷复审通过，无任何修改。", Review, "pass"},
		{"CHANGED 修改 2 张并完成验证。", Initial, "complete"},
		{"CHANGED 复审时修改 1 张。", Review, "complete"},
		{"CHECKED 首轮全量检查无需修改。", Initial, "complete"},
		{"BLOCKED 原 PDF 缺页。", Initial, "block"},
		{"RISK 图源分辨率不足。", Review, "complete"},
	}
	for _, test := range tests {
		result, err := Parse(test.report, test.phase)
		if err != nil {
			t.Fatalf("Parse(%q): %v", test.report, err)
		}
		if result.Event != test.event {
			t.Fatalf("Parse(%q) event=%q want %q", test.report, result.Event, test.event)
		}
	}
}

func TestParseRejectsPASSOutsideReviewAndUnknownPrefix(t *testing.T) {
	if _, err := Parse("PASS 不应由首轮直接通过", Initial); err == nil {
		t.Fatal("expected initial PASS rejection")
	}
	if _, err := Parse("完成了，但没有协议首词", Review); err == nil {
		t.Fatal("expected unknown prefix rejection")
	}
}

func TestParseRejectsChangedAdmittingNoPersistedChange(t *testing.T) {
	reports := []string{
		"CHANGED\n本轮曾临时重建答案块并恢复，最终净文本与入场现稿一致。",
		"CHANGED\n试排后恢复原样，最终无净改动。",
		"CHANGED\n修改文件：最终哈希与入场时一致。",
	}
	for _, report := range reports {
		if _, err := Parse(report, Review); err == nil {
			t.Fatalf("expected no-persisted-change rejection for %q", report)
		}
	}
}

func TestParseWithSolutionBaselineRejectsRepeatedClaimWithoutFileChange(t *testing.T) {
	root := t.TempDir()
	writeReportFixture(t, root, "content/1998/a.tex", "-x+5\n")
	writeReportFixture(
		t,
		root,
		"provenance/solutions/1998/a.md",
		"## Blocked\n\n无。\n",
	)
	reason, err := baseline.Attach(
		root,
		"content/1998/a.tex",
		"online_solution_backfill_2026-08-10:fresh_review",
	)
	if err != nil {
		t.Fatal(err)
	}
	writeReportFixture(
		t,
		root,
		"tools/typeset/events.tsv",
		"timestamp\tevent\tcontent_path\tagent_id\treason\n"+
			"2026-08-11T06:00:00+08:00\tactivate\tcontent/1998/a.tex\tthread-a\t"+
			reason+"\n",
	)
	report := "CHANGED\n试卷：`content/1998/a.tex`\n" +
		"修改文件：修正第8题多余的加号。\n" +
		"答案来源一致性核验结论：通过。\n"

	if _, err := ParseWithSolutionBaseline(
		report,
		Review,
		root,
		"tools/typeset/events.tsv",
	); err == nil {
		t.Fatal("expected unchanged solution CHANGED rejection")
	}
}

func writeReportFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

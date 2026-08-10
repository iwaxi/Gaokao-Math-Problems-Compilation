package threadreport

import "testing"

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

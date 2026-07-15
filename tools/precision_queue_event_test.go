package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyPrecisionQueueEventsUpdatesStateIdempotently(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")

	writeTestFile(t, active, "a1\tcontent/a.tex\na2\tcontent/b.tex\na4\tcontent/f.tex\n")
	writeTestFile(t, passed, "content/e.tex\tfresh_agent_final_pass\ncontent/f.tex\tstale_pass\n")
	writeTestFile(t, fresh, "content/c.tex\tsource/c.pdf\told\ncontent/e.tex\tsource/e.pdf\told\ncontent/f.tex\tsource/f.pdf\told\n")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "content/d.tex\told_risk\n")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"1977\t00\tcontent/b.tex\tsource/b.pdf\tb\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, events, strings.Join([]string{
		"close\ta1",
		"activate\ta3\tcontent/c.tex",
		"fresh\tcontent/b.tex\tneeds_fresh_review_after_edit",
		"pass\tcontent/d.tex\tfresh_agent_final_pass",
		"pass\tcontent/d.tex\tfresh_agent_pass_no_edit",
		"risk\tcontent/b.tex\tchanged_after_review_requires_new_agent",
		"risk\tcontent/b.tex\tchanged_after_review_requires_new_agent",
		"errored\tcontent/f.tex\trate_limit_429_retry_later",
		"block\tcontent/e.tex\tblocked_duplicate",
	}, "\n")+"\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}

	activeGot := readFileForTest(t, active)
	if strings.Contains(activeGot, "a1\t") {
		t.Fatalf("closed agent still active: %q", activeGot)
	}
	if !strings.Contains(activeGot, "a3\tcontent/c.tex") {
		t.Fatalf("activated agent missing: %q", activeGot)
	}
	if strings.Contains(activeGot, "content/f.tex") {
		t.Fatalf("errored path still active: %q", activeGot)
	}
	if strings.Contains(readFileForTest(t, passed), "content/c.tex") {
		t.Fatalf("activated path still in passed: %q", readFileForTest(t, passed))
	}
	freshGot := readFileForTest(t, fresh)
	if strings.Contains(freshGot, "content/c.tex") {
		t.Fatalf("active path still in fresh queue: %q", freshGot)
	}
	if !strings.Contains(freshGot, "content/b.tex\tsource/b.pdf\tneeds_fresh_review_after_edit") {
		t.Fatalf("fresh event missing: %q", freshGot)
	}
	if strings.Contains(freshGot, "content/e.tex") {
		t.Fatalf("blocked path still in fresh queue: %q", freshGot)
	}
	if strings.Contains(freshGot, "content/f.tex") {
		t.Fatalf("errored path still in fresh queue: %q", freshGot)
	}
	if strings.Contains(readFileForTest(t, passed), "content/b.tex") {
		t.Fatalf("fresh path should be removed from passed: %q", readFileForTest(t, passed))
	}
	passedGot := readFileForTest(t, passed)
	if strings.Contains(passedGot, "content/d.tex\tfresh_agent_final_pass") {
		t.Fatalf("old pass reason should be replaced: %q", passedGot)
	}
	if !strings.Contains(passedGot, "content/d.tex\tfresh_agent_pass_no_edit") {
		t.Fatalf("latest pass event missing: %q", passedGot)
	}
	if strings.Contains(passedGot, "content/e.tex") {
		t.Fatalf("blocked path still in passed: %q", passedGot)
	}
	if strings.Contains(passedGot, "content/f.tex") {
		t.Fatalf("errored path still in passed: %q", passedGot)
	}
	riskGot := readFileForTest(t, risks)
	if strings.Count(riskGot, "changed_after_review_requires_new_agent") != 1 {
		t.Fatalf("risk lines not de-duplicated: %q", riskGot)
	}
	if strings.Contains(riskGot, "content/d.tex") {
		t.Fatalf("passed path still in risks: %q", riskGot)
	}
	blockedGot := readFileForTest(t, blocked)
	if !strings.Contains(blockedGot, "content/e.tex\tblocked_duplicate") {
		t.Fatalf("block event missing: %q", blockedGot)
	}
}

func TestApplyPrecisionQueueEventsRequiresSourceForFresh(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	existingPath := filepath.Join(dir, "existing.tex")

	writeTestFile(t, active, "")
	writeTestFile(t, passed, "")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "")
	writeTestFile(t, existingPath, "\\chapter{Exists}\n")
	writeTestFile(t, events, "fresh\t"+existingPath+"\tneeds_review\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: filepath.Join(dir, "missing_worklist.tsv"),
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err == nil || !strings.Contains(err.Error(), "missing source_pdf") {
		t.Fatalf("error = %v, want missing source_pdf", err)
	}
}

func TestApplyPrecisionQueueEventsIgnoresDeletedFreshPath(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")
	deletedPath := filepath.Join(dir, "deleted_old_name.tex")

	writeTestFile(t, active, "agent-1\t"+deletedPath+"\n")
	writeTestFile(t, passed, "")
	writeTestFile(t, fresh, deletedPath+"\tsource/old.pdf\told_reason\n")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, deletedPath+"\told_risk\n")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, events, "fresh\t"+deletedPath+"\tneeds_fresh_review_after_rename\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, active); got != "" {
		t.Fatalf("active = %q, want empty", got)
	}
	if got := readFileForTest(t, fresh); got != "" {
		t.Fatalf("fresh = %q, want empty", got)
	}
	if got := readFileForTest(t, risks); got != "" {
		t.Fatalf("risks = %q, want empty", got)
	}
}

func TestApplyPrecisionQueueEventsAcceptsBlockedAlias(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")

	writeTestFile(t, active, "agent-1\tcontent/a.tex\n")
	writeTestFile(t, passed, "content/a.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, fresh, "content/a.tex\tsource/a.pdf\tneeds_review\n")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, events, "blocked\tcontent/a.tex\tsource_pdf_mismatch\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, active); strings.Contains(got, "content/a.tex") {
		t.Fatalf("blocked path still active: %q", got)
	}
	if got := readFileForTest(t, passed); strings.Contains(got, "content/a.tex") {
		t.Fatalf("blocked path still passed: %q", got)
	}
	if got := readFileForTest(t, fresh); strings.Contains(got, "content/a.tex") {
		t.Fatalf("blocked path still fresh: %q", got)
	}
	if got := readFileForTest(t, blocked); !strings.Contains(got, "content/a.tex\tsource_pdf_mismatch") {
		t.Fatalf("blocked alias missing: %q", got)
	}
}

func TestApplyPrecisionQueueEventsAcceptsClosePathAgentForm(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")

	writeTestFile(t, active, "agent-1\tcontent/a.tex\n")
	writeTestFile(t, passed, "")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, events, "close\tcontent/a.tex\tagent-1\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, active); got != "" {
		t.Fatalf("active = %q, want empty", got)
	}
}

func TestApplyPrecisionQueueEventsClearsBlockedAndRisk(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")

	writeTestFile(t, active, "")
	writeTestFile(t, passed, "")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "content/a.tex\told_block\ncontent/b.tex\tkeep_block\n")
	writeTestFile(t, risks, "index/1977.tex\told_risk\nindex/1978.tex\tkeep_risk\n")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, events, "block-clear\tcontent/a.tex\tfixed\nrisk-clear\tindex/1977.tex\tfixed\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, blocked); strings.Contains(got, "content/a.tex") || !strings.Contains(got, "content/b.tex\tkeep_block") {
		t.Fatalf("blocked = %q", got)
	}
	if got := readFileForTest(t, risks); strings.Contains(got, "index/1977.tex") || !strings.Contains(got, "index/1978.tex\tkeep_risk") {
		t.Fatalf("risks = %q", got)
	}
}

func TestApplyPrecisionQueueEventsFreshFileDoesNotRequeuePassedPath(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")
	events := filepath.Join(dir, "events.tsv")
	worklist := filepath.Join(dir, "worklist.tsv")
	bulk := filepath.Join(dir, "bulk.tsv")

	writeTestFile(t, active, "agent-1\tcontent/c.tex\n")
	writeTestFile(t, passed, "content/a.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, fresh,
		"content/b.tex\tsource/b.pdf\tmechanical_condition_figure_moved_requires_fresh_review\n"+
			"content/c.tex\tsource/c.pdf\tchild_changed_requires_fresh_review\n")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "")
	writeTestFile(t, bulk, "content/a.tex\tmechanical\ncontent/b.tex\tmechanical\ncontent/c.tex\tmechanical\n")
	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"2008\t00\tcontent/a.tex\tsource/a.pdf\ta\t0\t0\tready\tp\tp\tp\n"+
		"2008\t01\tcontent/b.tex\tsource/b.pdf\tb\t0\t0\tready\tp\tp\tp\n"+
		"2008\t02\tcontent/c.tex\tsource/c.pdf\tc\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, events, "fresh-file\t"+bulk+"\tmechanical_condition_figure_moved_requires_fresh_review\n")

	err := applyPrecisionQueueEvents(precisionQueueEventOptions{
		EventPath:    events,
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileForTest(t, passed); !strings.Contains(got, "content/a.tex\tfresh_agent_final_pass") {
		t.Fatalf("passed path removed: %q", got)
	}
	if got := readFileForTest(t, active); !strings.Contains(got, "agent-1\tcontent/c.tex") {
		t.Fatalf("active path removed: %q", got)
	}
	freshGot := readFileForTest(t, fresh)
	if strings.Contains(freshGot, "content/a.tex") {
		t.Fatalf("passed path requeued fresh: %q", freshGot)
	}
	if strings.Contains(freshGot, "content/b.tex") {
		t.Fatalf("mechanical fresh was not cleaned: %q", freshGot)
	}
	if !strings.Contains(freshGot, "content/c.tex\tsource/c.pdf\tchild_changed_requires_fresh_review") {
		t.Fatalf("non-mechanical fresh removed: %q", freshGot)
	}
}

func readFileForTest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildPrecisionQueuePlanKeepsWorklistOrderWithFreshReasons(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"1952\t00\tcontent/1952/national.tex\tsource/1952.pdf\t1952年全国卷\t0\t0\tready\tp\tp\tp\n"+
		"1953\t00\tcontent/1953/national.tex\tsource/1953.pdf\t1953年全国卷\t0\t0\tready\tp\tp\tp\n"+
		"1954\t00\tcontent/1954/national.tex\tsource/1954.pdf\t1954年全国卷\t0\t0\tready\tp\tp\tp\n"+
		"1955\t00\tcontent/1955/national.tex\tsource/1955.pdf\t1955年全国卷\t0\t0\tready\tp\tp\tp\n"+
		"1960\t00\tcontent/1960/national.tex\tsource/1960.pdf\t1960年全国卷\t0\t0\tready\tp\tp\tp\n"+
		"1961\t00\tcontent/1961/national.tex\tsource/1961.pdf\t1961年全国卷\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, active, "agent-1\tcontent/1953/national.tex\nagent-2\tcontent/1960/national.tex\n")
	writeTestFile(t, passed, "content/1952/national.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, blocked, "content/1954/national.tex\tblocked_duplicate\n")
	writeTestFile(t, fresh, "content/1960/national.tex\tsource/1960.pdf\tneeds_fresh_review_after_edit\n"+
		"content/1961/national.tex\tsource/1961.pdf\tneeds_fresh_review_after_edit\n")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    4,
		Limit:        4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ActiveCount != 2 || plan.FreeSlots != 2 {
		t.Fatalf("active/free = %d/%d, want 2/2", plan.ActiveCount, plan.FreeSlots)
	}
	got := []string{}
	for _, c := range plan.Candidates {
		got = append(got, c.ContentPath)
	}
	want := []string{"content/1955/national.tex", "content/1961/national.tex"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %#v, want %#v", got, want)
	}
}

func TestBuildPrecisionQueuePlanReportsDuplicateActiveAndOverLimit(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, active, "agent-1\tcontent/a.tex\nagent-2\tcontent/a.tex\nagent-2\tcontent/b.tex\n")
	writeTestFile(t, passed, "content/b.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, fresh, "content/a.tex\tsource/a.pdf\tneeds_fresh_review_after_edit\n")
	writeTestFile(t, blocked, "content/a.tex\tblocked_duplicate\n")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    1,
		Limit:        10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Errors) != 8 {
		t.Fatalf("errors = %#v, want 8 validation errors", plan.Errors)
	}
}

func TestBuildPrecisionQueuePlanSortsFreshRowsByWorklistOrder(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"1986\t19_guangdong_liberal\tcontent/1986/guangdong_liberal.tex\tsource/1986广东文.pdf\t1986年广东卷（文）\t0\t0\tready\tp\tp\tp\n"+
		"1995\t00_national_science\tcontent/1995/national_science.tex\tsource/1995全国理.pdf\t1995年全国卷（理）\t0\t0\tready\tp\tp\tp\n"+
		"2002\t11_beijing_liberal\tcontent/2002/beijing_liberal.tex\tsource/2002北京文.pdf\t2002年北京卷（文）\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, active, "")
	writeTestFile(t, passed, "")
	writeTestFile(t, blocked, "")
	writeTestFile(t, fresh,
		"content/1995/national_science.tex\tsource/1995全国理.pdf\tneeds_fresh_review_after_edit\n"+
			"content/2002/beijing_liberal.tex\tsource/2002北京文.pdf\tagent_stream_disconnected\n"+
			"content/1986/guangdong_liberal.tex\tsource/1986广东文.pdf\tagent_stream_disconnected\n")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    32,
		Limit:        3,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, c := range plan.Candidates {
		got = append(got, c.ContentPath)
	}
	want := []string{
		"content/1986/guangdong_liberal.tex",
		"content/1995/national_science.tex",
		"content/2002/beijing_liberal.tex",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fresh candidates = %#v, want %#v", got, want)
	}
}

func TestBuildPrecisionQueuePlanWarnsAboutStaleActiveAgent(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, active, "0000000f4240-0000-0000-0000-000000000000\tcontent/a.tex\n")
	writeTestFile(t, passed, "")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    32,
		StaleMinutes: 30,
		Now:          time.UnixMilli(1000000 + 31*60000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "stale_active_agent=") {
		t.Fatalf("warnings = %#v, want stale active warning", plan.Warnings)
	}
}

func TestBuildPrecisionQueuePlanBuildsManifest(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"1952\t00\tcontent/done.tex\tsource/done.pdf\tdone\t0\t0\tready\tp\tp\tp\n"+
		"1953\t00\tcontent/active.tex\tsource/active.pdf\tactive\t0\t0\tready\tp\tp\tp\n"+
		"1954\t00\tcontent/fresh.tex\tsource/fresh.pdf\tfresh\t0\t0\tready\tp\tp\tp\n"+
		"1955\t00\tcontent/new.tex\tsource/new.pdf\tnew\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, active, "agent-1\tcontent/active.tex\n")
	writeTestFile(t, passed, "content/done.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, fresh, "content/fresh.tex\tsource/fresh.pdf\tchild_changed_requires_fresh_review\n")
	writeTestFile(t, blocked, "")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    32,
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]precisionManifestRow{}
	for _, row := range plan.Manifest {
		got[row.ContentPath] = row
	}
	if got["content/done.tex"].Status != "completed" {
		t.Fatalf("done status = %q", got["content/done.tex"].Status)
	}
	if got["content/active.tex"].Status != "processing" || got["content/active.tex"].AgentID != "agent-1" {
		t.Fatalf("active manifest row = %#v", got["content/active.tex"])
	}
	if got["content/fresh.tex"].Status != "processing" || got["content/fresh.tex"].Reason != "child_changed_requires_fresh_review" {
		t.Fatalf("fresh manifest row = %#v", got["content/fresh.tex"])
	}
	if got["content/new.tex"].Status != "unprocessed" || got["content/new.tex"].Reason != "stage1_audit_retypeset" {
		t.Fatalf("new manifest row = %#v", got["content/new.tex"])
	}
}

func TestBuildPrecisionQueuePlanSortsManifestOnlyPassedRows(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	writeTestFile(t, active, "")
	writeTestFile(t, passed, "content/2024/z.tex\tuser_marked_complete\n"+
		"content/2020/a.tex\tuser_marked_complete\n"+
		"content/2022/m.tex\tuser_marked_complete\n")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		MaxActive:    32,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range plan.Manifest {
		got = append(got, row.ContentPath)
	}
	want := []string{"content/2020/a.tex", "content/2022/m.tex", "content/2024/z.tex"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("manifest paths = %#v, want %#v", got, want)
	}
}

func TestBuildPrecisionQueuePlanTreatsRiskAsUnprocessedEvenWhenPassed(t *testing.T) {
	dir := t.TempDir()
	worklist := filepath.Join(dir, "worklist.tsv")
	active := filepath.Join(dir, "active.tsv")
	passed := filepath.Join(dir, "passed.tsv")
	fresh := filepath.Join(dir, "fresh.tsv")
	blocked := filepath.Join(dir, "blocked.tsv")
	risks := filepath.Join(dir, "risks.tsv")

	writeTestFile(t, worklist, "year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n"+
		"2016\t00\tcontent/2016/risky.tex\tsource/2016.pdf\trisky\t1\t1\tneeds_precision\tp\tp\tp\n"+
		"2017\t00\tcontent/2017/clean.tex\tsource/2017.pdf\tclean\t0\t0\tready\tp\tp\tp\n")
	writeTestFile(t, active, "agent-1\tcontent/2016/active_risky.tex\n")
	writeTestFile(t, passed, "content/2016/risky.tex\tbulk_marked_2016_plus_done\ncontent/2017/clean.tex\tfresh_agent_final_pass\n")
	writeTestFile(t, fresh, "")
	writeTestFile(t, blocked, "")
	writeTestFile(t, risks, "content/2016/risky.tex\tcondition_figure_before_subquestions\ncontent/2016/active_risky.tex\tcondition_figure_before_subquestions\n")

	plan, err := buildPrecisionQueuePlan(precisionQueueOptions{
		WorklistPath: worklist,
		ActivePath:   active,
		PassedPath:   passed,
		FreshPath:    fresh,
		BlockedPath:  blocked,
		RiskPath:     risks,
		MaxActive:    32,
		Limit:        4,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Candidates) == 0 || plan.Candidates[0].ContentPath != "content/2016/risky.tex" {
		t.Fatalf("candidates = %#v, want risky file queued", plan.Candidates)
	}
	got := map[string]precisionManifestRow{}
	for _, row := range plan.Manifest {
		got[row.ContentPath] = row
	}
	if got["content/2016/risky.tex"].Status != "unprocessed" || got["content/2016/risky.tex"].Reason != "condition_figure_before_subquestions" {
		t.Fatalf("risky manifest row = %#v", got["content/2016/risky.tex"])
	}
	if got["content/2017/clean.tex"].Status != "completed" {
		t.Fatalf("clean manifest row = %#v", got["content/2017/clean.tex"])
	}
	if got["content/2016/active_risky.tex"].Status != "processing" || got["content/2016/active_risky.tex"].AgentID != "agent-1" {
		t.Fatalf("active risky manifest row = %#v", got["content/2016/active_risky.tex"])
	}
}

func writeTestFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

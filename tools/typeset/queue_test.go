package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendMissingWorklistRowsPreservesStateAndAddsOnlyMissing(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/a.pdf", Status: "processing", AgentID: "agent-a"}}
	worklist := []manifestRow{
		{ContentPath: "content/a.tex", SourcePDF: "source/new-a.pdf"},
		{ContentPath: "content/b.tex", SourcePDF: "source/b.pdf"},
	}

	got, added := appendMissingWorklistRows(manifest, worklist)
	if added != 1 || len(got) != 2 {
		t.Fatalf("added=%d len=%d, want added=1 len=2", added, len(got))
	}
	if got[0].SourcePDF != "source/a.pdf" || got[0].Status != "processing" || got[0].AgentID != "agent-a" {
		t.Fatalf("existing row changed: %#v", got[0])
	}
	if got[1].ContentPath != "content/b.tex" || got[1].Status != "unprocessed" || got[1].AgentID != "-" {
		t.Fatalf("missing row not initialized correctly: %#v", got[1])
	}
}

func TestRunQueueSortsAllEligibleBeforeApplyingLimit(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.tsv")
	eventsPath := filepath.Join(dir, "events.tsv")
	worklistPath := filepath.Join(dir, "worklist.tsv")

	writeTestFile(t, manifestPath, "content_path\tsource_pdf\tstatus\tactive_agent_id\n"+
		"content/new.tex\tsource/new.pdf\tunprocessed\t-\n"+
		"content/middle.tex\tsource/middle.pdf\tunprocessed\t-\n"+
		"content/old.tex\tsource/old.pdf\tunprocessed\t-\n")
	writeTestFile(t, eventsPath, "timestamp\tevent\tcontent_path\tagent_id\treason\n")
	writeTestFile(t, worklistPath, "content_path\tsource_pdf\n"+
		"content/old.tex\tsource/old.pdf\n"+
		"content/middle.tex\tsource/middle.pdf\n"+
		"content/new.tex\tsource/new.pdf\n")

	plan, err := runQueue(manifestPath, eventsPath, worklistPath, 2, 0, "asc")
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{plan.Candidates[0].ContentPath, plan.Candidates[1].ContentPath}; got[0] != "content/old.tex" || got[1] != "content/middle.tex" {
		t.Fatalf("candidates=%v, want oldest two worklist rows", got)
	}
}

func TestActiveAgeMinutesUsesActivationTimestampForNamedAgent(t *testing.T) {
	now := time.Date(2026, 7, 13, 18, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	events := []eventRow{{
		Timestamp:   "2026-07-13T17:20:00+08:00",
		Event:       "activate",
		ContentPath: "content/1993/national.tex",
		AgentID:     "/root/crop_1993_national",
	}}

	age, ok := activeAgeMinutes(events, "content/1993/national.tex", "/root/crop_1993_national", now)
	if !ok || age != 40 {
		t.Fatalf("age=%d ok=%v, want 40 true", age, ok)
	}
}

func TestRunQueueRequiresWorklist(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.tsv")
	eventsPath := filepath.Join(dir, "events.tsv")
	writeTestFile(t, manifestPath, "content_path\tsource_pdf\tstatus\tactive_agent_id\n")
	writeTestFile(t, eventsPath, "timestamp\tevent\tcontent_path\tagent_id\treason\n")

	if _, err := runQueue(manifestPath, eventsPath, "", 32, 30, "asc"); err == nil {
		t.Fatal("runQueue without worklist succeeded, want error")
	}
}

func TestAppendEventWritesCanonicalFiveColumnRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.tsv")
	event := eventRow{
		Timestamp:   "2026-07-13T18:00:00+08:00",
		Event:       "activate",
		ContentPath: "content/1993/national.tex",
		AgentID:     "/root/crop_1993_national",
		Reason:      "fresh_review",
	}
	if err := appendEvent(path, event); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "2026-07-13T18:00:00+08:00\tactivate\tcontent/1993/national.tex\t/root/crop_1993_national\tfresh_review\n") {
		t.Fatalf("unexpected events file:\n%s", body)
	}
}

func TestPrepareAppendEventAddsSolutionActivationBaseline(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(
		filepath.Join(root, "provenance/solutions/1998"),
		0o755,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "content/1998"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "content/1998/a.tex"), "tex\n")
	writeTestFile(
		t,
		filepath.Join(root, "provenance/solutions/1998/a.md"),
		"provenance\n",
	)
	event := eventRow{
		Timestamp:   "2026-08-11T06:00:00+08:00",
		Event:       "activate",
		ContentPath: "content/1998/a.tex",
		AgentID:     "thread-a",
		Reason:      "online_solution_backfill_2026-08-10:fresh_review",
	}

	got, err := prepareAppendEvent(root, event)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Reason, "|solution_baseline_sha256=") {
		t.Fatalf("activation reason lacks file baseline: %q", got.Reason)
	}
}

func TestReadEventsPreservesEmptyReasonColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.tsv")
	writeTestFile(t, path, "timestamp\tevent\tcontent_path\tagent_id\treason\n"+
		"now\tactivate\tcontent/a.tex\tagent-a\t\n")
	events, err := readEvents(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Event != "activate" || events[0].Reason != "" {
		t.Fatalf("events=%#v, want activate with empty reason", events)
	}
}

func TestQueueDiagnosticFormatMatchesRules(t *testing.T) {
	plan := queuePlan{ActiveCount: 3, FreeSlots: 29, Candidates: make([]manifestRow, 4), Warnings: make([]staleWarning, 1)}
	if got := formatQueueSummary(plan); got != "active_count=3 free_slots=29 candidates=4 stale=1" {
		t.Fatalf("summary=%q", got)
	}
	warning := staleWarning{AgentID: "/root/a", ContentPath: "content/a.tex", AgeMin: 31}
	if got := formatStaleWarning(warning); got != "queue_warning\tstale_active_agent=/root/a\tpath=content/a.tex\tage_min=31" {
		t.Fatalf("warning=%q", got)
	}
}

func TestInitManifestRejectsPreexistingEvents(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "manifest.tsv")
	eventsPath := filepath.Join(dir, "events.tsv")
	worklistPath := filepath.Join(dir, "worklist.tsv")
	writeTestFile(t, eventsPath, "timestamp\tevent\tcontent_path\tagent_id\treason\n")
	writeTestFile(t, worklistPath, "content_path\tsource_pdf\ncontent/a.tex\tsource/a.pdf\n")

	if err := initManifest(worklistPath, manifestPath, eventsPath); err == nil {
		t.Fatal("initManifest with preexisting events succeeded, want error")
	}
	if _, err := os.Stat(manifestPath); !os.IsNotExist(err) {
		t.Fatalf("manifest created despite rejected init: %v", err)
	}
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApplyEventsRetireRemovesAndDoesNotRevive(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/a.pdf", Status: "processing", AgentID: "agent-a"}}
	events := []eventRow{
		{Event: "retire", ContentPath: "content/a.tex", AgentID: "coord", Reason: "duplicate"},
		{Event: "reassign", ContentPath: "content/a.tex", AgentID: "coord", Reason: "source/new.pdf"},
		{Event: "activate", ContentPath: "content/a.tex", AgentID: "agent-b"},
	}
	if got := applyEvents(manifest, events); len(got) != 0 {
		t.Fatalf("retired row remains: %#v", got)
	}
}

func TestApplyEventsRestoreAfterRetireCreatesAndActivates(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/old.pdf", Status: "processing", AgentID: "agent-a"}}
	events := []eventRow{
		{Event: "retire", ContentPath: "content/a.tex", AgentID: "coord", Reason: "wrong_source"},
		{Event: "restore", ContentPath: "content/a.tex", AgentID: "coord", Reason: "source/new.pdf"},
		{Event: "activate", ContentPath: "content/a.tex", AgentID: "agent-b"},
	}
	got := applyEvents(manifest, events)
	if len(got) != 1 {
		t.Fatalf("restored rows=%#v, want one row", got)
	}
	if got[0].ContentPath != "content/a.tex" || got[0].SourcePDF != "source/new.pdf" || got[0].Status != "processing" || got[0].AgentID != "agent-b" {
		t.Fatalf("restored row=%#v, want new source and active agent", got[0])
	}
}

func TestApplyEventsReassignPreservesState(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/a.pdf", Status: "processing", AgentID: "agent-a"}}
	got := applyEvents(manifest, []eventRow{{Event: "reassign", ContentPath: "content/a.tex", AgentID: "coord", Reason: "source/new.pdf"}})
	if len(got) != 1 || got[0].SourcePDF != "source/new.pdf" || got[0].Status != "processing" || got[0].AgentID != "agent-a" {
		t.Fatalf("unexpected reassignment: %#v", got)
	}
}

func TestApplyEventsReopenCompletedForNewRequirements(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/a.pdf", Status: "completed", AgentID: "-"}}
	events := []eventRow{{Event: "reopen", ContentPath: "content/a.tex", AgentID: "coord", Reason: "answer_enumerate_campaign"}}
	first := applyEvents(manifest, events)
	second := applyEvents(first, events)
	if len(first) != 1 || first[0].Status != "processing" || first[0].AgentID != "-" {
		t.Fatalf("reopened row=%#v, want inactive processing", first)
	}
	if len(second) != 1 || second[0] != first[0] {
		t.Fatalf("reopen replay changed result: first=%#v second=%#v", first, second)
	}
}

func TestAppendEventRejectsEmptyReasonForReopenRetireRestoreAndReassign(t *testing.T) {
	for _, event := range []string{"reopen", "retire", "restore", "reassign"} {
		if err := appendEvent(filepath.Join(t.TempDir(), "events.tsv"), eventRow{Timestamp: "now", Event: event, ContentPath: "content/a.tex", AgentID: "coord"}); err == nil {
			t.Fatalf("%s with empty reason succeeded", event)
		}
	}
}

func TestApplyEventsRestoreReplayIsIdempotent(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/old.pdf", Status: "processing", AgentID: "agent-a"}}
	events := []eventRow{
		{Event: "retire", ContentPath: "content/a.tex", AgentID: "coord", Reason: "duplicate"},
		{Event: "restore", ContentPath: "content/a.tex", AgentID: "coord", Reason: "source/new.pdf"},
		{Event: "activate", ContentPath: "content/a.tex", AgentID: "agent-b"},
	}
	first := applyEvents(manifest, events)
	second := applyEvents(first, events)
	if len(first) != 1 || len(second) != 1 || first[0] != second[0] {
		t.Fatalf("restore replay changed result: first=%#v second=%#v", first, second)
	}
}

func TestApplyEventsReplayIsIdempotent(t *testing.T) {
	manifest := []manifestRow{{ContentPath: "content/a.tex", SourcePDF: "source/a.pdf", Status: "unprocessed", AgentID: "-"}, {ContentPath: "content/b.tex", SourcePDF: "source/b.pdf", Status: "unprocessed", AgentID: "-"}}
	events := []eventRow{{Event: "reassign", ContentPath: "content/a.tex", AgentID: "coord", Reason: "source/new.pdf"}, {Event: "retire", ContentPath: "content/b.tex", AgentID: "coord", Reason: "duplicate"}}
	first := applyEvents(manifest, events)
	second := applyEvents(first, events)
	if len(second) != 1 || second[0].SourcePDF != "source/new.pdf" {
		t.Fatalf("replay changed result: first=%#v second=%#v", first, second)
	}
}

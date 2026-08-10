package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgressReaderJoinsBatchWorklistManifestAndEvents(t *testing.T) {
	root := t.TempDir()
	writeProgressFixture(t, root, "tmp/low_confidence_crop_worklist.tsv", "content/2024/a.tex\tsource/a.pdf\ncontent/2023/b.tex\tsource/b.pdf\ncontent/2022/c.tex\tsource/c.pdf\ncontent/2021/d.tex\tsource/d.pdf\n")
	writeProgressFixture(t, root, "tools/crop/manifest.tsv", "content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tprocessing\tthread-a\ncontent/2023/b.tex\tsource/b.pdf\tprocessing\t-\ncontent/2022/c.tex\tsource/c.pdf\tcompleted\t-\ncontent/2021/d.tex\tsource/d.pdf\tprocessing\t-\n")
	writeProgressFixture(t, root, "tools/crop/events.tsv", "timestamp\tevent\tcontent_path\tagent_id\treason\n2026-08-09T10:00:00+08:00\tcomplete\tcontent/2023/b.tex\tthread-old\tchanged_images=2\n2026-08-09T10:01:00+08:00\tactivate\tcontent/2024/a.tex\tthread-a\tlow_confidence_initial\n2026-08-09T10:02:00+08:00\tpass\tcontent/2022/c.tex\tthread-c\tcrop_review_pass\n2026-08-09T10:03:00+08:00\tblock\tcontent/2021/d.tex\tthread-d\tmissing_source_page\n")

	snapshot, err := NewProgressReader(root).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total != 4 || snapshot.Active != 1 || snapshot.Review != 1 || snapshot.Completed != 1 || snapshot.Blocked != 1 || snapshot.Queued != 0 {
		t.Fatalf("unexpected counters: %+v", snapshot)
	}
	if snapshot.Percent != 25 {
		t.Fatalf("percent=%v want 25", snapshot.Percent)
	}
	if len(snapshot.ActiveItems) != 1 || snapshot.ActiveItems[0].ThreadID != "thread-a" || snapshot.ActiveItems[0].Phase != "首轮" {
		t.Fatalf("active items=%+v", snapshot.ActiveItems)
	}
	if len(snapshot.RecentEvents) != 4 || snapshot.RecentEvents[0].Event != "block" {
		t.Fatalf("recent events=%+v", snapshot.RecentEvents)
	}
}

func TestProgressReaderFallsBackToDetectorReport(t *testing.T) {
	root := t.TempDir()
	writeProgressFixture(t, root, "content/2024/a.tex", "")
	writeProgressFixture(t, root, "content/2023/b.tex", "")
	writeProgressFixture(t, root, "tmp/manual_crop/report.tsv", "path\tstatus\treason\nimg/2024/a/q1.png\tskipped\tlow_detector_confidence\nimg/2024/a/q2.png\tmapped\t\nimg/2023/b/q1.png\ttrim-only\tmanual_crop_options\n")
	writeProgressFixture(t, root, "tools/crop/manifest.tsv", "content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tunprocessed\t-\ncontent/2023/b.tex\tsource/b.pdf\tunprocessed\t-\n")
	writeProgressFixture(t, root, "tools/crop/events.tsv", "timestamp\tevent\tcontent_path\tagent_id\treason\n")

	snapshot, err := NewProgressReader(root).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total != 2 || snapshot.Queued != 2 {
		t.Fatalf("snapshot=%+v", snapshot)
	}
}

func TestProgressReaderPrefersScaleReviewCampaign(t *testing.T) {
	root := t.TempDir()
	writeProgressFixture(t, root, "tmp/low_confidence_crop_worklist.tsv", "content/2020/old.tex\tsource/old.pdf\n")
	writeProgressFixture(t, root, "tmp/scale_review_worklist.tsv", "content_path\tsource_pdf\tscale_pending_images\ttarget_images\ttarget_trims\treasons\ncontent/2024/a.tex\tsource/a.pdf\t1\timg/2024/a/q1.png\t0bp 0bp 0bp 0bp\tno_repeated_label_height\n")
	writeProgressFixture(t, root, "tools/typeset/manifest.tsv", "content_path\tsource_pdf\tstatus\tactive_agent_id\ncontent/2024/a.tex\tsource/a.pdf\tprocessing\tthread-scale\n")
	writeProgressFixture(t, root, "tools/typeset/events.tsv", "timestamp\tevent\tcontent_path\tagent_id\treason\n2026-08-09T12:00:00+08:00\tactivate\tcontent/2024/a.tex\tthread-scale\tscale_point_repair_initial\n")

	snapshot, err := NewProgressReader(root).Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Campaign != "scale-review" || snapshot.Total != 1 || snapshot.Active != 1 || snapshot.ActiveItems[0].ThreadID != "thread-scale" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
}

func writeProgressFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

package baseline

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAttachRecordsBothAllowedFileHashesForSolutionActivation(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "content/1998/a.tex", "tex-before\n")
	writeFile(t, root, "provenance/solutions/1998/a.md", "provenance-before\n")

	got, err := Attach(
		root,
		"content/1998/a.tex",
		"online_solution_backfill_2026-08-10:fresh_review",
	)
	if err != nil {
		t.Fatal(err)
	}

	texHash := fmt.Sprintf("%x", sha256.Sum256([]byte("tex-before\n")))
	provenanceHash := fmt.Sprintf(
		"%x",
		sha256.Sum256([]byte("provenance-before\n")),
	)
	want := "online_solution_backfill_2026-08-10:fresh_review" +
		"|solution_baseline_sha256=" + texHash + "," + provenanceHash
	if got != want {
		t.Fatalf("Attach()=%q, want %q", got, want)
	}
}

func TestValidateChangedRejectsUnchangedAllowedFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "content/1998/a.tex", "same tex\n")
	writeFile(t, root, "provenance/solutions/1998/a.md", "same provenance\n")
	reason, err := Attach(
		root,
		"content/1998/a.tex",
		"online_solution_backfill_2026-08-10:fresh_review",
	)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(
		t,
		root,
		"tools/typeset/events.tsv",
		"timestamp\tevent\tcontent_path\tagent_id\treason\n"+
			"2026-08-11T06:00:00+08:00\tactivate\tcontent/1998/a.tex\tthread-a\t"+
			reason+"\n",
	)
	report := "CHANGED\n试卷：`content/1998/a.tex`\n" +
		"修改文件：修正第8题。\n答案来源一致性核验结论：通过。\n"

	err = ValidateChanged(root, report, "tools/typeset/events.tsv")

	if err == nil {
		t.Fatal("ValidateChanged accepted a CHANGED report with unchanged files")
	}
}

func TestValidateChangedAcceptsPersistedAllowedFileChange(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "content/1998/a.tex", "tex-before\n")
	writeFile(t, root, "provenance/solutions/1998/a.md", "same provenance\n")
	reason, err := Attach(
		root,
		"content/1998/a.tex",
		"online_solution_backfill_2026-08-10:fresh_review",
	)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(
		t,
		root,
		"tools/typeset/events.tsv",
		"timestamp\tevent\tcontent_path\tagent_id\treason\n"+
			"2026-08-11T06:00:00+08:00\tactivate\tcontent/1998/a.tex\tthread-a\t"+
			reason+"\n",
	)
	writeFile(t, root, "content/1998/a.tex", "tex-after\n")
	report := "CHANGED\n试卷：`content/1998/a.tex`\n" +
		"修改文件：修正第8题。\n答案来源一致性核验结论：通过。\n"

	if err := ValidateChanged(root, report, "tools/typeset/events.tsv"); err != nil {
		t.Fatalf("ValidateChanged rejected a persisted change: %v", err)
	}
}

func writeFile(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateInputSnapshotCopiesOnlyBuildInputs(t *testing.T) {
	repo := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Compilation-answer.tex", "entry")
	write("styles.tex", "styles")
	write("index/2026.tex", "index")
	write("content/2026/paper.tex", "content")
	write("img/2026/paper/q1.png", "image")
	write("img_repaint/2026/paper/q1.tex", "repaint")
	write("source/2026.pdf", "source PDF")

	destination := filepath.Join(t.TempDir(), "input")
	if err := CreateInputSnapshot(repo, destination); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"Compilation-answer.tex",
		"styles.tex",
		"index/2026.tex",
		"content/2026/paper.tex",
		"img/2026/paper/q1.png",
		"img_repaint/2026/paper/q1.tex",
		"source/2026.pdf",
	} {
		if _, err := os.Stat(filepath.Join(destination, path)); err != nil {
			t.Fatalf("snapshot missing %s: %v", path, err)
		}
	}
}

func TestFingerprintTreeChangesWithInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.tex")
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := FingerprintTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := FingerprintTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("fingerprint did not change with file content")
	}
}

func TestFingerprintBuildInputsIgnoresUnrelatedFiles(t *testing.T) {
	repo := t.TempDir()
	for _, input := range snapshotInputs {
		if !input.required {
			continue
		}
		path := filepath.Join(repo, input.path)
		if filepath.Ext(path) != "" {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(input.path), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "fixture"), []byte(input.path), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	first, err := FingerprintBuildInputs(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tmp", "output.log"), []byte("ignored"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := FingerprintBuildInputs(repo)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("unrelated tmp output changed build-input fingerprint")
	}
}

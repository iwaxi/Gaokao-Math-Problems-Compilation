package baseline

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const marker = "|solution_baseline_sha256="

var contentPathPattern = regexp.MustCompile(`content/[A-Za-z0-9_./-]+\.tex`)

// Attach records the two files a solution worker may change in the existing
// activate-event reason. Events remain the only persistent queue audit log.
func Attach(repoRoot, contentPath, reason string) (string, error) {
	if !strings.HasPrefix(reason, "online_solution_backfill_") {
		return reason, nil
	}
	texHash, err := fileHash(repoRoot, contentPath)
	if err != nil {
		return "", err
	}
	provenanceHash, err := fileHash(repoRoot, provenancePath(contentPath))
	if err != nil {
		return "", err
	}
	return reason + marker + texHash + "," + provenanceHash, nil
}

// ValidateChanged rejects a solution CHANGED report when both allowed files
// still match the hash baseline stored by its latest activate event.
func ValidateChanged(repoRoot, report, eventsPath string) error {
	contentPath := contentPathPattern.FindString(report)
	if contentPath == "" {
		return nil
	}
	body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(eventsPath)))
	if err != nil {
		return err
	}
	baseline := ""
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 5 ||
			fields[1] != "activate" ||
			fields[2] != contentPath {
			continue
		}
		if index := strings.LastIndex(fields[4], marker); index >= 0 {
			baseline = fields[4][index+len(marker):]
		}
	}
	if baseline == "" {
		return nil
	}
	hashes := strings.Split(baseline, ",")
	if len(hashes) != 2 {
		return fmt.Errorf("invalid solution activation baseline for %s", contentPath)
	}
	texHash, err := fileHash(repoRoot, contentPath)
	if err != nil {
		return err
	}
	provenanceHash, err := fileHash(repoRoot, provenancePath(contentPath))
	if err != nil {
		return err
	}
	if texHash == hashes[0] && provenanceHash == hashes[1] {
		return fmt.Errorf("CHANGED requires a persisted file change")
	}
	return nil
}

func provenancePath(contentPath string) string {
	relative := strings.TrimPrefix(contentPath, "content/")
	return "provenance/solutions/" + strings.TrimSuffix(relative, ".tex") + ".md"
}

func fileHash(repoRoot, relative string) (string, error) {
	body, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relative)))
	if os.IsNotExist(err) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(body)), nil
}

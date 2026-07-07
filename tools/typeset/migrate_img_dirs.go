package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type imgDirPlan struct {
	contentFile string
	year        string
	slug        string
	oldID       string
	oldPrefix   string
	newPrefix   string
	oldDir      string
	newDir      string
}

var imgPaperRefRe = regexp.MustCompile(`img/([0-9]{4})/(paper_[0-9]{4}_[0-9]+)/`)

func main() {
	contentRoot := flag.String("content", "content", "content root")
	imgRoot := flag.String("img", "img", "image root")
	write := flag.Bool("write", false, "rename image directories and rewrite content references")
	maxPrint := flag.Int("max", 120, "maximum plans or orphans to print")
	flag.Parse()

	plans, orphans, err := buildImgDirPlans(*contentRoot, *imgRoot)
	if err != nil {
		exitImgDirErr(err)
	}

	fmt.Printf("mapped_dirs=%d\n", len(plans))
	fmt.Printf("orphan_dirs=%d\n", len(orphans))
	if *write {
		contentBackup, imgBackup, err := applyImgDirPlans(plans)
		if err != nil {
			exitImgDirErr(err)
		}
		if contentBackup != "" {
			fmt.Printf("content_backup=%s\n", contentBackup)
		}
		if imgBackup != "" {
			fmt.Printf("img_backup=%s\n", imgBackup)
		}
	}

	for i, plan := range plans {
		if i >= *maxPrint {
			fmt.Printf("... %d more mapped dirs\n", len(plans)-i)
			break
		}
		fmt.Printf("%s: %s -> %s\n", plan.contentFile, plan.oldPrefix, plan.newPrefix)
	}
	if len(orphans) > 0 {
		fmt.Println("## orphan_old_img_dirs")
		for i, orphan := range orphans {
			if i >= *maxPrint {
				fmt.Printf("... %d more orphan dirs\n", len(orphans)-i)
				break
			}
			fmt.Println(orphan)
		}
	}
}

func buildImgDirPlans(contentRoot string, imgRoot string) ([]imgDirPlan, []string, error) {
	files, err := collectContentTexFiles(contentRoot)
	if err != nil {
		return nil, nil, err
	}

	var plans []imgDirPlan
	oldToPlan := map[string]imgDirPlan{}
	newToOld := map[string]string{}
	for _, file := range files {
		year, slug, ok := contentYearSlug(contentRoot, file)
		if !ok {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		refs := uniquePaperRefs(string(data))
		if len(refs) == 0 {
			continue
		}
		if len(refs) > 1 {
			return nil, nil, fmt.Errorf("%s references multiple old img dirs: %s", file, strings.Join(formatPaperRefs(refs), ", "))
		}
		oldID := refs[0].oldID
		refYear := refs[0].year
		if refYear != year {
			return nil, nil, fmt.Errorf("%s references img year %s, want %s", file, refYear, year)
		}
		oldPrefix := fmt.Sprintf("img/%s/%s/", year, oldID)
		newPrefix := fmt.Sprintf("img/%s/%s/", year, slug)
		oldDir := filepath.Join(imgRoot, year, oldID)
		newDir := filepath.Join(imgRoot, year, slug)
		if _, err := os.Stat(oldDir); err != nil {
			return nil, nil, fmt.Errorf("%s references missing old img dir %s: %w", file, oldDir, err)
		}
		if _, err := os.Stat(newDir); err == nil {
			return nil, nil, fmt.Errorf("target img dir already exists: %s", newDir)
		} else if !os.IsNotExist(err) {
			return nil, nil, err
		}
		plan := imgDirPlan{
			contentFile: file,
			year:        year,
			slug:        slug,
			oldID:       oldID,
			oldPrefix:   oldPrefix,
			newPrefix:   newPrefix,
			oldDir:      oldDir,
			newDir:      newDir,
		}
		if previous, ok := oldToPlan[oldDir]; ok && previous.slug != slug {
			return nil, nil, fmt.Errorf("%s maps to both %s and %s", oldDir, previous.slug, slug)
		}
		if previousOld, ok := newToOld[newDir]; ok && previousOld != oldDir {
			return nil, nil, fmt.Errorf("%s would receive both %s and %s", newDir, previousOld, oldDir)
		}
		oldToPlan[oldDir] = plan
		newToOld[newDir] = oldDir
		plans = append(plans, plan)
	}

	sort.Slice(plans, func(i, j int) bool {
		if plans[i].year != plans[j].year {
			return plans[i].year < plans[j].year
		}
		return plans[i].slug < plans[j].slug
	})

	oldDirs, err := collectOldImgDirs(imgRoot)
	if err != nil {
		return nil, nil, err
	}
	var orphans []string
	for _, oldDir := range oldDirs {
		if _, ok := oldToPlan[oldDir]; !ok {
			orphans = append(orphans, oldDir)
		}
	}
	sort.Strings(orphans)
	return plans, orphans, nil
}

type paperRef struct {
	year  string
	oldID string
}

func uniquePaperRefs(content string) []paperRef {
	seen := map[string]paperRef{}
	for _, match := range imgPaperRefRe.FindAllStringSubmatch(content, -1) {
		if len(match) != 3 {
			continue
		}
		key := match[1] + "/" + match[2]
		seen[key] = paperRef{year: match[1], oldID: match[2]}
	}
	refs := make([]paperRef, 0, len(seen))
	for _, ref := range seen {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].year != refs[j].year {
			return refs[i].year < refs[j].year
		}
		return refs[i].oldID < refs[j].oldID
	})
	return refs
}

func formatPaperRefs(refs []paperRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ref.year+"/"+ref.oldID)
	}
	return out
}

func collectContentTexFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(path) == ".tex" {
			files = append(files, filepath.ToSlash(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func contentYearSlug(root string, file string) (string, string, bool) {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return "", "", false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 2 || filepath.Ext(parts[1]) != ".tex" {
		return "", "", false
	}
	return parts[0], strings.TrimSuffix(parts[1], ".tex"), true
}

func collectOldImgDirs(imgRoot string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(imgRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if strings.HasPrefix(filepath.Base(path), "paper_") {
			dirs = append(dirs, filepath.ToSlash(path))
			return filepath.SkipDir
		}
		return nil
	})
	sort.Strings(dirs)
	return dirs, err
}

func applyImgDirPlans(plans []imgDirPlan) (string, string, error) {
	if len(plans) == 0 {
		return "", "", nil
	}
	stamp := time.Now().Format("20060102_150405") + "_img_dir_migration"
	contentBackup := filepath.Join("content_backup", stamp)
	imgBackup := filepath.Join("img_backup", stamp)

	backedContent := map[string]bool{}
	for _, plan := range plans {
		if !backedContent[plan.contentFile] {
			data, err := os.ReadFile(plan.contentFile)
			if err != nil {
				return "", "", err
			}
			if err := backupFile(plan.contentFile, data, contentBackup); err != nil {
				return "", "", err
			}
			backedContent[plan.contentFile] = true
		}
		if err := copyDir(plan.oldDir, filepath.Join(imgBackup, plan.oldDir)); err != nil {
			return "", "", err
		}
	}

	for _, plan := range plans {
		data, err := os.ReadFile(plan.contentFile)
		if err != nil {
			return "", "", err
		}
		rewritten := strings.ReplaceAll(string(data), plan.oldPrefix, plan.newPrefix)
		if err := os.WriteFile(plan.contentFile, []byte(rewritten), 0644); err != nil {
			return "", "", err
		}
	}

	for _, plan := range plans {
		if err := os.MkdirAll(filepath.Dir(plan.newDir), 0755); err != nil {
			return "", "", err
		}
		if err := os.Rename(plan.oldDir, plan.newDir); err != nil {
			return "", "", err
		}
	}
	return contentBackup, imgBackup, nil
}

func backupFile(path string, data []byte, backupRoot string) error {
	target := filepath.Join(backupRoot, path)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0644)
}

func copyDir(src string, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(path, target)
	})
}

func copyFile(src string, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func exitImgDirErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

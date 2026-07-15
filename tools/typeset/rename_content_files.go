package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type renameEntry struct {
	OldPath string
	NewPath string
	Year    int
	Title   string
	Slug    string
	Sort    string
	Helper  bool
}

var (
	chapterRe       = regexp.MustCompile(`\\chapter\{([^}]*)\}`)
	oldPaperBaseRe  = regexp.MustCompile(`^paper_([0-9]{4})_([0-9]{4})(.*)\.tex$`)
	inputPathRe     = regexp.MustCompile(`content/[0-9]{4}/[^} \t\r\n]+\.tex`)
	yearDirRe       = regexp.MustCompile(`^[0-9]{4}$`)
	provinceNameMap = []struct {
		Name string
		Slug string
		Code int
	}{
		{"黑龙江", "heilongjiang", 23},
		{"内蒙古", "inner_mongolia", 15},
		{"北京", "beijing", 11},
		{"天津", "tianjin", 12},
		{"河北", "hebei", 13},
		{"山西", "shanxi", 14},
		{"辽宁", "liaoning", 21},
		{"吉林", "jilin", 22},
		{"上海", "shanghai", 31},
		{"江苏", "jiangsu", 32},
		{"浙江", "zhejiang", 33},
		{"安徽", "anhui", 34},
		{"福建", "fujian", 35},
		{"江西", "jiangxi", 36},
		{"山东", "shandong", 37},
		{"河南", "henan", 41},
		{"湖北", "hubei", 42},
		{"湖南", "hunan", 43},
		{"广东", "guangdong", 44},
		{"广西", "guangxi", 45},
		{"海南", "hainan", 46},
		{"重庆", "chongqing", 50},
		{"四川", "sichuan", 51},
		{"贵州", "guizhou", 52},
		{"云南", "yunnan", 53},
		{"西藏", "tibet", 54},
		{"陕西", "shaanxi", 61},
		{"甘肃", "gansu", 62},
		{"青海", "qinghai", 63},
		{"宁夏", "ningxia", 64},
		{"新疆", "xinjiang", 65},
	}
)

func main() {
	root := flag.String("root", "content", "content root")
	write := flag.Bool("write", false, "rename files and rewrite indexes")
	maxPrint := flag.Int("max", 160, "maximum planned renames to print")
	flag.Parse()

	entries, skipped, err := planRenames(*root)
	if err != nil {
		exitRenameErr(err)
	}
	changed := 0
	for _, entry := range entries {
		if entry.OldPath != entry.NewPath {
			changed++
		}
	}
	fmt.Printf("planned_files=%d\n", len(entries))
	fmt.Printf("planned_renames=%d\n", changed)
	fmt.Printf("skipped_files=%d\n", len(skipped))
	for i, entry := range entries {
		if i >= *maxPrint {
			fmt.Printf("... %d more planned files\n", len(entries)-i)
			break
		}
		if entry.OldPath == entry.NewPath {
			continue
		}
		fmt.Printf("%s -> %s  [%s]\n", entry.OldPath, entry.NewPath, entry.Title)
	}
	if len(skipped) > 0 {
		fmt.Println("## skipped")
		limit := len(skipped)
		if limit > 40 {
			limit = 40
		}
		for _, path := range skipped[:limit] {
			fmt.Println(path)
		}
		if len(skipped) > limit {
			fmt.Printf("... %d more skipped\n", len(skipped)-limit)
		}
	}
	if !*write {
		return
	}
	if err := applyRenames(entries); err != nil {
		exitRenameErr(err)
	}
	if err := rewriteReferences(entries); err != nil {
		exitRenameErr(err)
	}
}

func planRenames(root string) ([]renameEntry, []string, error) {
	files, err := collectContentTexFiles(root)
	if err != nil {
		return nil, nil, err
	}
	byOld := map[string]renameEntry{}
	usedByYear := map[int]map[string]int{}
	oldBaseToEntry := map[string]renameEntry{}
	var skipped []string

	for _, file := range files {
		year, ok := contentYear(file)
		if !ok {
			skipped = append(skipped, file)
			continue
		}
		title, ok, err := chapterTitle(file)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		baseSlug, sortKey := slugAndSortKey(year, title)
		if baseSlug == "" {
			baseSlug = fallbackSlug(file)
			sortKey = fmt.Sprintf("9_%s", baseSlug)
		}
		slug, duplicated := uniqueSlug(year, baseSlug, usedByYear)
		if duplicated {
			return nil, nil, fmt.Errorf("duplicate content slug for %d/%s from %s; resolve duplicate title before renaming", year, baseSlug, file)
		}
		entry := renameEntry{
			OldPath: file,
			NewPath: filepath.Join("content", strconv.Itoa(year), slug+".tex"),
			Year:    year,
			Title:   title,
			Slug:    slug,
			Sort:    sortKey + "_" + slug,
		}
		byOld[file] = entry
		oldBaseToEntry[filepath.Base(file)] = entry
	}

	for _, file := range files {
		if _, ok := byOld[file]; ok {
			continue
		}
		year, ok := contentYear(file)
		if !ok {
			continue
		}
		base := filepath.Base(file)
		parts := oldPaperBaseRe.FindStringSubmatch(base)
		if len(parts) == 0 || parts[3] == "" {
			skipped = append(skipped, file)
			continue
		}
		parentBase := fmt.Sprintf("paper_%04d_%s.tex", year, parts[2])
		parent, ok := oldBaseToEntry[parentBase]
		if !ok {
			skipped = append(skipped, file)
			continue
		}
		suffix := cleanASCIIFragment(parts[3])
		if suffix == "" {
			suffix = "_helper"
		}
		if !strings.HasPrefix(suffix, "_") {
			suffix = "_" + suffix
		}
		entry := renameEntry{
			OldPath: file,
			NewPath: filepath.Join("content", strconv.Itoa(year), parent.Slug+suffix+".tex"),
			Year:    year,
			Title:   parent.Title + suffix,
			Slug:    parent.Slug + suffix,
			Sort:    parent.Sort + suffix,
			Helper:  true,
		}
		byOld[file] = entry
	}

	var entries []renameEntry
	for _, entry := range byOld {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Year != entries[j].Year {
			return entries[i].Year < entries[j].Year
		}
		return entries[i].Sort < entries[j].Sort
	})
	return entries, skipped, nil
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
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func contentYear(path string) (int, bool) {
	parts := strings.Split(filepath.ToSlash(path), "/")
	if len(parts) < 3 || parts[0] != "content" || !yearDirRe.MatchString(parts[1]) {
		return 0, false
	}
	year, err := strconv.Atoi(parts[1])
	return year, err == nil
}

func chapterTitle(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	match := chapterRe.FindSubmatch(data)
	if len(match) == 0 {
		return "", false, nil
	}
	return strings.TrimSpace(string(match[1])), true, nil
}

func slugAndSortKey(year int, title string) (string, string) {
	name := title
	prefix := strconv.Itoa(year) + "年"
	name = strings.TrimPrefix(name, prefix)
	name = strings.TrimSpace(name)
	if name == "三题独立排版（含答案）" {
		return "three_questions", "9_root_three_questions"
	}

	if strings.HasPrefix(name, "全国") || strings.HasPrefix(name, "新高考") {
		slug := nationalSlug(name)
		return slug, "0_" + nationalSort(slug)
	}
	switch {
	case strings.HasPrefix(name, "三南"):
		return "sannan", "1_sannan"
	case strings.HasPrefix(name, "财经"):
		return "finance", "1_finance"
	}

	for _, province := range provinceNameMap {
		if strings.HasPrefix(name, province.Name) {
			rest := strings.TrimPrefix(name, province.Name)
			slug := province.Slug + provinceRestSlug(rest)
			return slug, fmt.Sprintf("2_%02d_%s", province.Code, slug)
		}
	}
	return "", ""
}

func nationalSlug(name string) string {
	base := name
	suffix := ""
	if kind, ok := extractParenKind(base); ok {
		suffix = kindSuffix(kind)
		base = removeLastParen(base)
	}
	base = strings.TrimSuffix(base, "卷")
	switch {
	case strings.HasPrefix(base, "新高考"):
		return appendSuffix("new_gaokao_paper_"+romanOrChineseNumber(strings.TrimPrefix(base, "新高考")), suffix)
	case strings.HasPrefix(base, "全国甲"):
		return appendSuffix("national_paper_a", suffix)
	case strings.HasPrefix(base, "全国乙"):
		return appendSuffix("national_paper_b", suffix)
	case strings.HasPrefix(base, "全国III") || strings.HasPrefix(base, "全国Ⅲ"):
		return appendSuffix("national_paper_3", suffix)
	case strings.HasPrefix(base, "全国II") || strings.HasPrefix(base, "全国Ⅱ"):
		return appendSuffix("national_paper_2", suffix)
	case strings.HasPrefix(base, "全国I") || strings.HasPrefix(base, "全国Ⅰ"):
		return appendSuffix("national_paper_1", suffix)
	case strings.HasPrefix(base, "全国旧课程"):
		return appendSuffix("national_old_curriculum", suffix)
	case strings.HasPrefix(base, "全国新课程文"):
		return "national_new_curriculum_liberal"
	case strings.HasPrefix(base, "全国新课程理"):
		return "national_new_curriculum_science"
	case strings.HasPrefix(base, "全国"):
		return appendSuffix("national", suffix)
	default:
		return appendSuffix(cleanASCIIFragment(base), suffix)
	}
}

func nationalSort(slug string) string {
	order := []string{
		"national",
		"national_liberal",
		"national_science",
		"national_paper_1",
		"national_paper_2",
		"national_paper_3",
		"new_gaokao_paper_1",
		"new_gaokao_paper_2",
		"national_paper_a",
		"national_paper_b",
		"national_old_curriculum",
		"national_new_curriculum_liberal",
		"national_new_curriculum_science",
	}
	for i, item := range order {
		if slug == item || strings.HasPrefix(slug, item+"_") {
			return fmt.Sprintf("%02d_%s", i, slug)
		}
	}
	return "99_" + slug
}

func provinceRestSlug(rest string) string {
	rest = strings.TrimSpace(rest)
	rest = strings.TrimSuffix(rest, "卷")
	suffix := ""
	if kind, ok := extractParenKind(rest); ok {
		suffix = kindSuffix(kind)
		rest = removeLastParen(rest)
		rest = strings.TrimSuffix(rest, "卷")
	}
	rest = strings.TrimSpace(rest)
	var parts []string
	if rest != "" {
		parts = append(parts, localRestSlug(rest))
	}
	if suffix != "" {
		parts = append(parts, suffix)
	}
	if len(parts) == 0 {
		return ""
	}
	return "_" + strings.Join(parts, "_")
}

func extractParenKind(s string) (string, bool) {
	start := strings.LastIndex(s, "（")
	end := strings.LastIndex(s, "）")
	if start < 0 || end < 0 || end < start {
		return "", false
	}
	return s[start+len("（") : end], true
}

func removeLastParen(s string) string {
	start := strings.LastIndex(s, "（")
	end := strings.LastIndex(s, "）")
	if start < 0 || end < 0 || end < start {
		return s
	}
	return strings.TrimSpace(s[:start] + s[end+len("）"):])
}

func kindSuffix(kind string) string {
	switch kind {
	case "文", "文科", "文数", "秋文":
		return "liberal"
	case "理", "理科", "理数", "秋理":
		return "science"
	case "春":
		return "spring"
	case "秋":
		return ""
	case "含今海南省":
		return "hainan_included"
	case "试点":
		return "pilot"
	default:
		return cleanASCIIFragment(kind)
	}
}

func appendSuffix(base string, suffix string) string {
	base = strings.Trim(base, "_")
	if suffix == "" {
		return base
	}
	if base == "" {
		return suffix
	}
	if strings.HasSuffix(base, "_"+suffix) || base == suffix {
		return base
	}
	return base + "_" + suffix
}

func romanOrChineseNumber(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), "卷")
	switch s {
	case "I", "Ⅰ", "一", "1":
		return "1"
	case "II", "Ⅱ", "二", "2":
		return "2"
	case "III", "Ⅲ", "三", "3":
		return "3"
	default:
		return cleanASCIIFragment(s)
	}
}

func localRestSlug(rest string) string {
	replacements := map[string]string{
		"A":        "a",
		"B":        "b",
		"百色":       "baise",
		"南京市":      "nanjing_city",
		"南通":       "nantong",
		"南通地区":     "nantong_region",
		"南通市":      "nantong_city",
		"常州市":      "changzhou_city",
		"徐州市、徐州地区": "xuzhou_city_region",
		"扬州地区":     "yangzhou_region",
		"无锡市":      "wuxi_city",
		"淮阴地区":     "huaiyin_region",
		"盐城地区":     "yancheng_region",
		"省农垦系统":    "state_farm_system",
		"苏州地区":     "suzhou_region",
		"苏州市":      "suzhou_city",
		"连云港市":     "lianyungang_city",
		"镇江地区":     "zhenjiang_region",
		"株洲":       "zhuzhou",
		"初试":       "preliminary",
	}
	if value, ok := replacements[rest]; ok {
		return value
	}
	return cleanASCIIFragment(rest)
}

func cleanASCIIFragment(s string) string {
	var out strings.Builder
	lastUnderscore := false
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r >= 'A' && r <= 'Z':
			out.WriteRune(r + ('a' - 'A'))
			lastUnderscore = false
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			out.WriteRune(r)
			lastUnderscore = false
		case unicode.IsSpace(r) || strings.ContainsRune("_-、()（）·.", r):
			if out.Len() > 0 && !lastUnderscore {
				out.WriteByte('_')
				lastUnderscore = true
			}
		default:
			if out.Len() > 0 && !lastUnderscore {
				out.WriteByte('_')
				lastUnderscore = true
			}
		}
		i += size
	}
	return strings.Trim(out.String(), "_")
}

func uniqueSlug(year int, base string, usedByYear map[int]map[string]int) (string, bool) {
	if usedByYear[year] == nil {
		usedByYear[year] = map[string]int{}
	}
	count := usedByYear[year][base]
	usedByYear[year][base] = count + 1
	if count == 0 {
		return base, false
	}
	return base, true
}

func fallbackSlug(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return cleanASCIIFragment(base)
}

func applyRenames(entries []renameEntry) error {
	mapping := map[string]string{}
	for _, entry := range entries {
		if entry.OldPath != entry.NewPath {
			mapping[entry.OldPath] = entry.NewPath
		}
	}
	if len(mapping) == 0 {
		return nil
	}
	stamp := time.Now().Format("20060102_150405")
	tempForOld := map[string]string{}
	for oldPath := range mapping {
		tempPath := oldPath + ".renaming_" + stamp
		if err := os.Rename(oldPath, tempPath); err != nil {
			return err
		}
		tempForOld[oldPath] = tempPath
	}
	for oldPath, newPath := range mapping {
		if err := os.MkdirAll(filepath.Dir(newPath), 0755); err != nil {
			return err
		}
		if err := os.Rename(tempForOld[oldPath], newPath); err != nil {
			return err
		}
	}
	return nil
}

func rewriteReferences(entries []renameEntry) error {
	replacements := map[string]string{}
	byYear := map[int][]renameEntry{}
	for _, entry := range entries {
		if entry.OldPath != entry.NewPath {
			replacements[filepath.ToSlash(entry.OldPath)] = filepath.ToSlash(entry.NewPath)
		}
		if !entry.Helper {
			byYear[entry.Year] = append(byYear[entry.Year], entry)
		}
	}
	for _, dir := range []string{"index", "content"} {
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || filepath.Ext(path) != ".tex" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(data)
			next := inputPathRe.ReplaceAllStringFunc(text, func(match string) string {
				if replacement, ok := replacements[filepath.ToSlash(match)]; ok {
					return replacement
				}
				return match
			})
			if next != text {
				if err := os.WriteFile(path, []byte(next), 0644); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	for year, list := range byYear {
		sort.Slice(list, func(i, j int) bool {
			return list[i].Sort < list[j].Sort
		})
		var b strings.Builder
		for _, entry := range list {
			b.WriteString(`\input{`)
			b.WriteString(filepath.ToSlash(entry.NewPath))
			b.WriteString("}\n")
		}
		indexPath := filepath.Join("index", strconv.Itoa(year)+".tex")
		if err := os.WriteFile(indexPath, []byte(b.String()), 0644); err != nil {
			return err
		}
	}
	return nil
}

func exitRenameErr(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

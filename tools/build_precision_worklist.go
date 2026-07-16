package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type worklistOptions struct {
	ContentRoot string
	SourceRoot  string
	ScanJSONL   string
}

type worklistEntry struct {
	Year        int
	Order       string
	ContentPath string
	SourcePDF   string
	Title       string
	ScanHits    int
	Priority    int
	Status      string
	Stage1      string
	Stage2      string
	NextAction  string
}

type scanJSONRow struct {
	Path string `json:"path"`
}

var worklistChapterRE = regexp.MustCompile(`\\chapter\{([^}]*)\}`)

func main() {
	contentRoot := flag.String("content", "content", "content root")
	sourceRoot := flag.String("source", "source", "source PDF root")
	scanJSONL := flag.String("scan-jsonl", "", "scan_tex_state JSONL output")
	outPath := flag.String("out", "", "output TSV path; stdout when empty")
	flag.Parse()

	entries, err := buildPrecisionWorklist(worklistOptions{
		ContentRoot: *contentRoot,
		SourceRoot:  *sourceRoot,
		ScanJSONL:   *scanJSONL,
	})
	if err != nil {
		exitWorklistErr(err)
	}

	out := formatWorklistTSV(entries)
	if *outPath == "" {
		fmt.Print(out)
		return
	}
	if err := os.WriteFile(*outPath, []byte(out), 0644); err != nil {
		exitWorklistErr(err)
	}
	fmt.Printf("wrote=%s entries=%d\n", *outPath, len(entries))
}

func buildPrecisionWorklist(opts worklistOptions) ([]worklistEntry, error) {
	contentFiles, err := collectWorklistTexFiles(opts.ContentRoot)
	if err != nil {
		return nil, err
	}
	pdfs, err := collectWorklistPDFs(opts.SourceRoot)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	scanHits, err := readScanHitCounts(opts.ScanJSONL)
	if err != nil {
		return nil, err
	}

	entries := make([]worklistEntry, 0, len(contentFiles))
	for _, file := range contentFiles {
		year := worklistYear(file)
		if year <= 0 {
			continue
		}
		title := readChapterTitle(file)
		sourcePDF := bestSourcePDF(file, title, year, pdfs)
		hits := scanHits[normalizeWorklistPath(file)]
		entry := worklistEntry{
			Year:        year,
			Order:       orderKeyForPaper(file, title),
			ContentPath: filepath.ToSlash(file),
			SourcePDF:   filepath.ToSlash(sourcePDF),
			Title:       title,
			ScanHits:    hits,
			Priority:    hits,
			Status:      statusForEntry(sourcePDF, hits),
			Stage1:      "pending_audit_retypeset",
			Stage2:      "pending_fresh_agent_review_loop",
			NextAction:  nextActionForEntry(sourcePDF),
		}
		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Year != entries[j].Year {
			return entries[i].Year < entries[j].Year
		}
		if entries[i].Order != entries[j].Order {
			return entries[i].Order < entries[j].Order
		}
		return entries[i].ContentPath < entries[j].ContentPath
	})
	return entries, nil
}

func collectWorklistTexFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(path) == ".tex" {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func collectWorklistPDFs(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".pdf") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func readScanHitCounts(path string) (map[string]int, error) {
	counts := map[string]int{}
	if path == "" {
		return counts, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var row scanJSONRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("parse scan JSONL %s: %w", path, err)
		}
		counts[normalizeWorklistPath(row.Path)]++
	}
	return counts, scanner.Err()
}

func normalizeWorklistPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(path)
}

func worklistYear(path string) int {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if len(part) == 4 {
			if year, err := strconv.Atoi(part); err == nil {
				return year
			}
		}
	}
	return 0
}

func readChapterTitle(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	match := worklistChapterRE.FindSubmatch(data)
	if len(match) == 2 {
		return string(match[1])
	}
	return ""
}

func bestSourcePDF(contentPath string, title string, year int, pdfs []string) string {
	bestPath := ""
	bestScore := 0
	yearPDFs := 0
	for _, pdf := range pdfs {
		if pdfMatchesYear(pdf, year) {
			yearPDFs++
		}
		score := sourcePDFScore(contentPath, title, year, pdf)
		if score > bestScore || score == bestScore && bestPath != "" && pdf < bestPath {
			bestPath = pdf
			bestScore = score
		}
	}
	if bestScore <= 0 {
		return ""
	}
	if bestScore <= 100 && yearPDFs > 1 {
		return ""
	}
	return bestPath
}

func pdfMatchesYear(path string, year int) bool {
	return year > 0 && strings.Contains(filepath.Base(path), strconv.Itoa(year))
}

func sourcePDFScore(contentPath string, title string, year int, pdf string) int {
	pdfBase := normalizePaperName(strings.TrimSuffix(filepath.Base(pdf), filepath.Ext(pdf)))
	if year > 0 && !strings.Contains(pdfBase, strconv.Itoa(year)) {
		return 0
	}
	slug := strings.TrimSuffix(filepath.Base(contentPath), filepath.Ext(contentPath))
	if wantsPostponedPaper(title, slug) != hasPDFMarker(pdf, "postponed", "delayed", "延考") {
		return 0
	}
	if wantsPreliminaryPaper(title, slug) != hasPDFMarker(pdf, "preliminary", "初试") {
		return 0
	}
	if family, number, ok := specialPaperFamily(title, slug); ok {
		if !matchesSpecialPaperFamily(pdfBase, family, number) || !matchesPaperGender(pdfBase, title, slug) {
			return 0
		}
	}
	regionalCombination := specialRegionalCombination(slug)
	if len(regionalCombination) > 0 {
		if !matchesRegionalCombination(pdfBase, regionalCombination) {
			return 0
		}
	}
	score := 0
	if year > 0 && strings.Contains(pdfBase, strconv.Itoa(year)) {
		score += 100
	}
	if len(regionalCombination) > 0 {
		score += 220
	}
	if slug == "national" && pdfBase == strconv.Itoa(year) {
		score += 80
	}
	if strings.Contains(slug, "sannan") {
		if strings.Contains(pdfBase, "三南") {
			score += 180
		} else {
			return 0
		}
	}
	if strings.Contains(slug, "new_gaokao_paper_1") {
		if strings.Contains(pdfBase, "新1") || strings.Contains(pdfBase, "新I") || strings.Contains(pdfBase, "新Ⅰ") {
			score += 220
		} else {
			return 0
		}
	}
	if strings.Contains(slug, "new_gaokao_paper_2") {
		if strings.Contains(pdfBase, "新2") || strings.Contains(pdfBase, "新II") || strings.Contains(pdfBase, "新Ⅱ") {
			score += 220
		} else {
			return 0
		}
	}
	// The 2024 repository names the final National A papers simply "全国文/理".
	if year == 2024 && strings.Contains(slug, "national_paper_a") && strings.Contains(pdfBase, "全国") {
		score += 200
	}
	for _, token := range paperMatchTokens(title, slug) {
		if token != "" && strings.Contains(pdfBase, normalizePaperName(token)) {
			score += 20
		}
	}
	if strings.Contains(slug, "liberal") && (strings.Contains(pdfBase, "文") || strings.Contains(pdfBase, "liberal")) {
		score += 25
	}
	if strings.Contains(slug, "science") && (strings.Contains(pdfBase, "理") || strings.Contains(pdfBase, "science")) {
		score += 25
	}
	primary := primaryPaperToken(title, slug)
	if primary != "" && primary != "全国" {
		normalizedPrimary := normalizePaperName(primary)
		if strings.Contains(pdfBase, normalizedPrimary) {
			score += 160
		} else if strings.Contains(pdfBase, "全国") {
			score -= 80
		} else {
			return 0
		}
	}
	if number := nationalPaperNumber(title, slug); number != "" {
		if strings.Contains(pdfBase, "全国"+number) {
			score += 180
		} else if strings.Contains(pdfBase, "全国") {
			score -= 120
		}
	}
	if letter := nationalPaperLetter(title, slug); letter != "" {
		if strings.Contains(pdfBase, "全国"+letter) {
			score += 180
		} else if strings.Contains(pdfBase, "全国") {
			score -= 120
		}
	}
	if wantsOldCurriculum(title, slug) {
		if strings.Contains(pdfBase, "旧课程") {
			score += 90
		}
		if strings.Contains(pdfBase, "新课程") {
			score -= 90
		}
	}
	if wantsNewCurriculum(title, slug) {
		if strings.Contains(pdfBase, "新课程") {
			score += 90
		}
		if strings.Contains(pdfBase, "旧课程") {
			score -= 90
		}
	}
	pdfPath := filepath.ToSlash(pdf)
	if strings.Contains(pdfPath, "春季") || strings.Contains(pdfBase, "春季") {
		if wantsSpringPaper(title, slug) {
			score += 70
		} else {
			score -= 70
		}
	}
	if variant := paperVariantToken(title, slug); variant != "" && strings.HasSuffix(pdfBase, variant) {
		score += 60
	}
	return score
}

// specialPaperFamily identifies repository paper families whose names must be
// matched explicitly instead of falling back to year and liberal/science.
func specialPaperFamily(title string, slug string) (family string, number string, ok bool) {
	if strings.Contains(slug, "national") || strings.Contains(title, "全国") {
		return "", "", false
	}
	switch {
	case strings.Contains(slug, "syllabus") || strings.Contains(title, "大纲"):
		return "大纲", specialPaperNumber(title, slug), true
	case strings.Contains(slug, "new_curriculum") || strings.Contains(title, "新课标"):
		return "新课标", specialPaperNumber(title, slug), true
	default:
		return "", "", false
	}
}

func specialPaperNumber(title string, slug string) string {
	for _, item := range []struct {
		number string
		tokens []string
	}{
		{"2", []string{"paper_2", "paper2", "II卷", "Ⅱ卷", "2卷", "二卷"}},
		{"1", []string{"paper_1", "paper1", "I卷", "Ⅰ卷", "1卷", "一卷"}},
	} {
		for _, token := range item.tokens {
			if strings.Contains(slug, token) || strings.Contains(title, token) {
				return item.number
			}
		}
	}
	return ""
}

func matchesSpecialPaperFamily(pdfBase string, family string, number string) bool {
	for _, alias := range specialPaperFamilyAliases(family) {
		index := strings.Index(pdfBase, alias)
		if index < 0 {
			continue
		}
		rest := pdfBase[index+len(alias):]
		pdfNumber := specialPDFNumberPrefix(rest)
		if pdfNumber == number {
			return true
		}
	}
	return false
}

func specialPaperFamilyAliases(family string) []string {
	switch family {
	case "大纲":
		return []string{"大纲", "旧课程"}
	case "新课标":
		return []string{"新课标", "新课程"}
	default:
		return []string{family}
	}
}

func specialPDFNumberPrefix(rest string) string {
	for _, item := range []struct {
		number string
		tokens []string
	}{
		{"2", []string{"II", "Ⅱ", "二", "2"}},
		{"1", []string{"I", "Ⅰ", "一", "1"}},
	} {
		for _, token := range item.tokens {
			if strings.HasPrefix(rest, token) {
				return item.number
			}
		}
	}
	return ""
}

func matchesPaperGender(pdfBase string, title string, slug string) bool {
	wantsLiberal := strings.Contains(slug, "liberal") || strings.Contains(title, "文")
	wantsScience := strings.Contains(slug, "science") || strings.Contains(title, "理")
	hasLiberal := strings.Contains(pdfBase, "文") || strings.Contains(pdfBase, "liberal")
	hasScience := strings.Contains(pdfBase, "理") || strings.Contains(pdfBase, "science")
	if wantsLiberal && hasScience && !hasLiberal {
		return false
	}
	if wantsScience && hasLiberal && !hasScience {
		return false
	}
	return true
}

func specialRegionalCombination(slug string) []string {
	switch slug {
	case "hei_ji_liao":
		return []string{"黑龙江", "吉林", "辽宁"}
	case "hu_min":
		return []string{"上海", "福建"}
	case "jing_xiang_e_yun_qiong_gui_liberal", "jing_xiang_e_yun_qiong_gui_science":
		return []string{"北京", "湖南", "湖北", "云南", "海南", "贵州"}
	case "yue_yu_su_gui":
		return []string{"广东", "河南", "江苏", "广西"}
	case "yue_gui":
		return []string{"广东", "广西"}
	default:
		return nil
	}
}

func matchesRegionalCombination(pdfBase string, regions []string) bool {
	for _, region := range regions {
		if !strings.Contains(pdfBase, region) {
			return false
		}
	}
	return true
}

func primaryPaperToken(title string, slug string) string {
	if strings.Contains(slug, "national") || strings.Contains(title, "全国") {
		return "全国"
	}
	for _, item := range provinceOrder() {
		if strings.Contains(slug, item.slug) || strings.Contains(title, item.name) {
			return item.name
		}
	}
	return ""
}

func nationalPaperNumber(title string, slug string) string {
	for _, item := range []struct {
		token string
		value string
	}{
		{"national_paper_4", "4"}, {"national_4", "4"}, {"全国IV", "4"}, {"全国Ⅳ", "4"}, {"全国4", "4"}, {"全国四", "4"},
		{"national_paper_3", "3"}, {"national_3", "3"}, {"全国III", "3"}, {"全国Ⅲ", "3"}, {"全国3", "3"}, {"全国三", "3"},
		{"national_paper_2", "2"}, {"national_2", "2"}, {"全国II", "2"}, {"全国Ⅱ", "2"}, {"全国2", "2"}, {"全国二", "2"},
		{"national_paper_1", "1"}, {"national_1", "1"}, {"全国I", "1"}, {"全国Ⅰ", "1"}, {"全国1", "1"}, {"全国一", "1"},
	} {
		if strings.Contains(slug, item.token) || strings.Contains(title, item.token) {
			return item.value
		}
	}
	return ""
}

func wantsPostponedPaper(title string, slug string) bool {
	return hasMarker(title, slug, "postponed", "delayed", "延考")
}

func wantsPreliminaryPaper(title string, slug string) bool {
	return hasMarker(title, slug, "preliminary", "初试")
}

func hasMarker(title string, slug string, markers ...string) bool {
	value := strings.ToLower(title + " " + slug)
	for _, marker := range markers {
		if strings.Contains(value, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

func hasPDFMarker(pdf string, markers ...string) bool {
	return hasMarker("", filepath.ToSlash(pdf), markers...)
}

func nationalPaperLetter(title string, slug string) string {
	for _, item := range []struct {
		token string
		value string
	}{
		{"national_paper_a", "甲"}, {"全国甲", "甲"}, {"national_paper_b", "乙"}, {"全国乙", "乙"},
	} {
		if strings.Contains(slug, item.token) || strings.Contains(title, item.token) {
			return item.value
		}
	}
	return ""
}

func wantsOldCurriculum(title string, slug string) bool {
	normalizedTitle := normalizePaperName(title)
	return strings.Contains(slug, "old_curriculum") || strings.Contains(normalizedTitle, "旧课程")
}

func wantsNewCurriculum(title string, slug string) bool {
	normalizedTitle := normalizePaperName(title)
	return strings.Contains(slug, "new_curriculum") || strings.Contains(normalizedTitle, "新课程")
}

func wantsSpringPaper(title string, slug string) bool {
	normalizedTitle := normalizePaperName(title)
	return strings.Contains(slug, "spring") || strings.Contains(normalizedTitle, "春季")
}

func paperVariantToken(title string, slug string) string {
	parts := strings.Split(slug, "_")
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if isPaperVariantToken(last) {
			return last
		}
	}
	normalizedTitle := normalizePaperName(title)
	if normalizedTitle == "" {
		return ""
	}
	last := normalizedTitle[len(normalizedTitle)-1:]
	if isPaperVariantToken(last) {
		return last
	}
	return ""
}

func isPaperVariantToken(token string) bool {
	if token == "" {
		return false
	}
	if token == "a" || token == "b" || token == "c" || token == "d" {
		return true
	}
	if _, err := strconv.Atoi(token); err == nil {
		return true
	}
	return false
}

func paperMatchTokens(title string, slug string) []string {
	tokens := []string{}
	provinces := []string{"全国", "北京", "天津", "河北", "山西", "内蒙古", "辽宁", "吉林", "黑龙江", "上海", "江苏", "浙江", "安徽", "福建", "江西", "山东", "河南", "湖北", "湖南", "广东", "广西", "海南", "重庆", "四川", "贵州", "云南", "西藏", "陕西", "甘肃", "青海", "宁夏", "新疆"}
	for _, province := range provinces {
		if strings.Contains(title, province) {
			tokens = append(tokens, province)
		}
	}
	slugTokens := map[string]string{
		"national": "全国", "beijing": "北京", "tianjin": "天津", "hebei": "河北", "shanxi": "山西", "inner_mongolia": "内蒙古", "liaoning": "辽宁", "jilin": "吉林", "heilongjiang": "黑龙江", "shanghai": "上海", "jiangsu": "江苏", "zhejiang": "浙江", "anhui": "安徽", "fujian": "福建", "jiangxi": "江西", "shandong": "山东", "henan": "河南", "hubei": "湖北", "hunan": "湖南", "guangdong": "广东", "guangxi": "广西", "hainan": "海南", "chongqing": "重庆", "sichuan": "四川", "guizhou": "贵州", "yunnan": "云南", "tibet": "西藏", "shaanxi": "陕西", "gansu": "甘肃", "qinghai": "青海", "ningxia": "宁夏", "xinjiang": "新疆",
	}
	for key, value := range slugTokens {
		if strings.Contains(slug, key) {
			tokens = append(tokens, value)
		}
	}
	localTokens := map[string]string{
		"changzhou": "常州", "huaiyin": "淮阴", "lianyungang": "连云港", "nanjing": "南京", "nantong": "南通", "suzhou": "苏州", "wuxi": "无锡", "xuzhou": "徐州", "yancheng": "盐城", "yangzhou": "扬州", "zhenjiang": "镇江", "state_farm": "农垦", "zhuzhou": "株洲", "baise": "百色",
	}
	for key, value := range localTokens {
		if strings.Contains(slug, key) {
			tokens = append(tokens, value)
		}
	}
	if strings.Contains(slug, "city") {
		tokens = append(tokens, "市")
	}
	if strings.Contains(slug, "region") {
		tokens = append(tokens, "地区")
	}
	if strings.Contains(slug, "preliminary") || strings.Contains(title, "初试") {
		tokens = append(tokens, "初试")
	}
	if strings.Contains(title, "文") {
		tokens = append(tokens, "文")
	}
	if strings.Contains(title, "理") {
		tokens = append(tokens, "理")
	}
	if strings.Contains(title, "财经") || strings.Contains(slug, "finance") {
		tokens = append(tokens, "财经")
	}
	return uniqueStrings(tokens)
}

func normalizePaperName(s string) string {
	replacer := strings.NewReplacer(" ", "", "　", "", "年", "", "卷", "", "数学", "", "试题", "", "高考", "", "（", "", "）", "", "(", "", ")", "", "_", "", "-", "", ",", "", "，", "")
	return strings.ToLower(replacer.Replace(s))
}

func orderKeyForPaper(path string, title string) string {
	slug := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rank := "90"
	switch {
	case strings.Contains(slug, "new_gaokao") || strings.Contains(title, "新高考"):
		rank = "00"
	case strings.Contains(slug, "national") || strings.Contains(title, "全国"):
		rank = "10"
	case strings.Contains(slug, "new_curriculum") || strings.Contains(title, "新课标"):
		rank = "20"
	case strings.Contains(slug, "syllabus") || strings.Contains(title, "大纲"):
		rank = "30"
	default:
		for _, item := range provinceOrder() {
			if strings.Contains(slug, item.slug) || strings.Contains(title, item.name) {
				rank = fmt.Sprintf("40_%02d", item.code)
				break
			}
		}
	}
	return rank + "_" + slug
}

func provinceOrder() []struct {
	name string
	slug string
	code int
} {
	return []struct {
		name string
		slug string
		code int
	}{
		{"北京", "beijing", 11}, {"天津", "tianjin", 12}, {"河北", "hebei", 13}, {"山西", "shanxi", 14}, {"内蒙古", "inner_mongolia", 15},
		{"辽宁", "liaoning", 21}, {"吉林", "jilin", 22}, {"黑龙江", "heilongjiang", 23}, {"上海", "shanghai", 31}, {"江苏", "jiangsu", 32},
		{"浙江", "zhejiang", 33}, {"安徽", "anhui", 34}, {"福建", "fujian", 35}, {"江西", "jiangxi", 36}, {"山东", "shandong", 37},
		{"河南", "henan", 41}, {"湖北", "hubei", 42}, {"湖南", "hunan", 43}, {"广东", "guangdong", 44}, {"广西", "guangxi", 45},
		{"海南", "hainan", 46}, {"重庆", "chongqing", 50}, {"四川", "sichuan", 51}, {"贵州", "guizhou", 52}, {"云南", "yunnan", 53},
		{"西藏", "tibet", 54}, {"陕西", "shaanxi", 61}, {"甘肃", "gansu", 62}, {"青海", "qinghai", 63}, {"宁夏", "ningxia", 64},
		{"新疆", "xinjiang", 65},
	}
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func statusForEntry(sourcePDF string, scanHits int) string {
	switch {
	case sourcePDF == "":
		return "needs_source_mapping"
	case scanHits > 0:
		return "needs_precision"
	default:
		return "ready_for_pdf_review"
	}
}

func nextActionForEntry(sourcePDF string) string {
	if sourcePDF == "" {
		return "map_source_pdf_before_stage1"
	}
	return "stage1_audit_retypeset"
}

func formatWorklistTSV(entries []worklistEntry) string {
	var out strings.Builder
	out.WriteString("year\torder\tcontent_path\tsource_pdf\ttitle\tscan_hits\tpriority\tstatus\tstage1\tstage2\tnext_action\n")
	for _, e := range entries {
		fmt.Fprintf(&out, "%d\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\n",
			e.Year,
			e.Order,
			e.ContentPath,
			e.SourcePDF,
			strings.ReplaceAll(e.Title, "\t", " "),
			e.ScanHits,
			e.Priority,
			e.Status,
			e.Stage1,
			e.Stage2,
			e.NextAction,
		)
	}
	return out.String()
}

func exitWorklistErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

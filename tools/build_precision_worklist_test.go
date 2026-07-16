package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestBuildPrecisionWorklistMatchesPDFScanHitsAndOrdersOldToNew(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{
		filepath.Join("content", "1999"),
		filepath.Join("content", "2000"),
		filepath.Join("source", "普通高考", "1999"),
		filepath.Join("source", "普通高考", "2000"),
	} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}

	tex1999 := filepath.Join(dir, "content", "1999", "national_liberal.tex")
	tex2000 := filepath.Join(dir, "content", "2000", "guangdong.tex")
	if err := os.WriteFile(tex1999, []byte("\\chapter{1999年全国卷（文）}\n\\begin{problem}\n已知 x=1.\n\\end{problem}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tex2000, []byte("\\chapter{2000年广东卷}\n\\begin{problem}\n已知 y=1.\n\\end{problem}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pdf1999 := filepath.Join(dir, "source", "普通高考", "1999", "1999全国文.pdf")
	pdf2000 := filepath.Join(dir, "source", "普通高考", "2000", "2000广东.pdf")
	if err := os.WriteFile(pdf1999, []byte("%PDF-1.4\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdf2000, []byte("%PDF-1.4\n"), 0644); err != nil {
		t.Fatal(err)
	}
	scanPath := filepath.Join(dir, "scan.jsonl")
	scanRows := strings.Join([]string{
		`{"category":"naked_latin_math","zone":"problem","path":"` + filepath.ToSlash(tex1999) + `","line":3,"text":"已知 x=1."}`,
		`{"category":"naked_latin_math","zone":"problem","path":"` + filepath.ToSlash(tex2000) + `","line":3,"text":"已知 y=1."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(scanPath, []byte(scanRows), 0644); err != nil {
		t.Fatal(err)
	}

	entries, err := buildPrecisionWorklist(worklistOptions{
		ContentRoot: filepath.Join(dir, "content"),
		SourceRoot:  filepath.Join(dir, "source"),
		ScanJSONL:   scanPath,
	})
	if err != nil {
		t.Fatalf("buildPrecisionWorklist failed: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Year != 1999 || entries[1].Year != 2000 {
		t.Fatalf("worklist order = %d, %d; want old-to-new", entries[0].Year, entries[1].Year)
	}
	if entries[0].ScanHits != 1 {
		t.Fatalf("ScanHits = %d, want 1", entries[0].ScanHits)
	}
	if entries[0].SourcePDF != filepath.ToSlash(pdf1999) {
		t.Fatalf("SourcePDF = %q, want %q", entries[0].SourcePDF, filepath.ToSlash(pdf1999))
	}
	if !strings.Contains(formatWorklistTSV(entries), "content_path\tsource_pdf") {
		t.Fatalf("TSV header missing expected columns")
	}
	if !strings.Contains(formatWorklistTSV(entries), "stage1\tstage2\tnext_action") {
		t.Fatalf("TSV header missing precision loop columns")
	}
	if entries[0].Stage1 != "pending_audit_retypeset" || entries[0].Stage2 != "pending_fresh_agent_review_loop" {
		t.Fatalf("precision loop stages = %q, %q", entries[0].Stage1, entries[0].Stage2)
	}
	if entries[0].NextAction != "stage1_audit_retypeset" {
		t.Fatalf("NextAction = %q, want stage1_audit_retypeset", entries[0].NextAction)
	}
}

func TestBestSourcePDFDoesNotUseYearOnlyWhenAmbiguous(t *testing.T) {
	pdfs := []string{
		"source/春季高考/2026/2026上海春季.pdf",
		"source/普通高考/2026/2026全国I.pdf",
	}
	got := bestSourcePDF("content/2026/tianjin.tex", "2026年天津卷", 2026, pdfs)
	if got != "" {
		t.Fatalf("ambiguous year-only match = %q, want empty", got)
	}
}

func TestBestSourcePDFMapsRepositoryNamingForMissingSources(t *testing.T) {
	tests := []struct {
		content string
		title   string
		year    int
		pdf     string
	}{
		{"content/1991/sannan.tex", "1991年三南卷", 1991, "source/普通高考/1991/1991三南(湖南,海南,云南).pdf"},
		{"content/2020/new_gaokao_paper_1.tex", "2020年新高考I卷", 2020, "source/普通高考/2020/2020新高考1(山东).pdf"},
		{"content/2021/new_gaokao_paper_2.tex", "2021年新高考II卷", 2021, "source/普通高考/2021/2021新高考2(海南,辽宁,重庆).pdf"},
		{"content/2024/national_paper_a_liberal.tex", "2024年全国甲卷（文）", 2024, "source/普通高考/2024/2024全国文(西藏,四川,内蒙古,陕西,青海,宁夏).pdf"},
		{"content/2024/national_paper_a_science.tex", "2024年全国甲卷（理）", 2024, "source/普通高考/2024/2024全国理(西藏,四川,内蒙古,陕西,青海,宁夏).pdf"},
	}
	for _, tt := range tests {
		if got := bestSourcePDF(tt.content, tt.title, tt.year, []string{tt.pdf, filepath.Join(filepath.Dir(tt.pdf), fmt.Sprintf("%d北京.pdf", tt.year))}); got != tt.pdf {
			t.Errorf("bestSourcePDF(%q) = %q, want %q", tt.content, got, tt.pdf)
		}
	}
}

func TestBuildPrecisionWorklistMarksMissingSourceMapping(t *testing.T) {
	dir := t.TempDir()
	contentDir := filepath.Join(dir, "content", "1957")
	sourceDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(contentDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sourceDir, 0755); err != nil {
		t.Fatal(err)
	}
	tex := filepath.Join(contentDir, "national.tex")
	if err := os.WriteFile(tex, []byte("\\chapter{1957年全国卷}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	entries, err := buildPrecisionWorklist(worklistOptions{
		ContentRoot: filepath.Join(dir, "content"),
		SourceRoot:  sourceDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Status != "needs_source_mapping" {
		t.Fatalf("Status = %q, want needs_source_mapping", entries[0].Status)
	}
	if entries[0].NextAction != "map_source_pdf_before_stage1" {
		t.Fatalf("NextAction = %q, want map_source_pdf_before_stage1", entries[0].NextAction)
	}
}

func TestBestSourcePDFMapsPlainYearNationalAndFinance(t *testing.T) {
	pdfs := []string{
		"source/普通高考/1957/1957.pdf",
		"source/普通高考/1957/1957财经类.pdf",
	}
	if got := bestSourcePDF("content/1957/national.tex", "1957年全国卷", 1957, pdfs); got != pdfs[0] {
		t.Fatalf("national source = %q, want %q", got, pdfs[0])
	}
	if got := bestSourcePDF("content/1957/finance.tex", "1957年财经类", 1957, pdfs); got != pdfs[1] {
		t.Fatalf("finance source = %q, want %q", got, pdfs[1])
	}
}

func TestBestSourcePDFMapsVariantSuffixes(t *testing.T) {
	pdfs := []string{
		"source/普通高考/1977/1977山东A.pdf",
		"source/普通高考/1977/1977山东B.pdf",
	}
	if got := bestSourcePDF("content/1977/shandong_a.tex", "1977年山东A卷", 1977, pdfs); got != pdfs[0] {
		t.Fatalf("shandong_a source = %q, want %q", got, pdfs[0])
	}
	if got := bestSourcePDF("content/1977/shandong_b.tex", "1977年山东B卷", 1977, pdfs); got != pdfs[1] {
		t.Fatalf("shandong_b source = %q, want %q", got, pdfs[1])
	}
}

func TestBestSourcePDFMapsOldAndNewCurriculumExactly(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2002/2002全国新课程文.pdf",
		"source/普通高考/2002/2002全国新课程理.pdf",
		"source/普通高考/2002/2002全国旧课程文.pdf",
		"source/普通高考/2002/2002全国旧课程理.pdf",
	}
	if got := bestSourcePDF("content/2002/national_old_curriculum_liberal.tex", "2002年全国旧课程卷（文）", 2002, pdfs); got != pdfs[2] {
		t.Fatalf("old curriculum liberal source = %q, want %q", got, pdfs[2])
	}
	if got := bestSourcePDF("content/2002/national_old_curriculum_science.tex", "2002年全国旧课程卷（理）", 2002, pdfs); got != pdfs[3] {
		t.Fatalf("old curriculum science source = %q, want %q", got, pdfs[3])
	}
	if got := bestSourcePDF("content/2002/national_new_curriculum_liberal.tex", "2002年全国新课程文（文）", 2002, pdfs); got != pdfs[0] {
		t.Fatalf("new curriculum liberal source = %q, want %q", got, pdfs[0])
	}
	if got := bestSourcePDF("content/2002/national_new_curriculum_science.tex", "2002年全国新课程理（理）", 2002, pdfs); got != pdfs[1] {
		t.Fatalf("new curriculum science source = %q, want %q", got, pdfs[1])
	}
}

func TestBestSourcePDFMapsSyllabusAndNonNationalNewCurriculumFamiliesExactly(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2007/2007上海文.pdf",
		"source/普通高考/2007/2007上海理.pdf",
		"source/普通高考/2007/2007大纲文.pdf",
		"source/普通高考/2007/2007大纲理.pdf",
		"source/普通高考/2007/2007大纲1文.pdf",
		"source/普通高考/2007/2007大纲1理.pdf",
		"source/普通高考/2007/2007大纲2文.pdf",
		"source/普通高考/2007/2007大纲2理.pdf",
		"source/普通高考/2007/2007新课标文.pdf",
		"source/普通高考/2007/2007新课标理.pdf",
		"source/普通高考/2007/2007新课标1文.pdf",
		"source/普通高考/2007/2007新课标1理.pdf",
		"source/普通高考/2007/2007新课标2文.pdf",
		"source/普通高考/2007/2007新课标2理.pdf",
	}
	tests := []struct {
		name  string
		path  string
		title string
		want  string
	}{
		{"syllabus I liberal", "content/2007/syllabus_paper_1_liberal.tex", "2007年大纲I卷（文）", pdfs[4]},
		{"syllabus I science", "content/2007/syllabus_paper_1_science.tex", "2007年大纲I卷（理）", pdfs[5]},
		{"syllabus II liberal", "content/2007/syllabus_paper_2_liberal.tex", "2007年大纲II卷（文）", pdfs[6]},
		{"syllabus II science", "content/2007/syllabus_paper_2_science.tex", "2007年大纲II卷（理）", pdfs[7]},
		{"syllabus unnumbered liberal", "content/2007/syllabus_liberal.tex", "2007年大纲卷（文）", pdfs[2]},
		{"syllabus unnumbered science", "content/2007/syllabus_science.tex", "2007年大纲卷（理）", pdfs[3]},
		{"new curriculum I liberal", "content/2007/new_curriculum_paper_1_liberal.tex", "2007年新课标I卷（文）", pdfs[10]},
		{"new curriculum I science", "content/2007/new_curriculum_paper_1_science.tex", "2007年新课标I卷（理）", pdfs[11]},
		{"new curriculum II liberal", "content/2007/new_curriculum_paper_2_liberal.tex", "2007年新课标II卷（文）", pdfs[12]},
		{"new curriculum II science", "content/2007/new_curriculum_paper_2_science.tex", "2007年新课标II卷（理）", pdfs[13]},
		{"new curriculum unnumbered liberal", "content/2007/new_curriculum_liberal.tex", "2007年新课标卷（文）", pdfs[8]},
		{"new curriculum unnumbered science", "content/2007/new_curriculum_science.tex", "2007年新课标卷（理）", pdfs[9]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bestSourcePDF(tt.path, tt.title, 2007, pdfs); got != tt.want {
				t.Fatalf("bestSourcePDF(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestBestSourcePDFMapsRenamedFamiliesToLegacySourceAliases(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2009/2009旧课程文.pdf",
		"source/普通高考/2009/2009旧课程理.pdf",
		"source/普通高考/2009/2009新课程文.pdf",
		"source/普通高考/2009/2009新课程理.pdf",
		"source/普通高考/2009/2009上海文.pdf",
		"source/普通高考/2009/2009全国文.pdf",
		"source/普通高考/2009/2009全国理.pdf",
	}
	tests := []struct {
		name  string
		path  string
		title string
		want  string
	}{
		{"syllabus liberal legacy alias", "content/2009/syllabus_liberal.tex", "2009年大纲卷（文）", pdfs[0]},
		{"syllabus science legacy alias", "content/2009/syllabus_science.tex", "2009年大纲卷（理）", pdfs[1]},
		{"new curriculum liberal legacy alias", "content/2009/new_curriculum_liberal.tex", "2009年新课标卷（文）", pdfs[2]},
		{"new curriculum science legacy alias", "content/2009/new_curriculum_science.tex", "2009年新课标卷（理）", pdfs[3]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bestSourcePDF(tt.path, tt.title, 2009, pdfs); got != tt.want {
				t.Fatalf("bestSourcePDF(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestOrderKeyForPaperUsesUnifiedFamilyOrder(t *testing.T) {
	tests := []struct {
		name   string
		papers []struct {
			path  string
			title string
		}
		want []string
	}{
		{
			name: "new curriculum then syllabus then local",
			papers: []struct {
				path  string
				title string
			}{
				{"content/2009/shanghai.tex", "2009年上海卷"},
				{"content/2009/syllabus_liberal.tex", "2009年大纲卷（文）"},
				{"content/2009/new_curriculum_liberal.tex", "2009年新课标卷（文）"},
			},
			want: []string{"new_curriculum_liberal.tex", "syllabus_liberal.tex", "shanghai.tex"},
		},
		{
			name: "national then local",
			papers: []struct {
				path  string
				title string
			}{
				{"content/2020/shanghai.tex", "2020年上海卷"},
				{"content/2020/national.tex", "2020年全国卷"},
			},
			want: []string{"national.tex", "shanghai.tex"},
		},
		{
			name: "new gaokao then national then local",
			papers: []struct {
				path  string
				title string
			}{
				{"content/2020/shanghai.tex", "2020年上海卷"},
				{"content/2020/national_paper_1.tex", "2020年全国I卷"},
				{"content/2020/new_gaokao_paper_1.tex", "2020年新高考I卷"},
			},
			want: []string{"new_gaokao_paper_1.tex", "national_paper_1.tex", "shanghai.tex"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			papers := append([]struct {
				path  string
				title string
			}{}, tt.papers...)
			sort.Slice(papers, func(i, j int) bool {
				return orderKeyForPaper(papers[i].path, papers[i].title) < orderKeyForPaper(papers[j].path, papers[j].title)
			})
			got := make([]string, len(papers))
			for i, paper := range papers {
				got[i] = filepath.Base(paper.path)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("order = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBestSourcePDFMapsLegacyRegionalCombinationSlugsExactly(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		title string
		year  int
		want  string
		pdfs  []string
	}{
		{
			name:  "heilongjiang jilin liaoning",
			path:  "content/1958/hei_ji_liao.tex",
			title: "1958年黑吉辽卷",
			year:  1958,
			want:  "source/普通高考/1958/1958黑龙江,吉林,辽宁.pdf",
			pdfs: []string{
				"source/普通高考/1958/1958上海.pdf",
				"source/普通高考/1958/1958黑龙江,吉林,辽宁.pdf",
				"source/普通高考/1958/1958北京.pdf",
			},
		},
		{
			name:  "shanghai fujian",
			path:  "content/1958/hu_min.tex",
			title: "1958年沪闽卷",
			year:  1958,
			want:  "source/普通高考/1958/1958华东(上海,福建).pdf",
			pdfs: []string{
				"source/普通高考/1958/1958上海.pdf",
				"source/普通高考/1958/1958华东(上海,福建).pdf",
				"source/普通高考/1958/1958福建.pdf",
			},
		},
		{
			name:  "guangdong henan jiangsu guangxi",
			path:  "content/2002/yue_yu_su_gui.tex",
			title: "2002年粤豫苏桂卷",
			year:  2002,
			want:  "source/普通高考/2002/2002广东,河南,江苏,广西.pdf",
			pdfs: []string{
				"source/普通高考/2002/2002上海文.pdf",
				"source/普通高考/2002/2002广东,河南,江苏,广西.pdf",
				"source/普通高考/2002/2002全国新课程文.pdf",
			},
		},
		{
			name:  "guangdong guangxi",
			path:  "content/2003/yue_gui.tex",
			title: "2003年粤桂卷",
			year:  2003,
			want:  "source/普通高考/2003/2003广东,广西.pdf",
			pdfs: []string{
				"source/普通高考/2003/2003上海文.pdf",
				"source/普通高考/2003/2003广东,广西.pdf",
				"source/普通高考/2003/2003全国旧课程文.pdf",
			},
		},
		{
			name:  "beijing hunan hubei yunnan hainan guizhou liberal",
			path:  "content/1993/jing_xiang_e_yun_qiong_gui_liberal.tex",
			title: "1993年京湘鄂云琼贵卷（文）",
			year:  1993,
			want:  "source/普通高考/1993/1993新高考文(北京,湖南,湖北,云南,海南,贵州).pdf",
			pdfs: []string{
				"source/普通高考/1993/1993全国文.pdf",
				"source/普通高考/1993/1993新高考文(北京,湖南,湖北,云南,海南,贵州).pdf",
				"source/普通高考/1993/1993新高考理(北京,湖南,湖北,云南,海南,贵州).pdf",
			},
		},
		{
			name:  "beijing hunan hubei yunnan hainan guizhou science",
			path:  "content/1993/jing_xiang_e_yun_qiong_gui_science.tex",
			title: "1993年京湘鄂云琼贵卷（理）",
			year:  1993,
			want:  "source/普通高考/1993/1993新高考理(北京,湖南,湖北,云南,海南,贵州).pdf",
			pdfs: []string{
				"source/普通高考/1993/1993全国理.pdf",
				"source/普通高考/1993/1993新高考文(北京,湖南,湖北,云南,海南,贵州).pdf",
				"source/普通高考/1993/1993新高考理(北京,湖南,湖北,云南,海南,贵州).pdf",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bestSourcePDF(tt.path, tt.title, tt.year, tt.pdfs); got != tt.want {
				t.Fatalf("bestSourcePDF(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestBestSourcePDFDoesNotMapRegularPaperToSpringPDF(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2002/2002北京文.pdf",
		"source/普通高考/2002/2002北京理.pdf",
		"source/春季高考/2002/2002春季北京,安徽,内蒙古文.pdf",
		"source/春季高考/2002/2002春季北京,安徽,内蒙古理.pdf",
	}
	if got := bestSourcePDF("content/2002/beijing_liberal.tex", "2002年北京卷（文）", 2002, pdfs); got != pdfs[0] {
		t.Fatalf("regular beijing liberal source = %q, want %q", got, pdfs[0])
	}
	if got := bestSourcePDF("content/2002/beijing_science.tex", "2002年北京卷（理）", 2002, pdfs); got != pdfs[1] {
		t.Fatalf("regular beijing science source = %q, want %q", got, pdfs[1])
	}
	if got := bestSourcePDF("content/2002/beijing_spring_liberal.tex", "2002年北京春季卷（文）", 2002, pdfs); got != pdfs[2] {
		t.Fatalf("spring beijing liberal source = %q, want %q", got, pdfs[2])
	}
}

func TestBestSourcePDFMapsNationalNumberedPapers(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2020/2020全国1文(河南,河北,山西,江西,湖北,湖南,广东,安徽,福建).pdf",
		"source/普通高考/2020/2020全国1理(河南,河北,山西,江西,湖北,湖南,广东,安徽,福建).pdf",
		"source/普通高考/2020/2020全国2文(甘肃,青海,内蒙古,黑龙江,吉林,辽宁.宁夏,新疆,陕西,重庆).pdf",
		"source/普通高考/2020/2020全国2理(甘肃,青海,内蒙古,黑龙江,吉林,辽宁.宁夏,新疆,陕西,重庆).pdf",
		"source/普通高考/2020/2020全国3文(云南,广西,贵州,西藏,四川).pdf",
		"source/普通高考/2020/2020全国3理(云南,广西,贵州,西藏,四川).pdf",
	}
	if got := bestSourcePDF("content/2020/national_paper_2_liberal.tex", "2020年全国II卷（文）", 2020, pdfs); got != pdfs[2] {
		t.Fatalf("national II liberal source = %q, want %q", got, pdfs[2])
	}
	if got := bestSourcePDF("content/2020/national_paper_3_science.tex", "2020年全国III卷（理）", 2020, pdfs); got != pdfs[5] {
		t.Fatalf("national III science source = %q, want %q", got, pdfs[5])
	}
}

func TestBestSourcePDFMapsNationalFourAndVariantMarkers(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		title string
		year  int
		want  string
	}{
		{
			name:  "national four liberal",
			path:  "content/2004/national_paper_4_liberal.tex",
			title: "2004年全国IV卷（文）",
			year:  2004,
			want:  "source/普通高考/2004/2004全国4文.pdf",
		},
		{
			name:  "national four science",
			path:  "content/2004/national_paper_4_science.tex",
			title: "2004年全国Ⅳ卷（理）",
			year:  2004,
			want:  "source/普通高考/2004/2004全国4理.pdf",
		},
		{
			name:  "postponed slug",
			path:  "content/2008/sichuan_liberal_postponed.tex",
			title: "2008年四川卷（文）",
			year:  2008,
			want:  "source/普通高考/2008/延考/2008四川文延考.pdf",
		},
		{
			name:  "ordinary excludes postponed",
			path:  "content/2008/sichuan_liberal.tex",
			title: "2008年四川卷（文）",
			year:  2008,
			want:  "source/普通高考/2008/2008四川文.pdf",
		},
		{
			name:  "preliminary title",
			path:  "content/1977/jiangsu_nantong.tex",
			title: "1977年江苏南通市初试卷",
			year:  1977,
			want:  "source/普通高考/1977/初试/1977江苏南通市初试.pdf",
		},
		{
			name:  "ordinary excludes preliminary",
			path:  "content/1977/jiangsu_nantong.tex",
			title: "1977年江苏南通卷",
			year:  1977,
			want:  "source/普通高考/1977/1977江苏南通.pdf",
		},
	}
	pdfs := []string{
		"source/普通高考/2004/2004全国1文.pdf",
		"source/普通高考/2004/2004全国1理.pdf",
		"source/普通高考/2004/2004全国4文.pdf",
		"source/普通高考/2004/2004全国4理.pdf",
		"source/普通高考/2008/2008四川文.pdf",
		"source/普通高考/2008/延考/2008四川文延考.pdf",
		"source/普通高考/1977/1977江苏南通.pdf",
		"source/普通高考/1977/初试/1977江苏南通市初试.pdf",
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := bestSourcePDF(test.path, test.title, test.year, pdfs); got != test.want {
				t.Fatalf("source = %q, want %q", got, test.want)
			}
		})
	}
}

func TestBestSourcePDFPrefersLocalProvinceOverNationalSharedPDF(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2020/2020全国1文(河南,河北,山西,江西,湖北,湖南,广东,安徽,福建).pdf",
		"source/普通高考/2020/2020全国1理(河南,河北,山西,江西,湖北,湖南,广东,安徽,福建).pdf",
		"source/普通高考/2020/2020北京.pdf",
	}
	if got := bestSourcePDF("content/2020/beijing_liberal.tex", "2020年北京卷（文）", 2020, pdfs); got != pdfs[2] {
		t.Fatalf("beijing liberal source = %q, want %q", got, pdfs[2])
	}
	if got := bestSourcePDF("content/2020/beijing_science.tex", "2020年北京卷（理）", 2020, pdfs); got != pdfs[2] {
		t.Fatalf("beijing science source = %q, want %q", got, pdfs[2])
	}
}

func TestBestSourcePDFDoesNotFallbackToWrongProvinceWhenOnlyGenderMatches(t *testing.T) {
	pdfs := []string{
		"source/普通高考/2007/2007上海文.pdf",
		"source/普通高考/2007/2007上海理.pdf",
		"source/普通高考/2007/2002大纲2文(黑龙江,吉林,贵州,新疆,内蒙古,青海,云南,西藏,甘肃).pdf",
		"source/普通高考/2007/2002大纲2理(黑龙江,吉林,贵州,新疆,内蒙古,青海,云南,西藏,甘肃).pdf",
	}
	if got := bestSourcePDF("content/2007/jilin_liberal.tex", "2007年吉林卷（文）", 2007, pdfs); got != "" {
		t.Fatalf("jilin liberal fallback source = %q, want empty", got)
	}
	if got := bestSourcePDF("content/2007/jilin_science.tex", "2007年吉林卷（理）", 2007, pdfs); got != "" {
		t.Fatalf("jilin science fallback source = %q, want empty", got)
	}
}

func TestBestSourcePDFMapsJiangsuLocalPreliminary(t *testing.T) {
	pdfs := []string{
		"source/普通高考/1977/1977江苏.pdf",
		"source/普通高考/1977/初试/1977江苏连云港市初试.pdf",
		"source/普通高考/1977/初试/1977江苏苏州地区初试.pdf",
	}
	if got := bestSourcePDF("content/1977/jiangsu_lianyungang_city.tex", "1977年江苏连云港市初试卷", 1977, pdfs); got != pdfs[1] {
		t.Fatalf("lianyungang source = %q, want %q", got, pdfs[1])
	}
	if got := bestSourcePDF("content/1977/jiangsu_suzhou_region.tex", "1977年江苏卷", 1977, pdfs); got != pdfs[0] {
		t.Fatalf("suzhou region source = %q, want %q", got, pdfs[0])
	}
}

func TestBestSourcePDFMapsGuangxiBaise(t *testing.T) {
	pdfs := []string{
		"source/普通高考/1977/1977广西文.pdf",
		"source/普通高考/1977/1977广西理.pdf",
		"source/普通高考/1977/1977广西百色文.pdf",
		"source/普通高考/1977/1977广西百色理.pdf",
	}
	if got := bestSourcePDF("content/1977/guangxi_baise_liberal.tex", "1977年广西百色卷（文）", 1977, pdfs); got != pdfs[2] {
		t.Fatalf("guangxi baise liberal source = %q, want %q", got, pdfs[2])
	}
	if got := bestSourcePDF("content/1977/guangxi_baise_science.tex", "1977年广西百色卷（理）", 1977, pdfs); got != pdfs[3] {
		t.Fatalf("guangxi baise science source = %q, want %q", got, pdfs[3])
	}
}

func TestBestSourcePDFMapsHunanZhuzhou(t *testing.T) {
	pdfs := []string{
		"source/普通高考/1977/1977湖南.pdf",
		"source/普通高考/1977/1977湖南株洲.pdf",
	}
	if got := bestSourcePDF("content/1977/hunan_zhuzhou_pilot.tex", "1977年湖南株洲卷（试点）", 1977, pdfs); got != pdfs[1] {
		t.Fatalf("hunan zhuzhou source = %q, want %q", got, pdfs[1])
	}
}

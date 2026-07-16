package main

import (
	"strings"
	"testing"
)

func TestNormalizeIndexInputsOrdersScienceBeforeLiberal(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2018/tianjin_liberal.tex}`,
		`\input{content/2018/tianjin_science.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	want := strings.Join([]string{
		`\input{content/2018/tianjin_science.tex}`,
		`\input{content/2018/tianjin_liberal.tex}`,
	}, "\n") + "\n"

	if got != want {
		t.Fatalf("normalized index = %q, want %q", got, want)
	}
}

func TestNormalizeIndexInputsDropsDuplicateUnifiedScience(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2020/beijing.tex}`,
		`\input{content/2020/beijing_liberal.tex}`,
		`\input{content/2020/beijing_science.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	if strings.Contains(got, "beijing_liberal") || strings.Contains(got, "beijing_science") {
		t.Fatalf("duplicate liberal/science entries were not removed: %q", got)
	}
	if !strings.Contains(got, `\input{content/2020/beijing.tex}`) {
		t.Fatalf("unified entry was removed: %q", got)
	}
}

func TestNormalizeIndexInputsOrdersCategories(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2024/shanghai.tex}`,
		`\input{content/2024/syllabus_science.tex}`,
		`\input{content/2024/new_curriculum_science.tex}`,
		`\input{content/2024/national_paper_1.tex}`,
		`\input{content/2024/new_gaokao_paper_1.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	want := strings.Join([]string{
		`\input{content/2024/new_gaokao_paper_1.tex}`,
		`\input{content/2024/national_paper_1.tex}`,
		`\input{content/2024/new_curriculum_science.tex}`,
		`\input{content/2024/syllabus_science.tex}`,
		`\input{content/2024/shanghai.tex}`,
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("normalized index = %q, want %q", got, want)
	}
}

func TestNormalizeIndexInputsOrdersScienceBeforeLiberalWithSeason(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2003/jing_meng_wan_liberal_spring.tex}`,
		`\input{content/2003/jing_meng_wan_science_spring.tex}`,
		`\input{content/2003/beijing_liberal_autumn.tex}`,
		`\input{content/2003/beijing_science_autumn.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	want := strings.Join([]string{
		`\input{content/2003/jing_meng_wan_science_spring.tex}`,
		`\input{content/2003/jing_meng_wan_liberal_spring.tex}`,
		`\input{content/2003/beijing_science_autumn.tex}`,
		`\input{content/2003/beijing_liberal_autumn.tex}`,
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("normalized index = %q, want %q", got, want)
	}
}

func TestNormalizeIndexInputsPreservesLocalRelativeOrder(t *testing.T) {
	input := strings.Join([]string{
		`\input{content/2024/shanghai.tex}`,
		`\input{content/2024/beijing.tex}`,
		`\input{content/2024/tianjin.tex}`,
	}, "\n") + "\n"

	got := normalizeIndexInputs(input)
	if got != input {
		t.Fatalf("local relative order changed: got %q, want %q", got, input)
	}
}

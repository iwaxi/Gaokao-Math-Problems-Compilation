package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoverYearsPreservesEntryOrder(t *testing.T) {
	root := t.TempDir()
	entry := `
\addtocontents{toc}{\protect\contentsline{part}{2026年}{}{}}%
\input{./index/2026.tex}
\addtocontents{toc}{\protect\contentsline{part}{2025年}{}{}}%
\input{./index/2025.tex}
`
	if err := os.WriteFile(filepath.Join(root, "Compilation-answer.tex"), []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := DiscoverYears(root, "Compilation-answer.tex")
	if err != nil {
		t.Fatal(err)
	}
	want := []YearUnit{
		{ID: "2026", PartTitle: "2026年", IndexPath: "index/2026.tex"},
		{ID: "2025", PartTitle: "2025年", IndexPath: "index/2025.tex"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("years = %#v, want %#v", got, want)
	}
}

func TestRunBoundedRespectsWorkerLimit(t *testing.T) {
	items := []int{1, 2, 3, 4, 5, 6}
	var active int32
	var maximum int32
	err := RunBounded(context.Background(), items, 2, func(_ context.Context, _ int) error {
		current := atomic.AddInt32(&active, 1)
		for {
			observed := atomic.LoadInt32(&maximum)
			if current <= observed || atomic.CompareAndSwapInt32(&maximum, observed, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if maximum > 2 {
		t.Fatalf("maximum concurrency = %d, want <= 2", maximum)
	}
}

func TestRenderYearWrapperSetsGlobalPageAndKeepsIndexInput(t *testing.T) {
	unit := YearUnit{ID: "2026", PartTitle: "2026年", IndexPath: "index/2026.tex"}
	wrapper := RenderYearWrapper(unit, 123)
	for _, required := range []string{
		`\input{styles.tex}`,
		`\makeatletter\@starttoc{toc}\makeatother`,
		`\mainmatter`,
		`\setcounter{page}{123}`,
		`\contentsline{part}{2026年}{}{}`,
		`\input{index/2026.tex}`,
	} {
		if !strings.Contains(wrapper, required) {
			t.Fatalf("wrapper missing %q:\n%s", required, wrapper)
		}
	}
}

func TestAssignYearOffsetsUsesCumulativePageCounts(t *testing.T) {
	units := []YearUnit{{ID: "2026", Pages: 60}, {ID: "2025", Pages: 100}, {ID: "2024", Pages: 80}}
	got := AssignYearOffsets(units)
	want := []YearUnit{{ID: "2026", Pages: 60, StartPage: 1}, {ID: "2025", Pages: 100, StartPage: 61}, {ID: "2024", Pages: 80, StartPage: 161}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("offsets = %#v, want %#v", got, want)
	}
}

func TestParseOutputPagesHandlesWrappedLogLine(t *testing.T) {
	pages, err := ParseOutputPages("Output written on path/file.xdv (123 pages,\n456 bytes).\n")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 123 {
		t.Fatalf("pages = %d, want 123", pages)
	}
}

func TestParseOutputPagesHandlesSingularPage(t *testing.T) {
	pages, err := ParseOutputPages("Output written on file.xdv (1 page, 27720 bytes).\n")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 1 {
		t.Fatalf("pages = %d, want 1", pages)
	}
}

func TestRenderFrontmatterWrapperContainsOnlyTOC(t *testing.T) {
	wrapper := RenderFrontmatterWrapper()
	for _, required := range []string{`\input{styles.tex}`, `\frontmatter`, `\setcounter{tocdepth}{0}`, `\tableofcontents`} {
		if !strings.Contains(wrapper, required) {
			t.Fatalf("frontmatter wrapper missing %q:\n%s", required, wrapper)
		}
	}
	if strings.Contains(wrapper, `\mainmatter`) {
		t.Fatalf("frontmatter wrapper contains mainmatter:\n%s", wrapper)
	}
}

package main

import (
	"reflect"
	"testing"
)

func TestDeterministicSamplePagesIncludesFrontMatterAndRange(t *testing.T) {
	got := DeterministicSamplePages(100)
	want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 25, 50, 75, 100}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
}

func TestDeterministicSamplePagesHandlesShortDocuments(t *testing.T) {
	got := DeterministicSamplePages(4)
	want := []int{1, 2, 3, 4}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
}

func TestValidationResultPassRequiresAllChecks(t *testing.T) {
	result := ValidationResult{
		PageCountEqual: true,
		TextEqual:      true,
		RenderedEqual:  true,
	}
	result.Finalize()
	if !result.Valid {
		t.Fatal("all checks passed but Valid = false")
	}
	result.TextEqual = false
	result.Finalize()
	if result.Valid {
		t.Fatal("text mismatch but Valid = true")
	}
}

func TestParsePageCount(t *testing.T) {
	pages, err := ParsePageCount("Title: example\nPages:           3726\n")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 3726 {
		t.Fatalf("pages = %d, want 3726", pages)
	}
}

func TestMismatchedTextPagesReportsPhysicalPages(t *testing.T) {
	reference := []byte("page one\fpage two\fpage three\f")
	candidate := []byte("page one\fPAGE TWO\fpage three\f")
	got := MismatchedTextPages(reference, candidate)
	want := []int{2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mismatched pages = %v, want %v", got, want)
	}
}

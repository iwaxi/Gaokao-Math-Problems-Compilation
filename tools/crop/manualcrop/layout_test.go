package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/cropcore"
)

func TestLayoutStoreWritesSortedZeroTrimDeclarations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manual_image_layout.tex")
	store, err := NewLayoutStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("img/2024/paper/q2.png", 4.2); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("img/2024/paper/q1.png", 6.4); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	first := `\FigureLayoutDeclare{img/2024/paper/q1.png}{6.4cm}{0bp 0bp 0bp 0bp}`
	second := `\FigureLayoutDeclare{img/2024/paper/q2.png}{4.2cm}{0bp 0bp 0bp 0bp}`
	if !strings.Contains(text, first) || !strings.Contains(text, second) {
		t.Fatalf("layout file missing declarations:\n%s", text)
	}
	if strings.Index(text, first) > strings.Index(text, second) {
		t.Fatalf("declarations not sorted:\n%s", text)
	}
	if width, ok := store.Get("img/2024/paper/q1.png"); !ok || width != 6.4 {
		t.Fatalf("Get width=%v ok=%v", width, ok)
	}
}

func TestLayoutStoreRejectsUnsafeOrInvalidEntries(t *testing.T) {
	store, err := NewLayoutStore(filepath.Join(t.TempDir(), "manual.tex"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		path  string
		width float64
	}{
		{path: "../escape.png", width: 5},
		{path: "img/a/{bad}.png", width: 5},
		{path: "img/a/good.png", width: 0},
	}
	for _, test := range tests {
		if err := store.Set(test.path, test.width); err == nil {
			t.Fatalf("Set(%q,%v) succeeded", test.path, test.width)
		}
	}
}

func TestChooseWidthUsesRequestedManualAutomaticExplicitThenNatural(t *testing.T) {
	box := cropcore.Box{X1: 20, Y1: 5, X2: 220, Y2: 105}
	record := ImageRecord{Width: 400, DensityX: 100, ManualWidthCM: 7.3, WidthCM: 6.2, ExplicitWidthCM: 5.1}

	if got := ChooseWidthCM(record, 8.44, box); got != 8.4 {
		t.Fatalf("requested width=%v want=8.4", got)
	}
	if got := ChooseWidthCM(record, 0, box); got != 7.3 {
		t.Fatalf("manual width=%v want=7.3", got)
	}
	record.ManualWidthCM = 0
	if got := ChooseWidthCM(record, 0, box); got != 6.2 {
		t.Fatalf("automatic width=%v want=6.2", got)
	}
	record.WidthCM = 0
	if got := ChooseWidthCM(record, 0, box); got != 5.1 {
		t.Fatalf("explicit width=%v want=5.1", got)
	}
	record.ExplicitWidthCM = 0
	if got := ChooseWidthCM(record, 0, box); got != 5.1 {
		t.Fatalf("natural cropped width=%v want=5.1", got)
	}
}

func TestLayoutStoreDeleteRestoresMissingEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manual.tex")
	store, err := NewLayoutStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("img/2024/paper/q1.png", 6.4); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("img/2024/paper/q1.png"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get("img/2024/paper/q1.png"); ok {
		t.Fatal("deleted entry still present")
	}
}

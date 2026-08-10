package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/cropcore"
)

func TestImageStoreCropAndUndoRestoreExactBytesAndLayout(t *testing.T) {
	root := t.TempDir()
	relativePath := "img/2024/paper/q1.png"
	absolutePath := filepath.Join(root, filepath.FromSlash(relativePath))
	writeCatalogTestPNG(t, absolutePath, 8, 6)
	originalHash, err := fileSHA256(absolutePath)
	if err != nil {
		t.Fatal(err)
	}
	layouts, err := NewLayoutStore(filepath.Join(root, "tools", "crop", "manual_image_layout.tex"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewImageStore(root, filepath.Join(root, "tmp", "manual_crop", "history"), layouts)
	if err != nil {
		t.Fatal(err)
	}
	record := ImageRecord{ID: stableImageID(relativePath), Path: relativePath, Format: "png", Width: 8, Height: 6, DensityX: 72, Hash: originalHash}

	cropped, err := store.Crop(context.Background(), record, CropCommand{
		Box:      cropcore.Box{X1: 2, Y1: 1, X2: 7, Y2: 5},
		BaseHash: originalHash,
		WidthCM:  6.4,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cropped.Record.Width != 5 || cropped.Record.Height != 4 {
		t.Fatalf("cropped size=%dx%d want=5x4", cropped.Record.Width, cropped.Record.Height)
	}
	if cropped.Record.Hash == originalHash || !cropped.Record.Manual || cropped.HistoryCount != 1 {
		t.Fatalf("cropped result=%+v", cropped)
	}
	if width, ok := layouts.Get(relativePath); !ok || width != 6.4 {
		t.Fatalf("manual layout width=%v ok=%v", width, ok)
	}

	restored, err := store.Undo(context.Background(), cropped.Record, cropped.Record.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Record.Hash != originalHash || restored.Record.Width != 8 || restored.Record.Height != 6 {
		t.Fatalf("restored record=%+v", restored.Record)
	}
	if _, ok := layouts.Get(relativePath); ok {
		t.Fatal("undo did not restore missing prior layout")
	}
	if restored.HistoryCount != 0 {
		t.Fatalf("history count=%d want=0", restored.HistoryCount)
	}
}

func TestImageStoreRollsBackImageWhenLayoutWriteFails(t *testing.T) {
	root := t.TempDir()
	relativePath := "img/2024/paper/q1.png"
	absolutePath := filepath.Join(root, filepath.FromSlash(relativePath))
	writeCatalogTestPNG(t, absolutePath, 8, 6)
	originalHash, err := fileSHA256(absolutePath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewImageStore(root, filepath.Join(root, "tmp", "history"), failingLayoutStore{})
	if err != nil {
		t.Fatal(err)
	}
	record := ImageRecord{ID: stableImageID(relativePath), Path: relativePath, Format: "png", Width: 8, Height: 6, DensityX: 72, Hash: originalHash}
	_, err = store.Crop(context.Background(), record, CropCommand{
		Box:      cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5},
		BaseHash: originalHash,
	})
	if err == nil {
		t.Fatal("crop succeeded despite layout failure")
	}
	afterHash, hashErr := fileSHA256(absolutePath)
	if hashErr != nil {
		t.Fatal(hashErr)
	}
	if afterHash != originalHash {
		t.Fatalf("image not rolled back: got=%s want=%s", afterHash, originalHash)
	}
}

func TestImageStoreRejectsStaleInvalidAndFullImageRequests(t *testing.T) {
	root := t.TempDir()
	relativePath := "img/2024/paper/q1.png"
	absolutePath := filepath.Join(root, filepath.FromSlash(relativePath))
	writeCatalogTestPNG(t, absolutePath, 8, 6)
	hash, err := fileSHA256(absolutePath)
	if err != nil {
		t.Fatal(err)
	}
	layouts, err := NewLayoutStore(filepath.Join(root, "manual.tex"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewImageStore(root, filepath.Join(root, "history"), layouts)
	if err != nil {
		t.Fatal(err)
	}
	record := ImageRecord{ID: stableImageID(relativePath), Path: relativePath, Format: "png", Width: 8, Height: 6, Hash: hash}

	_, err = store.Crop(context.Background(), record, CropCommand{Box: cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5}, BaseHash: "stale"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale error=%v want ErrConflict", err)
	}
	_, err = store.Crop(context.Background(), record, CropCommand{Box: cropcore.Box{X1: -1, Y1: 1, X2: 7, Y2: 5}, BaseHash: hash})
	if !errors.Is(err, ErrInvalidBox) {
		t.Fatalf("invalid box error=%v want ErrInvalidBox", err)
	}
	_, err = store.Crop(context.Background(), record, CropCommand{Box: cropcore.Box{X1: 0, Y1: 0, X2: 8, Y2: 6}, BaseHash: hash})
	if !errors.Is(err, ErrNoChange) {
		t.Fatalf("full box error=%v want ErrNoChange", err)
	}
}

type failingLayoutStore struct{}

func (failingLayoutStore) Get(string) (float64, bool) { return 0, false }
func (failingLayoutStore) Set(string, float64) error  { return errors.New("injected layout failure") }
func (failingLayoutStore) Delete(string) error        { return nil }

func TestImageStoreRejectsPathOutsideImageRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	writeCatalogTestPNG(t, outside, 8, 6)
	layouts, err := NewLayoutStore(filepath.Join(root, "manual.tex"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewImageStore(root, filepath.Join(root, "history"), layouts)
	if err != nil {
		t.Fatal(err)
	}
	record := ImageRecord{ID: "bad", Path: "../outside.png", Width: 8, Height: 6, Hash: "bad"}
	_, err = store.Crop(context.Background(), record, CropCommand{Box: cropcore.Box{X1: 1, Y1: 1, X2: 7, Y2: 5}, BaseHash: "bad"})
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("outside path error=%v want ErrUnsafePath", err)
	}
}

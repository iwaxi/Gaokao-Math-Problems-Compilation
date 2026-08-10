package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCropBoxAndPadClipsToImageBounds(t *testing.T) {
	box, err := parseCropBox("10,20,60,80")
	if err != nil {
		t.Fatalf("parseCropBox failed: %v", err)
	}
	got, err := paddedCropRect(box, 8, image.Rect(0, 0, 64, 70))
	if err != nil {
		t.Fatalf("paddedCropRect failed: %v", err)
	}
	want := image.Rect(2, 12, 64, 70)
	if got != want {
		t.Fatalf("rect = %v, want %v", got, want)
	}
}

func TestCropImageUsesOriginalCoordinatesAndPadding(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			src.Set(x, y, color.RGBA{R: uint8(x * 20), G: uint8(y * 30), B: 7, A: 255})
		}
	}

	got, err := cropImage(src, cropBox{X1: 2, Y1: 1, X2: 5, Y2: 4}, 1)
	if err != nil {
		t.Fatalf("cropImage failed: %v", err)
	}
	if got.Bounds() != image.Rect(0, 0, 5, 5) {
		t.Fatalf("bounds = %v, want 5x5 image", got.Bounds())
	}
	if c := color.RGBAModel.Convert(got.At(0, 0)).(color.RGBA); c.R != 20 || c.G != 0 {
		t.Fatalf("top-left pixel = %#v, want original (1,0)", c)
	}
	if c := color.RGBAModel.Convert(got.At(4, 4)).(color.RGBA); c.R != 100 || c.G != 120 {
		t.Fatalf("bottom-right pixel = %#v, want original (5,4)", c)
	}
}

func TestGridImageMarksStepLinesWithoutResizing(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 120; x++ {
			src.Set(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}

	got := gridImage(src, gridOptions{Step: 50, FineStep: 0, Line: color.RGBA{255, 0, 0, 255}, FineLine: color.RGBA{255, 180, 180, 255}, Label: color.RGBA{0, 0, 255, 255}})
	if got.Bounds() != src.Bounds() {
		t.Fatalf("bounds = %v, want %v", got.Bounds(), src.Bounds())
	}
	if c := color.RGBAModel.Convert(got.At(50, 40)).(color.RGBA); c.R < 250 || c.G > 20 || c.B > 20 {
		t.Fatalf("vertical grid pixel = %#v, want red", c)
	}
	if c := color.RGBAModel.Convert(got.At(40, 50)).(color.RGBA); c.R < 250 || c.G > 20 || c.B > 20 {
		t.Fatalf("horizontal grid pixel = %#v, want red", c)
	}
	if c := color.RGBAModel.Convert(got.At(5, 5)).(color.RGBA); c.B < 200 {
		t.Fatalf("label pixel = %#v, want blue digit label near origin", c)
	}
}

func TestReadWritePNGSmoke(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.png")
	outPath := filepath.Join(dir, "out.png")

	src := image.NewRGBA(image.Rect(0, 0, 12, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 12; x++ {
			src.Set(x, y, color.RGBA{R: 1, G: uint8(x), B: uint8(y), A: 255})
		}
	}
	f, err := os.Create(inPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	img, err := readImage(inPath)
	if err != nil {
		t.Fatalf("readImage failed: %v", err)
	}
	cropped, err := cropImage(img, cropBox{X1: 3, Y1: 2, X2: 8, Y2: 7}, 0)
	if err != nil {
		t.Fatalf("cropImage failed: %v", err)
	}
	if err := writeImage(outPath, cropped, 90); err != nil {
		t.Fatalf("writeImage failed: %v", err)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("output missing: %v", err)
	}
}

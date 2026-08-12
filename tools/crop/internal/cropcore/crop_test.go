package cropcore

import (
	"image"
	"image/color"
	"testing"
)

func TestCropUsesHalfOpenCoordinates(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), A: 255})
		}
	}

	got, err := Crop(src, Box{X1: 2, Y1: 1, X2: 7, Y2: 5})
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != image.Rect(0, 0, 5, 4) {
		t.Fatalf("bounds=%v want=(0,0)-(5,4)", got.Bounds())
	}
	if pixel := got.RGBAAt(0, 0); pixel.R != 2 || pixel.G != 1 {
		t.Fatalf("top-left=%v want source pixel (2,1)", pixel)
	}
	if pixel := got.RGBAAt(4, 3); pixel.R != 6 || pixel.G != 4 {
		t.Fatalf("bottom-right=%v want source pixel (6,4)", pixel)
	}
}

func TestValidateRejectsInvalidBoxes(t *testing.T) {
	bounds := image.Rect(0, 0, 20, 10)
	tests := []struct {
		name string
		box  Box
	}{
		{name: "empty width", box: Box{X1: 4, Y1: 2, X2: 4, Y2: 8}},
		{name: "reversed height", box: Box{X1: 4, Y1: 8, X2: 10, Y2: 2}},
		{name: "negative origin", box: Box{X1: -1, Y1: 2, X2: 10, Y2: 8}},
		{name: "right overflow", box: Box{X1: 4, Y1: 2, X2: 21, Y2: 8}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := Validate(test.box, bounds); err == nil {
				t.Fatalf("Validate(%+v) succeeded", test.box)
			}
		})
	}
}

func TestValidateAcceptsFullImageBox(t *testing.T) {
	if err := Validate(Box{X1: 0, Y1: 0, X2: 20, Y2: 10}, image.Rect(0, 0, 20, 10)); err != nil {
		t.Fatalf("full image box rejected: %v", err)
	}
}

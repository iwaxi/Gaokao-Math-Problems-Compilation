// Package cropcore implements the repository's half-open raster crop rules.
package cropcore

import (
	"fmt"
	"image"
	"image/draw"
)

// Box uses original-image pixel coordinates in the half-open interval
// [X1,X2) × [Y1,Y2).
type Box struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

func (box Box) Width() int  { return box.X2 - box.X1 }
func (box Box) Height() int { return box.Y2 - box.Y1 }

// Validate checks a half-open crop box against zero-origin image bounds.
func Validate(box Box, bounds image.Rectangle) error {
	zeroBounds := image.Rect(0, 0, bounds.Dx(), bounds.Dy())
	if box.X2 <= box.X1 || box.Y2 <= box.Y1 {
		return fmt.Errorf("invalid crop box: x2,y2 must be greater than x1,y1")
	}
	rect := image.Rect(box.X1, box.Y1, box.X2, box.Y2)
	if !rect.In(zeroBounds) {
		return fmt.Errorf("crop box %v is outside image bounds %v", box, zeroBounds)
	}
	return nil
}

// Crop returns a zero-origin copy of the selected pixels.
func Crop(src image.Image, box Box) (*image.RGBA, error) {
	if err := Validate(box, src.Bounds()); err != nil {
		return nil, err
	}
	rect := image.Rect(box.X1, box.Y1, box.X2, box.Y2)
	out := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min.Add(rect.Min), draw.Src)
	return out, nil
}

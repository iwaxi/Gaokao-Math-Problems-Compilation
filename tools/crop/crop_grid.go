package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/cropcore"
)

type cropBox = cropcore.Box

type gridOptions struct {
	Step     int
	FineStep int
	Line     color.RGBA
	FineLine color.RGBA
	Label    color.RGBA
}

func main() {
	if err := runCropGrid(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCropGrid(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: go run tools/crop/crop_grid.go <grid|crop> [flags]")
	}
	switch args[0] {
	case "grid":
		return runGrid(args[1:])
	case "crop":
		return runCrop(args[1:])
	default:
		return fmt.Errorf("unknown command %q; want grid or crop", args[0])
	}
}

func runGrid(args []string) error {
	fs := flag.NewFlagSet("grid", flag.ContinueOnError)
	inPath := fs.String("in", "", "input PNG/JPEG image")
	outPath := fs.String("out", "", "output PNG/JPEG preview")
	step := fs.Int("step", 100, "major grid step in original pixels")
	fineStep := fs.Int("fine-step", 0, "optional light grid step in original pixels")
	quality := fs.Int("quality", 90, "JPEG quality")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" || *outPath == "" {
		return errors.New("grid requires -in and -out")
	}
	img, err := readImage(*inPath)
	if err != nil {
		return err
	}
	out := gridImage(img, gridOptions{
		Step:     *step,
		FineStep: *fineStep,
		Line:     color.RGBA{R: 255, A: 255},
		FineLine: color.RGBA{R: 255, G: 190, B: 190, A: 255},
		Label:    color.RGBA{B: 255, A: 255},
	})
	if err := writeImage(*outPath, out, *quality); err != nil {
		return err
	}
	b := out.Bounds()
	fmt.Printf("wrote=%s width=%d height=%d step=%d fine_step=%d\n", *outPath, b.Dx(), b.Dy(), *step, *fineStep)
	return nil
}

func runCrop(args []string) error {
	fs := flag.NewFlagSet("crop", flag.ContinueOnError)
	inPath := fs.String("in", "", "input PNG/JPEG image")
	outPath := fs.String("out", "", "output PNG/JPEG image")
	boxText := fs.String("box", "", "crop box x1,y1,x2,y2 in original pixels")
	pad := fs.Int("pad", 12, "padding added around crop box")
	quality := fs.Int("quality", 95, "JPEG quality")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" || *outPath == "" || *boxText == "" {
		return errors.New("crop requires -in, -out, and -box x1,y1,x2,y2")
	}
	box, err := parseCropBox(*boxText)
	if err != nil {
		return err
	}
	img, err := readImage(*inPath)
	if err != nil {
		return err
	}
	out, err := cropImage(img, box, *pad)
	if err != nil {
		return err
	}
	if err := writeImage(*outPath, out, *quality); err != nil {
		return err
	}
	b := out.Bounds()
	fmt.Printf("wrote=%s width=%d height=%d box=%s pad=%d\n", *outPath, b.Dx(), b.Dy(), *boxText, *pad)
	return nil
}

func parseCropBox(s string) (cropBox, error) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return cropBox{}, fmt.Errorf("invalid box %q; want x1,y1,x2,y2", s)
	}
	vals := make([]int, 4)
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return cropBox{}, fmt.Errorf("invalid box %q: %w", s, err)
		}
		vals[i] = n
	}
	return cropBox{X1: vals[0], Y1: vals[1], X2: vals[2], Y2: vals[3]}, nil
}

func paddedCropRect(box cropBox, pad int, bounds image.Rectangle) (image.Rectangle, error) {
	if pad < 0 {
		return image.Rectangle{}, fmt.Errorf("pad must be >= 0, got %d", pad)
	}
	if box.X2 <= box.X1 || box.Y2 <= box.Y1 {
		return image.Rectangle{}, fmt.Errorf("invalid box: x2,y2 must be greater than x1,y1")
	}
	rect := image.Rect(box.X1-pad, box.Y1-pad, box.X2+pad, box.Y2+pad)
	rect = rect.Intersect(bounds)
	if rect.Empty() {
		return image.Rectangle{}, fmt.Errorf("crop box %v is outside image bounds %v", box, bounds)
	}
	return rect, nil
}

func cropImage(src image.Image, box cropBox, pad int) (*image.RGBA, error) {
	srcBounds := src.Bounds()
	zeroBounds := image.Rect(0, 0, srcBounds.Dx(), srcBounds.Dy())
	rect, err := paddedCropRect(box, pad, zeroBounds)
	if err != nil {
		return nil, err
	}
	return cropcore.Crop(src, cropcore.Box{X1: rect.Min.X, Y1: rect.Min.Y, X2: rect.Max.X, Y2: rect.Max.Y})
}

func gridImage(src image.Image, opts gridOptions) *image.RGBA {
	if opts.Step <= 0 {
		opts.Step = 100
	}
	out := cloneToRGBA(src)
	b := out.Bounds()

	if opts.FineStep > 0 {
		for x := 0; x < b.Dx(); x += opts.FineStep {
			if x%opts.Step != 0 {
				drawVertical(out, x, opts.FineLine)
			}
		}
		for y := 0; y < b.Dy(); y += opts.FineStep {
			if y%opts.Step != 0 {
				drawHorizontal(out, y, opts.FineLine)
			}
		}
	}

	for x := 0; x < b.Dx(); x += opts.Step {
		drawVertical(out, x, opts.Line)
		drawText(out, x+5, 5, strconv.Itoa(x), opts.Label, 2)
	}
	for y := 0; y < b.Dy(); y += opts.Step {
		drawHorizontal(out, y, opts.Line)
		drawText(out, 5, y+5, strconv.Itoa(y), opts.Label, 2)
	}
	return out
}

func cloneToRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
	return out
}

func drawVertical(img *image.RGBA, x int, c color.RGBA) {
	b := img.Bounds()
	if x < 0 || x >= b.Dx() {
		return
	}
	for y := 0; y < b.Dy(); y++ {
		img.SetRGBA(x, y, c)
	}
}

func drawHorizontal(img *image.RGBA, y int, c color.RGBA) {
	b := img.Bounds()
	if y < 0 || y >= b.Dy() {
		return
	}
	for x := 0; x < b.Dx(); x++ {
		img.SetRGBA(x, y, c)
	}
}

func drawText(img *image.RGBA, x int, y int, text string, c color.RGBA, scale int) {
	if scale <= 0 {
		scale = 1
	}
	cursor := x
	for _, r := range text {
		pattern, ok := tinyFont[r]
		if !ok {
			cursor += 4 * scale
			continue
		}
		for row, bits := range pattern {
			for col, bit := range bits {
				if bit != '1' {
					continue
				}
				fillRect(img, image.Rect(cursor+col*scale, y+row*scale, cursor+(col+1)*scale, y+(row+1)*scale), c)
			}
		}
		cursor += 4 * scale
	}
}

func fillRect(img *image.RGBA, rect image.Rectangle, c color.RGBA) {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() {
		return
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

var tinyFont = map[rune][]string{
	'0': {"111", "101", "101", "101", "111"},
	'1': {"010", "110", "010", "010", "111"},
	'2': {"111", "001", "111", "100", "111"},
	'3': {"111", "001", "111", "001", "111"},
	'4': {"101", "101", "111", "001", "001"},
	'5': {"111", "100", "111", "001", "111"},
	'6': {"111", "100", "111", "101", "111"},
	'7': {"111", "001", "010", "010", "010"},
	'8': {"111", "101", "111", "101", "111"},
	'9': {"111", "101", "111", "001", "111"},
	'-': {"000", "000", "111", "000", "000"},
}

func readImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	return img, nil
}

func writeImage(path string, img image.Image, jpegQuality int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png":
		return png.Encode(f, img)
	case ".jpg", ".jpeg":
		if jpegQuality < 1 {
			jpegQuality = 1
		}
		if jpegQuality > 100 {
			jpegQuality = 100
		}
		return jpeg.Encode(f, img, &jpeg.Options{Quality: jpegQuality})
	default:
		return fmt.Errorf("unsupported output extension %q; use .png, .jpg, or .jpeg", ext)
	}
}

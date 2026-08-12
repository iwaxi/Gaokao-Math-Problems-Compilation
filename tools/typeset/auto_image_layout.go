package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	defaultInkThreshold = 245
)

var bitmapMacroRe = regexp.MustCompile(`(?s)\\(?:bitmapinclude|bitmapfigure)\s*(?:\[([^\]]*)\])?\s*\{([^{}]+)\}`)

type pixelComponent struct {
	Rect image.Rectangle
	Area int
}

type rasterAnalysis struct {
	ContentBounds       image.Rectangle
	Electronic          bool
	SkipReason          string
	LabelHeightPx       int
	LabelCandidateCount int
	LabelClusterCount   int
}

type rasterReference struct {
	Path       string
	ManualCrop bool
}

type layoutReportRow struct {
	Path       string
	Status     string
	Reason     string
	WidthPx    int
	HeightPx   int
	Content    image.Rectangle
	LabelPx    int
	Candidates int
	Cluster    int
	WidthCM    float64
	DensityX   float64
	DensityY   float64
}

func main() {
	if os.Getenv("AUTO_IMAGE_LAYOUT_LEGACY") != "1" {
		if err := runPythonDetector(os.Args[1:]); err != nil {
			exitAutoLayout(err)
		}
		return
	}
	legacyMain()
}

func pythonDetectorArgs(root string, args []string) []string {
	result := []string{filepath.Join(root, "tools/typeset/image_label_detector.py")}
	return append(result, args...)
}

func detectorRoot(args []string) string {
	for index := 0; index+1 < len(args); index++ {
		if args[index] == "-root" {
			return args[index+1]
		}
	}
	return "."
}

func detectorPython() string {
	if explicit := os.Getenv("AUTO_IMAGE_LAYOUT_PYTHON"); explicit != "" {
		return explicit
	}
	if home, err := os.UserHomeDir(); err == nil {
		local := filepath.Join(home, ".local/share/gaokao-image-label-venv/bin/python")
		if info, statErr := os.Stat(local); statErr == nil && !info.IsDir() {
			return local
		}
	}
	return "python3"
}

func runPythonDetector(args []string) error {
	command := exec.Command(detectorPython(), pythonDetectorArgs(detectorRoot(args), args)...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

func legacyMain() {
	root := flag.String("root", ".", "repository root")
	contentDir := flag.String("content-dir", "content", "TeX content directory relative to root")
	output := flag.String("output", "tools/typeset/generated_image_layout.tex", "generated TeX layout map relative to root")
	report := flag.String("report", "tmp/auto_image_layout.tsv", "audit report relative to root")
	padding := flag.Int("padding", 10, "white-space padding retained around detected content, in pixels")
	targetInkPt := flag.Float64("target-ink-pt", 10.5, "target figure-label ink height in TeX points")
	flag.Parse()

	references, err := collectRasterReferences(filepath.Join(*root, *contentDir))
	if err != nil {
		exitAutoLayout(err)
	}
	declarations := make([]string, 0, len(references))
	rows := make([]layoutReportRow, 0, len(references))
	for _, reference := range references {
		row := layoutReportRow{Path: reference.Path}
		if reference.ManualCrop {
			row.Status, row.Reason = "skipped", "manual_crop_options"
			rows = append(rows, row)
			continue
		}
		if isChoiceLikePath(reference.Path) {
			row.Status, row.Reason = "skipped", "choice_size_rule"
			rows = append(rows, row)
			continue
		}
		absolutePath := filepath.Join(*root, filepath.FromSlash(reference.Path))
		img, format, err := decodeRaster(absolutePath)
		if err != nil {
			row.Status, row.Reason = "skipped", "decode_error:"+sanitizeTSV(err.Error())
			rows = append(rows, row)
			continue
		}
		if format != "png" && format != "jpeg" {
			row.Status, row.Reason = "skipped", "unsupported_raster_format:"+format
			rows = append(rows, row)
			continue
		}
		row.WidthPx, row.HeightPx = img.Bounds().Dx(), img.Bounds().Dy()
		row.DensityX, row.DensityY = pixelDensity(absolutePath, format)
		analysis := analyzeRaster(img, *padding)
		row.Content = analysis.ContentBounds
		row.LabelPx = analysis.LabelHeightPx
		row.Candidates = analysis.LabelCandidateCount
		row.Cluster = analysis.LabelClusterCount
		if !analysis.Electronic {
			row.Status, row.Reason = "skipped", analysis.SkipReason
			rows = append(rows, row)
			continue
		}
		row.WidthCM = recommendedWidthCM(analysis.ContentBounds.Dx(), analysis.LabelHeightPx, *targetInkPt)
		if row.WidthCM <= 0 {
			row.Status, row.Reason = "skipped", "invalid_recommended_width"
			rows = append(rows, row)
			continue
		}
		if !automaticWidthFits(row.WidthCM) {
			row.Status, row.Reason = "skipped", "label_scale_exceeds_text_block"
			rows = append(rows, row)
			continue
		}
		row.Status = "mapped"
		declarations = append(declarations, formatLayoutDeclaration(
			reference.Path,
			row.WidthPx,
			row.HeightPx,
			row.DensityX,
			row.DensityY,
			analysis,
			*targetInkPt,
		))
		rows = append(rows, row)
	}

	if err := writeLayoutMap(filepath.Join(*root, *output), declarations, *padding, *targetInkPt); err != nil {
		exitAutoLayout(err)
	}
	if err := writeLayoutReport(filepath.Join(*root, *report), rows); err != nil {
		exitAutoLayout(err)
	}
	mapped := 0
	for _, row := range rows {
		if row.Status == "mapped" {
			mapped++
		}
	}
	fmt.Printf("references=%d mapped=%d skipped=%d output=%s report=%s\n", len(rows), mapped, len(rows)-mapped, *output, *report)
}

func detectContentBounds(img image.Image, padding int) (image.Rectangle, bool) {
	mask, _, _, _ := rasterMaskStats(img)
	components := connectedInkComponents(mask, img.Bounds().Dx(), img.Bounds().Dy())
	var content image.Rectangle
	found := false
	for _, component := range components {
		if component.Area < 4 && component.Rect.Dx() < 3 && component.Rect.Dy() < 3 {
			continue
		}
		if !found {
			content = component.Rect
			found = true
		} else {
			content = content.Union(component.Rect)
		}
	}
	if !found {
		return image.Rectangle{}, false
	}
	content = image.Rect(
		maxInt(img.Bounds().Min.X, content.Min.X-padding),
		maxInt(img.Bounds().Min.Y, content.Min.Y-padding),
		minInt(img.Bounds().Max.X, content.Max.X+padding),
		minInt(img.Bounds().Max.Y, content.Max.Y+padding),
	)
	return content, true
}

func analyzeRaster(img image.Image, padding int) rasterAnalysis {
	mask, whiteFraction, colorFraction, inkCount := rasterMaskStats(img)
	if inkCount == 0 {
		return rasterAnalysis{SkipReason: "blank_image"}
	}
	if whiteFraction < 0.60 {
		return rasterAnalysis{SkipReason: "nonuniform_or_photographic_background"}
	}
	if colorFraction > 0.08 {
		return rasterAnalysis{SkipReason: "photographic_color_variation"}
	}

	components := connectedInkComponents(mask, img.Bounds().Dx(), img.Bounds().Dy())
	smallCount := 0
	for _, component := range components {
		if component.Area <= 3 {
			smallCount++
		}
	}
	if smallCount > 30 && float64(smallCount)/float64(maxInt(1, len(components))) > 0.45 {
		return rasterAnalysis{SkipReason: "scan_noise"}
	}

	content, ok := contentBoundsFromComponents(components, img.Bounds(), padding)
	if !ok {
		return rasterAnalysis{SkipReason: "no_stable_content"}
	}
	labelHeight, candidateCount, clusterCount, ok := estimateLabelHeight(components, content)
	if !ok {
		return rasterAnalysis{
			ContentBounds:       content,
			SkipReason:          "label_height_low_confidence",
			LabelCandidateCount: candidateCount,
			LabelClusterCount:   clusterCount,
		}
	}
	return rasterAnalysis{
		ContentBounds:       content,
		Electronic:          true,
		LabelHeightPx:       labelHeight,
		LabelCandidateCount: candidateCount,
		LabelClusterCount:   clusterCount,
	}
}

func contentBoundsFromComponents(components []pixelComponent, bounds image.Rectangle, padding int) (image.Rectangle, bool) {
	var content image.Rectangle
	found := false
	for _, component := range components {
		if component.Area < 4 && component.Rect.Dx() < 3 && component.Rect.Dy() < 3 {
			continue
		}
		if !found {
			content = component.Rect
			found = true
		} else {
			content = content.Union(component.Rect)
		}
	}
	if !found {
		return image.Rectangle{}, false
	}
	return image.Rect(
		maxInt(bounds.Min.X, content.Min.X-padding),
		maxInt(bounds.Min.Y, content.Min.Y-padding),
		minInt(bounds.Max.X, content.Max.X+padding),
		minInt(bounds.Max.Y, content.Max.Y+padding),
	), true
}

func rasterMaskStats(img image.Image) ([]bool, float64, float64, int) {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	mask := make([]bool, width*height)
	whiteCount, colorCount, inkCount := 0, 0, 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b := rgbOnWhite(img.At(bounds.Min.X+x, bounds.Min.Y+y))
			maxChannel := maxInt(int(r), maxInt(int(g), int(b)))
			minChannel := minInt(int(r), minInt(int(g), int(b)))
			if r >= defaultInkThreshold && g >= defaultInkThreshold && b >= defaultInkThreshold {
				whiteCount++
			}
			if maxChannel-minChannel > 14 {
				colorCount++
			}
			luma := (299*int(r) + 587*int(g) + 114*int(b)) / 1000
			if luma < defaultInkThreshold || maxChannel-minChannel > 14 {
				mask[y*width+x] = true
				inkCount++
			}
		}
	}
	total := maxInt(1, width*height)
	return mask, float64(whiteCount) / float64(total), float64(colorCount) / float64(total), inkCount
}

func rgbOnWhite(c color.Color) (uint8, uint8, uint8) {
	r16, g16, b16, a16 := c.RGBA()
	r, g, b, a := int(r16>>8), int(g16>>8), int(b16>>8), int(a16>>8)
	composite := func(channel int) uint8 {
		return uint8((channel*a + 255*(255-a) + 127) / 255)
	}
	return composite(r), composite(g), composite(b)
}

func connectedInkComponents(mask []bool, width, height int) []pixelComponent {
	visited := make([]bool, len(mask))
	queue := make([]int, 0, 256)
	components := make([]pixelComponent, 0, 64)
	for start := range mask {
		if !mask[start] || visited[start] {
			continue
		}
		visited[start] = true
		queue = queue[:0]
		queue = append(queue, start)
		minX, maxX := start%width, start%width
		minY, maxY := start/width, start/width
		area := 0
		for len(queue) > 0 {
			index := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			x, y := index%width, index/width
			area++
			minX, maxX = minInt(minX, x), maxInt(maxX, x)
			minY, maxY = minInt(minY, y), maxInt(maxY, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx, ny := x+dx, y+dy
					if nx < 0 || nx >= width || ny < 0 || ny >= height {
						continue
					}
					next := ny*width + nx
					if mask[next] && !visited[next] {
						visited[next] = true
						queue = append(queue, next)
					}
				}
			}
		}
		components = append(components, pixelComponent{
			Rect: image.Rect(minX, minY, maxX+1, maxY+1),
			Area: area,
		})
	}
	return components
}

func estimateLabelHeight(components []pixelComponent, content image.Rectangle) (height, candidateCount, clusterCount int, ok bool) {
	heights := make([]int, 0, len(components))
	maxHeight := maxInt(12, content.Dy()/4)
	for _, component := range components {
		width, componentHeight := component.Rect.Dx(), component.Rect.Dy()
		if component.Area < 10 || componentHeight < 8 || componentHeight > maxHeight || width < 2 {
			continue
		}
		if width > 5*componentHeight || componentHeight > 8*width {
			continue
		}
		fill := float64(component.Area) / float64(width*componentHeight)
		if fill < 0.04 || fill > 0.85 {
			continue
		}
		if width > content.Dx()/3 && componentHeight > content.Dy()/3 {
			continue
		}
		heights = append(heights, componentHeight)
	}
	if len(heights) < 3 {
		return 0, len(heights), 0, false
	}
	sort.Ints(heights)
	type heightCluster struct {
		values []int
	}
	clusters := make([]heightCluster, 0, len(heights))
	for _, value := range heights {
		if len(clusters) == 0 {
			clusters = append(clusters, heightCluster{values: []int{value}})
			continue
		}
		last := &clusters[len(clusters)-1]
		center := last.values[len(last.values)/2]
		tolerance := maxInt(2, int(math.Round(float64(center)*0.12)))
		if value-center <= tolerance {
			last.values = append(last.values, value)
		} else {
			clusters = append(clusters, heightCluster{values: []int{value}})
		}
	}
	var best heightCluster
	for _, cluster := range clusters {
		share := float64(len(cluster.values)) / float64(len(heights))
		if len(cluster.values) < 3 || share < 0.10 {
			continue
		}
		if len(best.values) == 0 ||
			cluster.values[len(cluster.values)/2] > best.values[len(best.values)/2] {
			best = cluster
		}
	}
	if len(best.values) == 0 {
		return 0, len(heights), 0, false
	}
	median := best.values[len(best.values)/2]
	return median, len(heights), len(best.values), true
}

func recommendedWidthCM(contentWidthPx, labelHeightPx int, targetInkPt float64) float64 {
	if contentWidthPx <= 0 || labelHeightPx <= 0 || targetInkPt <= 0 {
		return 0
	}
	const ptPerCM = 72.27 / 2.54
	widthCM := float64(contentWidthPx) * targetInkPt / float64(labelHeightPx) / ptPerCM
	return math.Round(widthCM*10) / 10
}

func automaticWidthFits(widthCM float64) bool {
	return widthCM > 0 && widthCM <= 16.0
}

func extractRasterReferences(source string) []rasterReference {
	matches := bitmapMacroRe.FindAllStringSubmatch(source, -1)
	references := make([]rasterReference, 0, len(matches))
	for _, match := range matches {
		options := strings.ToLower(strings.TrimSpace(match[1]))
		path := filepath.ToSlash(strings.TrimSpace(match[2]))
		ext := strings.ToLower(filepath.Ext(path))
		if !strings.HasPrefix(path, "img/") || (ext != ".png" && ext != ".jpg" && ext != ".jpeg") {
			continue
		}
		references = append(references, rasterReference{
			Path:       path,
			ManualCrop: strings.Contains(options, "trim=") || strings.Contains(options, "viewport="),
		})
	}
	return references
}

func collectRasterReferences(contentDir string) ([]rasterReference, error) {
	byPath := make(map[string]rasterReference)
	err := filepath.WalkDir(contentDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(path)) != ".tex" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, reference := range extractRasterReferences(string(data)) {
			existing := byPath[reference.Path]
			existing.Path = reference.Path
			existing.ManualCrop = existing.ManualCrop || reference.ManualCrop
			byPath[reference.Path] = existing
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	references := make([]rasterReference, 0, len(paths))
	for _, path := range paths {
		references = append(references, byPath[path])
	}
	return references, nil
}

func trimSpec(content image.Rectangle, width, height int, densityX, densityY float64) string {
	if densityX <= 0 {
		densityX = 72
	}
	if densityY <= 0 {
		densityY = 72
	}
	left := float64(content.Min.X) * 72 / densityX
	bottom := float64(height-content.Max.Y) * 72 / densityY
	right := float64(width-content.Max.X) * 72 / densityX
	top := float64(content.Min.Y) * 72 / densityY
	return strings.Join([]string{
		formatBP(left),
		formatBP(bottom),
		formatBP(right),
		formatBP(top),
	}, " ")
}

func formatLayoutDeclaration(path string, width, height int, densityX, densityY float64, analysis rasterAnalysis, targetInkPt float64) string {
	widthCM := recommendedWidthCM(analysis.ContentBounds.Dx(), analysis.LabelHeightPx, targetInkPt)
	return fmt.Sprintf(
		`\FigureLayoutDeclare{%s}{%.1fcm}{%s}`,
		path,
		widthCM,
		trimSpec(analysis.ContentBounds, width, height, densityX, densityY),
	)
}

func formatBP(value float64) string {
	if math.Abs(value) < 0.0005 {
		return "0bp"
	}
	text := strconv.FormatFloat(value, 'f', 3, 64)
	text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	return text + "bp"
}

func decodeRaster(path string) (image.Image, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	img, format, err := image.Decode(file)
	return img, format, err
}

func pixelDensity(path, format string) (float64, float64) {
	file, err := os.Open(path)
	if err != nil {
		return 72, 72
	}
	defer file.Close()
	switch format {
	case "png":
		if x, y, ok := parsePNGDensity(file); ok {
			return x, y
		}
	case "jpeg":
		if x, y, ok := parseJPEGDensity(file); ok {
			return x, y
		}
	}
	return 72, 72
}

func parsePNGDensity(reader io.Reader) (float64, float64, bool) {
	signature := make([]byte, 8)
	if _, err := io.ReadFull(reader, signature); err != nil ||
		string(signature) != string([]byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return 0, 0, false
	}
	for {
		var length uint32
		if err := binary.Read(reader, binary.BigEndian, &length); err != nil {
			return 0, 0, false
		}
		chunkType := make([]byte, 4)
		if _, err := io.ReadFull(reader, chunkType); err != nil {
			return 0, 0, false
		}
		if length > 64<<20 {
			return 0, 0, false
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(reader, data); err != nil {
			return 0, 0, false
		}
		crc := make([]byte, 4)
		if _, err := io.ReadFull(reader, crc); err != nil {
			return 0, 0, false
		}
		if string(chunkType) == "pHYs" && len(data) == 9 && data[8] == 1 {
			xPerMeter := binary.BigEndian.Uint32(data[0:4])
			yPerMeter := binary.BigEndian.Uint32(data[4:8])
			if xPerMeter == 0 || yPerMeter == 0 {
				return 0, 0, false
			}
			return float64(xPerMeter) * 0.0254, float64(yPerMeter) * 0.0254, true
		}
		if string(chunkType) == "IEND" {
			return 0, 0, false
		}
	}
}

func parseJPEGDensity(reader io.Reader) (float64, float64, bool) {
	buffered := bufio.NewReader(reader)
	first, err := buffered.ReadByte()
	if err != nil {
		return 0, 0, false
	}
	second, err := buffered.ReadByte()
	if err != nil || first != 0xff || second != 0xd8 {
		return 0, 0, false
	}
	for {
		prefix, err := buffered.ReadByte()
		if err != nil {
			return 0, 0, false
		}
		if prefix != 0xff {
			continue
		}
		marker, err := buffered.ReadByte()
		if err != nil {
			return 0, 0, false
		}
		for marker == 0xff {
			marker, err = buffered.ReadByte()
			if err != nil {
				return 0, 0, false
			}
		}
		if marker == 0xd9 || marker == 0xda {
			return 0, 0, false
		}
		var segmentLength uint16
		if err := binary.Read(buffered, binary.BigEndian, &segmentLength); err != nil || segmentLength < 2 {
			return 0, 0, false
		}
		data := make([]byte, int(segmentLength)-2)
		if _, err := io.ReadFull(buffered, data); err != nil {
			return 0, 0, false
		}
		if marker == 0xe0 && len(data) >= 12 && string(data[:5]) == "JFIF\x00" {
			units := data[7]
			x := binary.BigEndian.Uint16(data[8:10])
			y := binary.BigEndian.Uint16(data[10:12])
			if x == 0 || y == 0 {
				return 0, 0, false
			}
			switch units {
			case 1:
				return float64(x), float64(y), true
			case 2:
				return float64(x) * 2.54, float64(y) * 2.54, true
			}
		}
	}
}

func writeLayoutMap(path string, declarations []string, padding int, targetInkPt float64) error {
	sort.Strings(declarations)
	var output strings.Builder
	fmt.Fprintln(&output, "% Code generated by tools/typeset/auto_image_layout.go; DO NOT EDIT.")
	fmt.Fprintf(&output, "%% label target: %.1fpt ink height; automatic white-space padding: %dpx.\n", targetInkPt, padding)
	for _, declaration := range declarations {
		fmt.Fprintln(&output, declaration)
	}
	return writeFileAtomic(path, []byte(output.String()))
}

func writeLayoutReport(path string, rows []layoutReportRow) error {
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	var output strings.Builder
	fmt.Fprintln(&output, "path\tstatus\treason\twidth_px\theight_px\tcontent_box\tlabel_px\tcandidates\tcluster\twidth_cm\tdensity_x\tdensity_y")
	for _, row := range rows {
		content := "-"
		if !row.Content.Empty() {
			content = fmt.Sprintf("%d,%d,%d,%d", row.Content.Min.X, row.Content.Min.Y, row.Content.Max.X, row.Content.Max.Y)
		}
		fmt.Fprintf(
			&output,
			"%s\t%s\t%s\t%d\t%d\t%s\t%d\t%d\t%d\t%.1f\t%.3f\t%.3f\n",
			row.Path,
			row.Status,
			row.Reason,
			row.WidthPx,
			row.HeightPx,
			content,
			row.LabelPx,
			row.Candidates,
			row.Cluster,
			row.WidthCM,
			row.DensityX,
			row.DensityY,
		)
	}
	return writeFileAtomic(path, []byte(output.String()))
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".auto-image-layout-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func sanitizeTSV(value string) string {
	value = strings.ReplaceAll(value, "\t", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func exitAutoLayout(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func isChoiceLikePath(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.Contains(name, "choice") ||
		strings.Contains(name, "_opt") ||
		strings.Contains(name, "option")
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

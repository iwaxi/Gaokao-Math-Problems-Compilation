package main

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	initialReferencePattern = regexp.MustCompile(`(?s)\\(?:bitmapinclude|bitmapfigure|choicebitmap)\s*(?:\[([^\]]*)\])?\s*\{([^{}]+\.(?:png|jpe?g))\}`)
	explicitWidthPattern    = regexp.MustCompile(`(?:^|,)\s*width\s*=\s*([0-9]+(?:\.[0-9]+)?)\s*cm(?:,|$)`)
	generatedLayoutPattern  = regexp.MustCompile(`\\FigureLayoutDeclare\{([^{}]+)\}\{([0-9]+(?:\.[0-9]+)?)cm\}\{([^{}]+)\}`)
	generatedTrimPattern    = regexp.MustCompile(`\\FigureTrimDeclare\{([^{}]+)\}\{([^{}]+)\}`)
)

type detectorRunner interface {
	Run(ctx context.Context, root, output, report string) error
}

type detectorRunnerFunc func(ctx context.Context, root, output, report string) error

func (fn detectorRunnerFunc) Run(ctx context.Context, root, output, report string) error {
	return fn(ctx, root, output, report)
}

type commandDetectorRunner struct{}

func (commandDetectorRunner) Run(ctx context.Context, root, output, report string) error {
	command := exec.CommandContext(ctx, "go", "run", "tools/typeset/auto_image_layout.go",
		"-root", root,
		"-output", output,
		"-report", report,
	)
	command.Dir = root
	combined, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("检测器运行失败: %w: %s", err, strings.TrimSpace(string(combined)))
	}
	return nil
}

type Catalog struct {
	mu         sync.RWMutex
	root       string
	imageRoot  string
	runner     detectorRunner
	records    []ImageRecord
	byID       map[string]ImageRecord
	layouts    layoutAccess
	trimPasses *TrimPassStore
	scanning   bool
	scanError  string
}

func NewCatalog(root string, runner detectorRunner) (*Catalog, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	canonicalRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("解析仓库根目录: %w", err)
	}
	imageRoot, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, "img"))
	if err != nil {
		return nil, fmt.Errorf("解析图片目录: %w", err)
	}
	if runner == nil {
		runner = commandDetectorRunner{}
	}
	return &Catalog{
		root:      canonicalRoot,
		imageRoot: imageRoot,
		runner:    runner,
		byID:      make(map[string]ImageRecord),
	}, nil
}

func (catalog *Catalog) Root() string { return catalog.root }

func (catalog *Catalog) LoadInitial() error {
	references := make(map[string]float64)
	contentRoot := filepath.Join(catalog.root, "content")
	err := filepath.WalkDir(contentRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(path)) != ".tex" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, match := range initialReferencePattern.FindAllStringSubmatch(string(data), -1) {
			relativePath := filepath.ToSlash(filepath.Clean(strings.TrimSpace(match[2])))
			width := 0.0
			if widthMatch := explicitWidthPattern.FindStringSubmatch(match[1]); widthMatch != nil {
				width = parseFloat(widthMatch[1])
			}
			if existing, ok := references[relativePath]; !ok || existing == 0 {
				references[relativePath] = width
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	mapped := make(map[string]float64)
	trimmed := make(map[string]string)
	if data, readErr := os.ReadFile(filepath.Join(catalog.root, "tools", "typeset", "generated_image_layout.tex")); readErr == nil {
		for _, match := range generatedLayoutPattern.FindAllStringSubmatch(string(data), -1) {
			mapped[match[1]] = parseFloat(match[2])
		}
		for _, match := range generatedTrimPattern.FindAllStringSubmatch(string(data), -1) {
			trimmed[match[1]] = match[2]
		}
	}
	paths := make([]string, 0, len(references))
	for path := range references {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	records := make([]ImageRecord, 0, len(paths))
	for _, relativePath := range paths {
		record, ok := catalog.baseRecord(relativePath)
		if !ok {
			continue
		}
		record.Status = "pending"
		record.Reason = "awaiting_detection"
		record.ExplicitWidthCM = references[relativePath]
		if width := mapped[relativePath]; width > 0 {
			record.Status = "mapped"
			record.Reason = "cached_generated_layout"
			record.WidthCM = width
			record.Trim = "0bp 0bp 0bp 0bp"
		} else if trim, ok := trimmed[relativePath]; ok {
			record.Status = "trim-only"
			record.Reason = "cached_trim_layout"
			record.Trim = trim
		}
		if catalog.layouts != nil {
			if width, ok := catalog.layouts.Get(relativePath); ok {
				record.Manual = true
				record.ManualWidthCM = width
			}
		}
		if catalog.trimPasses != nil {
			record.TrimPassed = catalog.trimPasses.Passed(record.Path, record.Hash)
		}
		records = append(records, record)
	}
	catalog.publish(records)
	cachedReport := filepath.Join(catalog.root, "tmp", "manual_crop", "report.tsv")
	if err := catalog.LoadReport(cachedReport); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("读取缓存检测报告: %w", err)
	}
	return nil
}

func (catalog *Catalog) Refresh(ctx context.Context) error {
	workDir := filepath.Join(catalog.root, "tmp", "manual_crop")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}
	output := filepath.Join(workDir, "generated_image_layout.tex")
	report := filepath.Join(workDir, "report.tsv")
	if err := catalog.runner.Run(ctx, catalog.root, output, report); err != nil {
		catalog.mu.Lock()
		catalog.scanError = err.Error()
		catalog.mu.Unlock()
		return err
	}
	if err := catalog.LoadReport(report); err != nil {
		catalog.mu.Lock()
		catalog.scanError = err.Error()
		catalog.mu.Unlock()
		return err
	}
	return nil
}

func (catalog *Catalog) StartRefresh(ctx context.Context) bool {
	catalog.mu.Lock()
	if catalog.scanning {
		catalog.mu.Unlock()
		return false
	}
	catalog.scanning = true
	catalog.mu.Unlock()
	go func() {
		_ = catalog.Refresh(ctx)
		catalog.mu.Lock()
		catalog.scanning = false
		catalog.mu.Unlock()
	}()
	return true
}

func (catalog *Catalog) AttachLayouts(layouts layoutAccess) {
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	catalog.layouts = layouts
	for index := range catalog.records {
		if width, ok := layouts.Get(catalog.records[index].Path); ok {
			catalog.records[index].Manual = true
			catalog.records[index].ManualWidthCM = width
		}
	}
}

func (catalog *Catalog) AttachTrimPasses(passes *TrimPassStore) {
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	catalog.trimPasses = passes
	for index := range catalog.records {
		catalog.records[index].TrimPassed = passes.Passed(catalog.records[index].Path, catalog.records[index].Hash)
		catalog.byID[catalog.records[index].ID] = catalog.records[index]
	}
}

func (catalog *Catalog) LoadReport(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	records, err := catalog.parseReport(file)
	if err != nil {
		return err
	}
	catalog.mu.RLock()
	existing := append([]ImageRecord(nil), catalog.records...)
	catalog.mu.RUnlock()
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		seen[record.Path] = struct{}{}
	}
	for _, record := range existing {
		if _, ok := seen[record.Path]; !ok {
			records = append(records, record)
		}
	}
	sortRecords(records)
	for index := range records {
		if catalog.layouts != nil {
			if width, ok := catalog.layouts.Get(records[index].Path); ok {
				records[index].Manual = true
				records[index].ManualWidthCM = width
			}
		}
		if catalog.trimPasses != nil {
			records[index].TrimPassed = catalog.trimPasses.Passed(records[index].Path, records[index].Hash)
		}
	}
	catalog.publish(records)
	return nil
}

func (catalog *Catalog) publish(records []ImageRecord) {
	byID := make(map[string]ImageRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	catalog.mu.Lock()
	catalog.records = records
	catalog.byID = byID
	catalog.scanError = ""
	catalog.mu.Unlock()
}

func (catalog *Catalog) parseReport(reader io.Reader) ([]ImageRecord, error) {
	tsv := csv.NewReader(reader)
	tsv.Comma = '\t'
	tsv.FieldsPerRecord = -1
	headers, err := tsv.Read()
	if err != nil {
		return nil, fmt.Errorf("读取检测报告表头: %w", err)
	}
	index := make(map[string]int, len(headers))
	for column, header := range headers {
		index[strings.TrimSpace(header)] = column
	}
	if _, ok := index["path"]; !ok {
		return nil, fmt.Errorf("检测报告缺少 path 列")
	}
	if _, ok := index["status"]; !ok {
		return nil, fmt.Errorf("检测报告缺少 status 列")
	}
	var records []ImageRecord
	for {
		row, readErr := tsv.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("读取检测报告: %w", readErr)
		}
		value := func(name string) string {
			column, ok := index[name]
			if !ok || column >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[column])
		}
		relativePath := filepath.ToSlash(filepath.Clean(value("path")))
		absolutePath, ok := catalog.safeImagePath(relativePath)
		if !ok {
			continue
		}
		file, openErr := os.Open(absolutePath)
		if openErr != nil {
			continue
		}
		config, format, decodeErr := image.DecodeConfig(file)
		file.Close()
		if decodeErr != nil || (format != "png" && format != "jpeg") {
			continue
		}
		info, statErr := os.Stat(absolutePath)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		hash, hashErr := fileSHA256(absolutePath)
		if hashErr != nil {
			continue
		}
		parts := strings.Split(relativePath, "/")
		if len(parts) < 4 {
			continue
		}
		records = append(records, ImageRecord{
			ID:         stableImageID(relativePath),
			Path:       relativePath,
			Year:       parts[1],
			Paper:      parts[2],
			Format:     format,
			Status:     value("status"),
			Reason:     value("reason"),
			Confidence: value("confidence"),
			Width:      config.Width,
			Height:     config.Height,
			DensityX:   parseFloat(value("density_x")),
			WidthCM:    parseFloat(value("width_cm")),
			Trim:       value("trim"),
			Hash:       hash,
			ModifiedAt: info.ModTime(),
		})
	}
	sortRecords(records)
	return records, nil
}

func (catalog *Catalog) baseRecord(relativePath string) (ImageRecord, bool) {
	absolutePath, ok := catalog.safeImagePath(relativePath)
	if !ok {
		return ImageRecord{}, false
	}
	file, err := os.Open(absolutePath)
	if err != nil {
		return ImageRecord{}, false
	}
	config, format, decodeErr := image.DecodeConfig(file)
	file.Close()
	if decodeErr != nil || (format != "png" && format != "jpeg") {
		return ImageRecord{}, false
	}
	info, err := os.Stat(absolutePath)
	if err != nil || !info.Mode().IsRegular() {
		return ImageRecord{}, false
	}
	hash, err := fileSHA256(absolutePath)
	if err != nil {
		return ImageRecord{}, false
	}
	parts := strings.Split(relativePath, "/")
	if len(parts) < 4 {
		return ImageRecord{}, false
	}
	return ImageRecord{
		ID:         stableImageID(relativePath),
		Path:       relativePath,
		Year:       parts[1],
		Paper:      parts[2],
		Format:     format,
		Width:      config.Width,
		Height:     config.Height,
		DensityX:   72,
		Hash:       hash,
		ModifiedAt: info.ModTime(),
	}, true
}

func (catalog *Catalog) safeImagePath(relativePath string) (string, bool) {
	if filepath.IsAbs(relativePath) || !strings.HasPrefix(relativePath, "img/") {
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(relativePath))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return "", false
	}
	candidate := filepath.Join(catalog.root, filepath.FromSlash(relativePath))
	canonical, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(catalog.imageRoot, canonical)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return canonical, true
}

func (catalog *Catalog) Resolve(id string) (ImageRecord, bool) {
	catalog.mu.RLock()
	defer catalog.mu.RUnlock()
	record, ok := catalog.byID[id]
	return record, ok
}

func (catalog *Catalog) Query(filter CatalogFilter) CatalogPage {
	catalog.mu.RLock()
	records := append([]ImageRecord(nil), catalog.records...)
	scanning := catalog.scanning
	scanError := catalog.scanError
	catalog.mu.RUnlock()

	stats := CatalogStats{Total: len(records)}
	statusSet := make(map[string]struct{})
	reasonSet := make(map[string]struct{})
	yearSet := make(map[string]struct{})
	paperSet := make(map[string]struct{})
	for _, record := range records {
		if record.Status != "" {
			statusSet[record.Status] = struct{}{}
		}
		if record.Reason != "" {
			reasonSet[record.Reason] = struct{}{}
		}
		yearSet[record.Year] = struct{}{}
		paperSet[record.Paper] = struct{}{}
		if record.LowConfidence() {
			stats.LowConfidence++
		}
		if record.Status == "mapped" || record.TrimPassed {
			stats.Mapped++
		}
		if record.Manual {
			stats.Manual++
		}
	}
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	filtered := records[:0]
	for _, record := range records {
		if filter.LowConfidence && filter.ConfidenceKind != "trim-passed" && filter.ConfidenceKind != "trim-only" && !record.LowConfidence() {
			continue
		}
		switch filter.ConfidenceKind {
		case "crop-review":
			if !record.NeedsCropReview() {
				continue
			}
		case "trim-only":
			if record.Status != "trim-only" || record.TrimPassed {
				continue
			}
		case "non-trim":
			if !record.NeedsManual() {
				continue
			}
		case "trim-passed":
			if !record.TrimPassed {
				continue
			}
		}
		if filter.Status != "" && record.Status != filter.Status {
			continue
		}
		if filter.Reason != "" && record.Reason != filter.Reason {
			continue
		}
		if filter.Year != "" && record.Year != filter.Year {
			continue
		}
		if filter.Paper != "" && record.Paper != filter.Paper {
			continue
		}
		if filter.Manual != nil && record.Manual != *filter.Manual {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(record.Path+" "+record.Reason+" "+record.Status), query) {
			continue
		}
		filtered = append(filtered, record)
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 36
	}
	if pageSize > 100 {
		pageSize = 100
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	total := len(filtered)
	pageCount := (total + pageSize - 1) / pageSize
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	items := make([]ImageRecord, end-start)
	copy(items, filtered[start:end])
	return CatalogPage{
		Items:     items,
		Total:     total,
		Page:      page,
		PageSize:  pageSize,
		PageCount: pageCount,
		Stats:     stats,
		Facets: CatalogFacets{
			Statuses: sortedSet(statusSet, false),
			Reasons:  sortedSet(reasonSet, false),
			Years:    sortedSet(yearSet, true),
			Papers:   sortedSet(paperSet, false),
		},
		Scanning:  scanning,
		ScanError: scanError,
	}
}

func sortedSet(values map[string]struct{}, descending bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	if descending {
		for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
			result[left], result[right] = result[right], result[left]
		}
	}
	return result
}

func (catalog *Catalog) Update(record ImageRecord) {
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	if _, ok := catalog.byID[record.ID]; !ok {
		return
	}
	catalog.byID[record.ID] = record
	for index := range catalog.records {
		if catalog.records[index].ID == record.ID {
			catalog.records[index] = record
			break
		}
	}
	sortRecords(catalog.records)
}

func (catalog *Catalog) SetTrimPass(record ImageRecord, passed bool) (ImageRecord, error) {
	if record.Status != "trim-only" || catalog.trimPasses == nil {
		return ImageRecord{}, fmt.Errorf("only trim-only images can be passed")
	}
	if err := catalog.trimPasses.Set(record.Path, record.Hash, passed); err != nil {
		return ImageRecord{}, err
	}
	record.TrimPassed = passed
	catalog.Update(record)
	return record, nil
}

func sortRecords(records []ImageRecord) {
	sort.Slice(records, func(i, j int) bool {
		if records[i].Year != records[j].Year {
			return records[i].Year > records[j].Year
		}
		if records[i].Paper != records[j].Paper {
			return records[i].Paper < records[j].Paper
		}
		return records[i].Path < records[j].Path
	})
}

func stableImageID(relativePath string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(relativePath)))
	return hex.EncodeToString(digest[:8])
}

func fileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func parseFloat(value string) float64 {
	number, _ := strconv.ParseFloat(value, 64)
	return number
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/crop/internal/cropcore"
)

var (
	ErrConflict   = errors.New("image changed since it was loaded")
	ErrInvalidBox = errors.New("invalid crop box")
	ErrNoHistory  = errors.New("no undo history")
	ErrNoChange   = errors.New("crop box covers the full image")
	ErrUnsafePath = errors.New("unsafe image path")
)

type layoutAccess interface {
	Get(path string) (float64, bool)
	Set(path string, widthCM float64) error
	Delete(path string) error
}

type CropCommand struct {
	Box      cropcore.Box `json:"box"`
	BaseHash string       `json:"base_hash"`
	WidthCM  float64      `json:"width_cm,omitempty"`
}

type MutationResult struct {
	Record       ImageRecord `json:"record"`
	HistoryCount int         `json:"history_count"`
	CanUndo      bool        `json:"can_undo"`
}

type historyMetadata struct {
	Path         string    `json:"path"`
	Hash         string    `json:"hash"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	PriorWidthCM *float64  `json:"prior_width_cm,omitempty"`
	ImageFile    string    `json:"image_file"`
	CreatedAt    time.Time `json:"created_at"`
}

type historyVersion struct {
	dir      string
	metadata historyMetadata
}

type ImageStore struct {
	mu          sync.Mutex
	root        string
	imageRoot   string
	historyRoot string
	layouts     layoutAccess
}

func NewImageStore(root, historyRoot string, layouts layoutAccess) (*ImageStore, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	canonicalRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return nil, err
	}
	imageRoot, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, "img"))
	if err != nil {
		return nil, err
	}
	absoluteHistory, err := filepath.Abs(historyRoot)
	if err != nil {
		return nil, err
	}
	if layouts == nil {
		return nil, errors.New("layout store is required")
	}
	return &ImageStore{
		root:        canonicalRoot,
		imageRoot:   imageRoot,
		historyRoot: absoluteHistory,
		layouts:     layouts,
	}, nil
}

func (store *ImageStore) Crop(ctx context.Context, record ImageRecord, command CropCommand) (MutationResult, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return MutationResult{}, err
	}
	path, err := store.safePath(record.Path)
	if err != nil {
		return MutationResult{}, err
	}
	currentHash, err := fileSHA256(path)
	if err != nil {
		return MutationResult{}, err
	}
	if command.BaseHash == "" || command.BaseHash != currentHash {
		return MutationResult{}, ErrConflict
	}
	file, err := os.Open(path)
	if err != nil {
		return MutationResult{}, err
	}
	source, format, decodeErr := image.Decode(file)
	closeErr := file.Close()
	if decodeErr != nil {
		return MutationResult{}, decodeErr
	}
	if closeErr != nil {
		return MutationResult{}, closeErr
	}
	if err := cropcore.Validate(command.Box, source.Bounds()); err != nil || command.Box.Width() < 2 || command.Box.Height() < 2 {
		return MutationResult{}, fmt.Errorf("%w: %v", ErrInvalidBox, err)
	}
	if command.Box.X1 == 0 && command.Box.Y1 == 0 && command.Box.X2 == source.Bounds().Dx() && command.Box.Y2 == source.Bounds().Dy() {
		return MutationResult{}, ErrNoChange
	}
	backup, err := store.saveHistory(record, path, currentHash)
	if err != nil {
		return MutationResult{}, err
	}
	keepBackup := false
	defer func() {
		if !keepBackup {
			_ = os.RemoveAll(backup.dir)
		}
	}()

	cropped, err := cropcore.Crop(source, command.Box)
	if err != nil {
		return MutationResult{}, fmt.Errorf("%w: %v", ErrInvalidBox, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return MutationResult{}, err
	}
	if err := atomicWriteImage(path, cropped, format, info.Mode().Perm()); err != nil {
		return MutationResult{}, err
	}
	widthCM := ChooseWidthCM(record, command.WidthCM, command.Box)
	if err := store.layouts.Set(record.Path, widthCM); err != nil {
		backupBytes, readErr := os.ReadFile(filepath.Join(backup.dir, backup.metadata.ImageFile))
		if readErr != nil {
			return MutationResult{}, fmt.Errorf("写入映射失败: %v；读取图片备份失败: %w", err, readErr)
		}
		if rollbackErr := atomicWriteBytes(path, backupBytes, info.Mode().Perm()); rollbackErr != nil {
			return MutationResult{}, fmt.Errorf("写入映射失败: %v；图片回滚失败: %w", err, rollbackErr)
		}
		return MutationResult{}, fmt.Errorf("写入映射失败，图片已回滚: %w", err)
	}
	updated, err := refreshedRecord(record, path)
	if err != nil {
		return MutationResult{}, err
	}
	updated.Manual = true
	updated.ManualWidthCM = widthCM
	updated.Trim = "0bp 0bp 0bp 0bp"
	keepBackup = true
	store.pruneHistory(record.ID, 10)
	count := store.historyCount(record.ID)
	return MutationResult{Record: updated, HistoryCount: count, CanUndo: count > 0}, nil
}

func (store *ImageStore) Undo(ctx context.Context, record ImageRecord, baseHash string) (MutationResult, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return MutationResult{}, err
	}
	path, err := store.safePath(record.Path)
	if err != nil {
		return MutationResult{}, err
	}
	currentHash, err := fileSHA256(path)
	if err != nil {
		return MutationResult{}, err
	}
	if baseHash == "" || baseHash != currentHash {
		return MutationResult{}, ErrConflict
	}
	version, err := store.latestHistory(record.ID)
	if err != nil {
		return MutationResult{}, err
	}
	restoredBytes, err := os.ReadFile(filepath.Join(version.dir, version.metadata.ImageFile))
	if err != nil {
		return MutationResult{}, err
	}
	currentBytes, err := os.ReadFile(path)
	if err != nil {
		return MutationResult{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return MutationResult{}, err
	}
	currentWidth, hadCurrentWidth := store.layouts.Get(record.Path)
	if err := atomicWriteBytes(path, restoredBytes, info.Mode().Perm()); err != nil {
		return MutationResult{}, err
	}
	if err := restoreLayout(store.layouts, record.Path, version.metadata.PriorWidthCM); err != nil {
		_ = atomicWriteBytes(path, currentBytes, info.Mode().Perm())
		_ = restoreKnownLayout(store.layouts, record.Path, currentWidth, hadCurrentWidth)
		return MutationResult{}, fmt.Errorf("恢复映射失败，图片已回滚: %w", err)
	}
	if err := os.RemoveAll(version.dir); err != nil {
		return MutationResult{}, err
	}
	updated, err := refreshedRecord(record, path)
	if err != nil {
		return MutationResult{}, err
	}
	if version.metadata.PriorWidthCM != nil {
		updated.Manual = true
		updated.ManualWidthCM = *version.metadata.PriorWidthCM
		updated.Trim = "0bp 0bp 0bp 0bp"
	} else {
		updated.Manual = false
		updated.ManualWidthCM = 0
	}
	count := store.historyCount(record.ID)
	return MutationResult{Record: updated, HistoryCount: count, CanUndo: count > 0}, nil
}

func (store *ImageStore) safePath(relativePath string) (string, error) {
	if !validImageRelativePath(relativePath) {
		return "", ErrUnsafePath
	}
	ext := strings.ToLower(filepath.Ext(relativePath))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return "", ErrUnsafePath
	}
	candidate := filepath.Join(store.root, filepath.FromSlash(relativePath))
	canonical, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsafePath, err)
	}
	rel, err := filepath.Rel(store.imageRoot, canonical)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", ErrUnsafePath
	}
	return canonical, nil
}

func (store *ImageStore) saveHistory(record ImageRecord, imagePath, hash string) (historyVersion, error) {
	bytes, err := os.ReadFile(imagePath)
	if err != nil {
		return historyVersion{}, err
	}
	versionDir := filepath.Join(store.historyRoot, record.ID, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		return historyVersion{}, err
	}
	imageFile := "image" + strings.ToLower(filepath.Ext(record.Path))
	if err := writeSyncedFile(filepath.Join(versionDir, imageFile), bytes, 0o600); err != nil {
		_ = os.RemoveAll(versionDir)
		return historyVersion{}, err
	}
	metadata := historyMetadata{
		Path:      record.Path,
		Hash:      hash,
		Width:     record.Width,
		Height:    record.Height,
		ImageFile: imageFile,
		CreatedAt: time.Now().UTC(),
	}
	if width, ok := store.layouts.Get(record.Path); ok {
		metadata.PriorWidthCM = &width
	}
	encoded, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		_ = os.RemoveAll(versionDir)
		return historyVersion{}, err
	}
	encoded = append(encoded, '\n')
	if err := writeSyncedFile(filepath.Join(versionDir, "metadata.json"), encoded, 0o600); err != nil {
		_ = os.RemoveAll(versionDir)
		return historyVersion{}, err
	}
	return historyVersion{dir: versionDir, metadata: metadata}, nil
}

func (store *ImageStore) latestHistory(id string) (historyVersion, error) {
	root := filepath.Join(store.historyRoot, id)
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return historyVersion{}, ErrNoHistory
	}
	if err != nil {
		return historyVersion{}, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return historyVersion{}, ErrNoHistory
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	dir := filepath.Join(root, names[0])
	data, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return historyVersion{}, err
	}
	var metadata historyMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return historyVersion{}, err
	}
	return historyVersion{dir: dir, metadata: metadata}, nil
}

func (store *ImageStore) pruneHistory(id string, limit int) {
	root := filepath.Join(store.historyRoot, id)
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) <= limit {
		return
	}
	for _, name := range names[limit:] {
		_ = os.RemoveAll(filepath.Join(root, name))
	}
}

func (store *ImageStore) historyCount(id string) int {
	entries, err := os.ReadDir(filepath.Join(store.historyRoot, id))
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			count++
		}
	}
	return count
}

func atomicWriteImage(path string, img image.Image, format string, mode os.FileMode) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".manual-crop-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	switch format {
	case "png":
		encoder := png.Encoder{CompressionLevel: png.BestCompression}
		err = encoder.Encode(temp, img)
	case "jpeg":
		err = jpeg.Encode(temp, img, &jpeg.Options{Quality: 100})
	default:
		err = fmt.Errorf("unsupported image format %q", format)
	}
	if err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func atomicWriteBytes(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".manual-crop-restore-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func writeSyncedFile(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func refreshedRecord(record ImageRecord, path string) (ImageRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return ImageRecord{}, err
	}
	config, format, decodeErr := image.DecodeConfig(file)
	closeErr := file.Close()
	if decodeErr != nil {
		return ImageRecord{}, decodeErr
	}
	if closeErr != nil {
		return ImageRecord{}, closeErr
	}
	hash, err := fileSHA256(path)
	if err != nil {
		return ImageRecord{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return ImageRecord{}, err
	}
	record.Width = config.Width
	record.Height = config.Height
	record.Format = format
	record.Hash = hash
	record.ModifiedAt = info.ModTime()
	return record, nil
}

func restoreLayout(layouts layoutAccess, path string, width *float64) error {
	if width == nil {
		return layouts.Delete(path)
	}
	return layouts.Set(path, *width)
}

func restoreKnownLayout(layouts layoutAccess, path string, width float64, exists bool) error {
	if exists {
		return layouts.Set(path, width)
	}
	return layouts.Delete(path)
}

package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type ProgressPaper struct {
	ContentPath string `json:"content_path"`
	SourcePDF   string `json:"source_pdf"`
	Status      string `json:"status"`
	ThreadID    string `json:"thread_id,omitempty"`
	Phase       string `json:"phase"`
}

type ProgressEvent struct {
	Timestamp   string `json:"timestamp"`
	Event       string `json:"event"`
	ContentPath string `json:"content_path"`
	ThreadID    string `json:"thread_id,omitempty"`
	Reason      string `json:"reason"`
}

type BatchProgress struct {
	Campaign     string          `json:"campaign"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Total        int             `json:"total"`
	Queued       int             `json:"queued"`
	Active       int             `json:"active"`
	Review       int             `json:"review"`
	Completed    int             `json:"completed"`
	Blocked      int             `json:"blocked"`
	Percent      float64         `json:"percent"`
	ActiveItems  []ProgressPaper `json:"active_items"`
	RecentEvents []ProgressEvent `json:"recent_events"`
	Error        string          `json:"error,omitempty"`
}

type ProgressReader struct {
	root string
}

func NewProgressReader(root string) *ProgressReader {
	return &ProgressReader{root: root}
}

func (reader *ProgressReader) Snapshot() (BatchProgress, error) {
	campaign := "crop-review"
	manifestPath := filepath.Join(reader.root, "tools", "crop", "manifest.tsv")
	eventsPath := filepath.Join(reader.root, "tools", "crop", "events.tsv")
	targets, err := reader.targets()
	if _, statErr := os.Stat(filepath.Join(reader.root, "tmp", "scale_review_worklist.tsv")); statErr == nil {
		campaign = "scale-review"
		manifestPath = filepath.Join(reader.root, "tools", "typeset", "manifest.tsv")
		eventsPath = filepath.Join(reader.root, "tools", "typeset", "events.tsv")
		targets, err = reader.targetsFromWorklist(filepath.Join(reader.root, "tmp", "scale_review_worklist.tsv"))
	}
	if err != nil {
		return BatchProgress{}, err
	}
	manifest, err := readProgressManifest(manifestPath)
	if err != nil {
		return BatchProgress{}, err
	}
	events, err := readProgressEvents(eventsPath, targets)
	if err != nil {
		return BatchProgress{}, err
	}
	lastLifecycle := make(map[string]ProgressEvent)
	priorToActivate := make(map[string]ProgressEvent)
	for _, event := range events {
		switch event.Event {
		case "activate":
			priorToActivate[event.ContentPath] = lastLifecycle[event.ContentPath]
			lastLifecycle[event.ContentPath] = event
		case "complete", "pass", "block", "reopen", "retire", "restore":
			lastLifecycle[event.ContentPath] = event
		}
	}

	snapshot := BatchProgress{Campaign: campaign, UpdatedAt: time.Now(), Total: len(targets)}
	for _, contentPath := range targets {
		row, ok := manifest[contentPath]
		if !ok {
			snapshot.Queued++
			continue
		}
		last := lastLifecycle[contentPath]
		switch {
		case row.Status == "completed":
			snapshot.Completed++
		case row.ActiveAgentID != "" && row.ActiveAgentID != "-":
			phase := "首轮"
			if priorToActivate[contentPath].Event == "complete" {
				phase = "复审"
			}
			snapshot.Active++
			snapshot.ActiveItems = append(snapshot.ActiveItems, ProgressPaper{
				ContentPath: contentPath,
				SourcePDF:   row.SourcePDF,
				Status:      row.Status,
				ThreadID:    row.ActiveAgentID,
				Phase:       phase,
			})
		case last.Event == "block":
			snapshot.Blocked++
		case row.Status == "processing" && last.Event == "complete":
			snapshot.Review++
		default:
			snapshot.Queued++
		}
	}
	if snapshot.Total > 0 {
		snapshot.Percent = math.Round(float64(snapshot.Completed)*1000/float64(snapshot.Total)) / 10
	}
	sort.Slice(snapshot.ActiveItems, func(i, j int) bool {
		return snapshot.ActiveItems[i].ContentPath > snapshot.ActiveItems[j].ContentPath
	})
	for index := len(events) - 1; index >= 0 && len(snapshot.RecentEvents) < 12; index-- {
		snapshot.RecentEvents = append(snapshot.RecentEvents, events[index])
	}
	return snapshot, nil
}

type progressManifestRow struct {
	SourcePDF     string
	Status        string
	ActiveAgentID string
}

func (reader *ProgressReader) targets() ([]string, error) {
	worklist := filepath.Join(reader.root, "tmp", "low_confidence_crop_worklist.tsv")
	if _, err := os.Stat(worklist); err == nil {
		return reader.targetsFromWorklist(worklist)
	}
	report := filepath.Join(reader.root, "tmp", "manual_crop", "report.tsv")
	rows, err := readTSV(report)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	index := headerIndex(rows[0])
	pathIndex, hasPath := index["path"]
	statusIndex, hasStatus := index["status"]
	if !hasPath || !hasStatus {
		return nil, fmt.Errorf("detector report missing path/status columns")
	}
	seen := make(map[string]struct{})
	var targets []string
	for _, row := range rows[1:] {
		if pathIndex >= len(row) || statusIndex >= len(row) || row[statusIndex] == "mapped" {
			continue
		}
		parts := strings.Split(filepath.ToSlash(filepath.Clean(row[pathIndex])), "/")
		if len(parts) < 4 || parts[0] != "img" {
			continue
		}
		contentPath := "content/" + parts[1] + "/" + parts[2] + ".tex"
		if _, err := os.Stat(filepath.Join(reader.root, filepath.FromSlash(contentPath))); err != nil {
			continue
		}
		if _, ok := seen[contentPath]; !ok {
			seen[contentPath] = struct{}{}
			targets = append(targets, contentPath)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(targets)))
	return targets, nil
}

func (reader *ProgressReader) targetsFromWorklist(worklist string) ([]string, error) {
	rows, err := readTSV(worklist)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	var targets []string
	for _, row := range rows {
		if len(row) == 0 || row[0] == "content_path" || !strings.HasPrefix(row[0], "content/") {
			continue
		}
		if _, ok := seen[row[0]]; !ok {
			seen[row[0]] = struct{}{}
			targets = append(targets, row[0])
		}
	}
	return targets, nil
}

func readProgressManifest(path string) (map[string]progressManifestRow, error) {
	rows, err := readTSV(path)
	if err != nil {
		return nil, err
	}
	result := make(map[string]progressManifestRow)
	for _, row := range rows {
		if len(row) < 4 || row[0] == "content_path" {
			continue
		}
		result[row[0]] = progressManifestRow{SourcePDF: row[1], Status: row[2], ActiveAgentID: row[3]}
	}
	return result, nil
}

func readProgressEvents(path string, targets []string) ([]ProgressEvent, error) {
	rows, err := readTSV(path)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		wanted[target] = struct{}{}
	}
	var result []ProgressEvent
	for _, row := range rows {
		if len(row) < 5 || row[0] == "timestamp" {
			continue
		}
		if _, ok := wanted[row[2]]; !ok {
			continue
		}
		result = append(result, ProgressEvent{Timestamp: row[0], Event: row[1], ContentPath: row[2], ThreadID: row[3], Reason: row[4]})
	}
	return result, nil
}

func readTSV(path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	var rows [][]string
	for {
		row, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
		for index := range row {
			row[index] = strings.TrimSpace(row[index])
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func headerIndex(row []string) map[string]int {
	result := make(map[string]int, len(row))
	for index, value := range row {
		result[strings.TrimSpace(value)] = index
	}
	return result
}

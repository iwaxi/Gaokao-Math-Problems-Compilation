package main

import "time"

type ImageRecord struct {
	ID              string    `json:"id"`
	Path            string    `json:"path"`
	Year            string    `json:"year"`
	Paper           string    `json:"paper"`
	Format          string    `json:"format"`
	Status          string    `json:"status"`
	Reason          string    `json:"reason"`
	Confidence      string    `json:"confidence"`
	Width           int       `json:"width"`
	Height          int       `json:"height"`
	DensityX        float64   `json:"density_x"`
	WidthCM         float64   `json:"width_cm"`
	ExplicitWidthCM float64   `json:"explicit_width_cm,omitempty"`
	ManualWidthCM   float64   `json:"manual_width_cm,omitempty"`
	Trim            string    `json:"trim"`
	Manual          bool      `json:"manual"`
	TrimPassed      bool      `json:"trim_passed"`
	Hash            string    `json:"hash"`
	ModifiedAt      time.Time `json:"modified_at"`
}

func (record ImageRecord) LowConfidence() bool {
	return record.NeedsManual()
}

func (record ImageRecord) NeedsCropReview() bool {
	return record.NeedsManual()
}

func (record ImageRecord) NeedsManual() bool {
	if record.Status != "skipped" {
		return false
	}
	return !directPassReason(record.Reason)
}

func directPassReason(reason string) bool {
	switch reason {
	case "choice_size_rule", "manual_crop_options", "nonuniform_or_photographic_background", "photographic_color_variation":
		return true
	default:
		return false
	}
}

type CatalogFilter struct {
	Status         string
	Reason         string
	Year           string
	Paper          string
	Query          string
	LowConfidence  bool
	ConfidenceKind string
	Manual         *bool
	Page           int
	PageSize       int
}

type CatalogStats struct {
	Total         int `json:"total"`
	LowConfidence int `json:"low_confidence"`
	Mapped        int `json:"mapped"`
	Manual        int `json:"manual"`
}

type CatalogFacets struct {
	Statuses []string `json:"statuses"`
	Reasons  []string `json:"reasons"`
	Years    []string `json:"years"`
	Papers   []string `json:"papers"`
}

type CatalogPage struct {
	Items     []ImageRecord `json:"items"`
	Total     int           `json:"total"`
	Page      int           `json:"page"`
	PageSize  int           `json:"page_size"`
	PageCount int           `json:"page_count"`
	Stats     CatalogStats  `json:"stats"`
	Facets    CatalogFacets `json:"facets"`
	Scanning  bool          `json:"scanning"`
	ScanError string        `json:"scan_error,omitempty"`
}

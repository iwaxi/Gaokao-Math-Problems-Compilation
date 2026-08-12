package main

import "testing"

func TestLowConfidenceExcludesPendingAndPolicySkips(t *testing.T) {
	tests := []struct {
		name   string
		record ImageRecord
		low    bool
		manual bool
	}{
		{"mapped", ImageRecord{Status: "mapped"}, false, false},
		{"pending", ImageRecord{Status: "pending", Reason: "awaiting_detection"}, false, false},
		{"trim only with white border", ImageRecord{Status: "trim-only", Trim: "2bp 0bp 0bp 0bp"}, false, false},
		{"trim only with zero trim", ImageRecord{Status: "trim-only", Trim: "0bp 0bp 0bp 0bp"}, false, false},
		{"trim passed", ImageRecord{Status: "trim-only", Trim: "2bp 0bp 0bp 0bp", TrimPassed: true}, false, false},
		{"choice policy", ImageRecord{Status: "skipped", Reason: "choice_size_rule"}, false, false},
		{"manual crop options", ImageRecord{Status: "skipped", Reason: "manual_crop_options"}, false, false},
		{"photographic background", ImageRecord{Status: "skipped", Reason: "nonuniform_or_photographic_background"}, false, false},
		{"photographic color variation", ImageRecord{Status: "skipped", Reason: "photographic_color_variation"}, false, false},
		{"detector failure", ImageRecord{Status: "skipped", Reason: "low_detector_confidence"}, true, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.record.LowConfidence(); got != test.low {
				t.Fatalf("LowConfidence()=%v want %v", got, test.low)
			}
			if got := test.record.NeedsManual(); got != test.manual {
				t.Fatalf("NeedsManual()=%v want %v", got, test.manual)
			}
		})
	}
}

func TestNeedsCropReviewRequiresActualDetectorFailure(t *testing.T) {
	if !((ImageRecord{Status: "skipped", Reason: "low_detector_confidence"}).NeedsCropReview()) {
		t.Fatal("actual detector failure should require crop review")
	}
	if (ImageRecord{Status: "trim-only", Trim: "32bp 84bp 74bp 28bp"}).NeedsCropReview() {
		t.Fatal("trim-only means crop detection passed")
	}
}

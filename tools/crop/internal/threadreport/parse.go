package threadreport

import (
	"fmt"
	"strings"
)

type Phase string

const (
	Initial Phase = "initial"
	Review  Phase = "review"
)

type Decision struct {
	Token    string `json:"token"`
	Event    string `json:"event"`
	Reason   string `json:"reason"`
	AlsoRisk bool   `json:"also_risk"`
}

// Parse converts the required leading protocol token into a crop-queue event.
// PASS is deliberately valid only for a fresh review thread.
func Parse(report string, phase Phase) (Decision, error) {
	trimmed := strings.TrimSpace(report)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return Decision{}, fmt.Errorf("empty report")
	}
	token := strings.ToUpper(strings.Trim(fields[0], ":："))
	reason := compactReason(trimmed)
	switch token {
	case "PASS":
		if phase != Review {
			return Decision{}, fmt.Errorf("PASS is only valid for a fresh review thread")
		}
		return Decision{Token: token, Event: "pass", Reason: "crop_review_pass"}, nil
	case "CHANGED":
		return Decision{Token: token, Event: "complete", Reason: reason}, nil
	case "CHECKED":
		return Decision{Token: token, Event: "complete", Reason: reason}, nil
	case "BLOCKED":
		return Decision{Token: token, Event: "block", Reason: reason}, nil
	case "RISK":
		return Decision{Token: token, Event: "complete", Reason: reason, AlsoRisk: true}, nil
	default:
		return Decision{}, fmt.Errorf("unknown leading token %q", fields[0])
	}
}

func compactReason(report string) string {
	result := strings.Join(strings.Fields(report), " ")
	if len([]rune(result)) > 240 {
		result = string([]rune(result)[:240])
	}
	return result
}

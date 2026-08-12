package threadreport

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/DxAThing/Gaokao-Math-Problems-Compilation/tools/typeset/baseline"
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

var changedWithoutPersistedChange = regexp.MustCompile(
	`(?:最终)?(?:净文本|内容|哈希).{0,16}(?:入场|改前|原始|原样).{0,12}(?:一致|相同|不变)|` +
		`(?:最终)?(?:无|没有|不存在)(?:任何)?净改动|净改动(?:为|是)?零`,
)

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
		if changedWithoutPersistedChange.MatchString(trimmed) {
			return Decision{}, fmt.Errorf("CHANGED requires a persisted file change")
		}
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

// ParseWithSolutionBaseline applies the solution campaign's persisted-change
// check while preserving Parse for crop reports and older activation events.
func ParseWithSolutionBaseline(
	report string,
	phase Phase,
	repoRoot string,
	eventsPath string,
) (Decision, error) {
	decision, err := Parse(report, phase)
	if err != nil {
		return Decision{}, err
	}
	if decision.Token == "CHANGED" &&
		strings.Contains(report, "答案来源一致性核验") {
		if err := baseline.ValidateChanged(repoRoot, report, eventsPath); err != nil {
			return Decision{}, err
		}
	}
	return decision, nil
}

func compactReason(report string) string {
	result := strings.Join(strings.Fields(report), " ")
	if len([]rune(result)) > 240 {
		result = string([]rune(result)[:240])
	}
	return result
}

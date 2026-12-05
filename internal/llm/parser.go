// parser.go validates the model's JSON report (§28): attempts safe
// extraction (strips code fences / surrounding prose), validates
// fields, and falls back to a plain-text answer on failure.
package llm

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Report is the structured AI report sent to the frontend.
type Report struct {
	Summary   string `json:"summary"`
	KeyPoints []struct {
		Text    string   `json:"text"`
		Sources []string `json:"sources"`
	} `json:"key_points"`
	Conflicts []struct {
		Text    string   `json:"text"`
		Sources []string `json:"sources"`
	} `json:"conflicts"`
	SourceIDs []string `json:"source_ids"`
}

var fenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
var objRe = regexp.MustCompile("(?s)\\{.*\\}")

// ParseReport extracts and validates the JSON report from model output
// (§28). Returns (report, "", nil) on success or (nil, fallbackText, nil)
// when the JSON is unusable — the caller shows the fallback text.
func ParseReport(raw string) (*Report, string) {
	raw = strings.TrimSpace(raw)
	candidates := []string{raw}
	if m := fenceRe.FindStringSubmatch(raw); m != nil {
		candidates = append([]string{m[1]}, candidates...)
	}
	if m := objRe.FindString(raw); m != "" && m != raw {
		candidates = append(candidates, m)
	}

	for _, cand := range candidates {
		var r Report
		if err := json.Unmarshal([]byte(cand), &r); err != nil {
			continue
		}
		if strings.TrimSpace(r.Summary) == "" {
			continue
		}
		// Drop citation entries referencing unknown sources later at the
		// API layer (it knows the real IDs). Here: structural validation.
		return &r, ""
	}

	// Fallback: show the raw text as a plain answer (§28 step 2).
	fallback := strings.TrimSpace(raw)
	if fenceRe.MatchString(fallback) || objRe.MatchString(fallback) {
		fallback = "AI summary unavailable (unparsable model response)."
	}
	if fallback == "" {
		fallback = "AI summary unavailable."
	}
	return nil, fallback
}

package llm

import "testing"

func TestParseValidJSON(t *testing.T) {
	raw := `{"summary":"TCP works [S1].","key_points":[{"text":"Point [S2].","sources":["S2"]}],"conflicts":[],"source_ids":["S1","S2"]}`
	rep, fallback := ParseReport(raw)
	if rep == nil {
		t.Fatalf("valid JSON rejected: fallback=%q", fallback)
	}
	if rep.Summary == "" || len(rep.KeyPoints) != 1 {
		t.Errorf("bad parse: %+v", rep)
	}
}

func TestParseFencedJSON(t *testing.T) {
	raw := "```json\n{\"summary\":\"Answer.\",\"key_points\":[],\"conflicts\":[],\"source_ids\":[]}\n```"
	rep, _ := ParseReport(raw)
	if rep == nil || rep.Summary != "Answer." {
		t.Fatalf("fenced JSON not parsed: %+v", rep)
	}
}

func TestParseJSONWithProse(t *testing.T) {
	raw := "Here is your report:\n{\"summary\":\"Answer.\",\"key_points\":[],\"conflicts\":[],\"source_ids\":[]}\nHope this helps!"
	rep, _ := ParseReport(raw)
	if rep == nil {
		t.Fatal("embedded JSON not extracted")
	}
}

func TestParseInvalidFallsBack(t *testing.T) {
	raw := "Sorry, I cannot comply with the format."
	rep, fallback := ParseReport(raw)
	if rep != nil {
		t.Fatal("garbage parsed as report")
	}
	if fallback == "" {
		t.Fatal("empty fallback text")
	}
}

func TestParseEmptySummaryRejected(t *testing.T) {
	raw := `{"summary":"","key_points":[],"conflicts":[],"source_ids":[]}`
	rep, _ := ParseReport(raw)
	if rep != nil {
		t.Fatal("empty summary must be rejected")
	}
}

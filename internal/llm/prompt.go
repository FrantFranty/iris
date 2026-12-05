// prompt.go builds the LLM input: system instructions (§27) and the
// numbered source context (§26).
package llm

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SystemPrompt encodes the §27 instruction list.
const SystemPrompt = `You are a precise research assistant.

Rules:
1. Answer the user's query using ONLY the supplied sources.
2. Never invent information.
3. Cite claims using source IDs like [S1], [S3].
4. Identify disagreements between sources and list them under "conflicts".
5. Prefer multiple independent sources when possible.
6. Clearly state when the available sources are insufficient.
7. Keep the report concise.
8. Separate facts from uncertainty.
9. Never cite sources that were not provided.

Respond with ONLY a JSON object, no markdown fences, in this exact shape:
{
  "summary": "Short synthesized answer with [Sx] citations.",
  "key_points": [{"text": "Important fact [S1].", "sources": ["S1"]}],
  "conflicts": [{"text": "Sources disagree about X.", "sources": ["S2","S4"]}],
  "source_ids": ["S1","S2"]
}
If sources are insufficient, return an empty key_points array and explain in summary.`

// SourceInput is one extracted page handed to the model.
type SourceInput struct {
	ID      string
	Title   string
	URL     string
	Domain  string
	Content string
}

// BuildUserPrompt renders §26 format with a total character budget.
// Per-source trimming was already done by the caller (API layer, review
// fix: the double cut here wasted half the budget and could split
// UTF-8 runes); this function only enforces the total cap.
func BuildUserPrompt(query string, sources []SourceInput, totalBudget int) string {
	var b strings.Builder
	b.WriteString("USER QUERY:\n")
	b.WriteString(query)
	b.WriteString("\n\nSOURCES:\n")

	used := 0
	for _, s := range sources {
		chunk := s.Content
		if used+len(chunk) > totalBudget {
			remaining := totalBudget - used
			if remaining < 500 {
				break
			}
			chunk = TruncateRunes(chunk, remaining)
		}
		fmt.Fprintf(&b, "\n%s\nTitle: %s\nURL: %s\nDomain: %s\nContent:\n%s\n",
			s.ID, s.Title, s.URL, s.Domain, chunk)
		used += len(chunk)
	}
	return b.String()
}

// TruncateRunes cuts s to at most maxBytes bytes without splitting a
// UTF-8 rune (same logic as normalize.Truncate; kept local to avoid an
// import cycle-prone dependency).
func TruncateRunes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := s[:maxBytes]
	for len(cut) > 0 {
		r, size := utf8.DecodeLastRuneInString(cut)
		if r != utf8.RuneError || size != 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}

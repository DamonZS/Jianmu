package memory

import (
	"strings"
	"unicode/utf8"
)

func PanguContext(query string, scopes []string, existing string) string {
	if len(scopes) == 0 || strings.TrimSpace(query) == "" {
		return ""
	}
	store, err := view()
	if err != nil || len(store.Memories) == 0 {
		return ""
	}
	base := search(store.Memories, Query{Scopes: scopes, Limit: 8})
	relevant := search(store.Memories, Query{Text: query, Scopes: scopes, Limit: 8})
	known := norm(existing)
	seen := make(map[string]bool)
	var lines []string
	remaining := 2400
	add := func(hit Hit) {
		key := norm(hit.Text)
		line := "- " + oneLine(hit.Text)
		size := utf8.RuneCountInString(line) + 1
		if size > remaining || seen[key] || strings.Contains(known, key) {
			return
		}
		seen[key] = true
		remaining -= size
		lines = append(lines, line)
	}
	for _, hit := range base {
		if hit.Pinned {
			add(hit)
		}
	}
	for _, hit := range relevant {
		add(hit)
	}
	for _, hit := range base {
		if hit.Kind == Profile || hit.Kind == Preference || hit.Kind == Rule {
			add(hit)
		}
	}
	return strings.Join(lines, "\n")
}

type RecallHit struct {
	Bank       string `json:"bank"`
	ID         string `json:"id"`
	Text       string `json:"text"`
	Type       string `json:"type"`
	DocumentID string `json:"documentId"`
}

func AdditionalTexts(local []Hit, recalled []RecallHit) []RecallHit {
	seen := make(map[string]bool)
	for _, hit := range local {
		seen[norm(hit.Text)] = true
	}
	var out []RecallHit
	for _, hit := range recalled {
		key := norm(hit.Text)
		if key != "" && !seen[key] {
			hit.Text = oneLine(hit.Text)
			out = append(out, hit)
			seen[key] = true
		}
	}
	return out
}

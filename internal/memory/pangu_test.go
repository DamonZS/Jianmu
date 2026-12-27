package memory

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPanguContextBudget(t *testing.T) {
	fresh(t)
	pinned := save(t, "Check the release calendar", Fact, Global)
	on := true
	if _, err := Edit(pinned.ID, Input{Pinned: &on}, true); err != nil {
		t.Fatal(err)
	}
	save(t, "Check the release calendar.", Rule, "agent:codex")
	for _, word := range []string{"甲", "乙", "丙"} {
		save(t, "说明"+strings.Repeat(word, 1100), Fact, Global)
	}
	scopes := []string{Global, "agent:codex"}
	if PanguContext("说明", nil, "") != "" || PanguContext("", scopes, "") != "" {
		t.Fatal("context added without a local scope or user text")
	}
	got := PanguContext("说明", scopes, "")
	if !strings.HasPrefix(got, "- "+pinned.Text) || strings.Count(got, pinned.Text) != 1 || strings.Count(got, "说明") != 2 || utf8.RuneCountInString(got) > 2400 {
		t.Fatalf("unexpected context: %d runes, %d lines", utf8.RuneCountInString(got), strings.Count(got, "\n")+1)
	}
	all, _, err := All()
	if err != nil || len(all) != 5 {
		t.Fatalf("store changed: %d memories, %v", len(all), err)
	}
	for _, item := range all {
		if item.Uses != 0 {
			t.Fatalf("automatic recall counted as an agent search: %s", item.ID)
		}
	}
}

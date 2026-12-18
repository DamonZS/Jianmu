package gui

import (
	"encoding/base64"
	"testing"
)

func TestTopoDeepLinks(t *testing.T) {
	id := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for link, want := range map[string]string{
		"jianmu://toporeduce/import?request=" + id:            id,
		"jianmu://toporeduce/open?page=logs":                  "logs",
		"jianmu://toporeduce/open?page=logout":                "",
		"jianmu://toporeduce/open?page=https://other.invalid": "",
		"jianmu://toporeduce/import?request=short":            "",
		"jianmu://import?request=" + id:                       "",
		"https://toporeduce/import?request=" + id:             "",
	} {
		_, got, ok := topoLink(link)
		if ok != (want != "") || ok && got != want {
			t.Errorf("%s: got %q, accepted %v", link, got, ok)
		}
	}
}

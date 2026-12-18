package gui

import (
	"encoding/base64"
	"testing"

	"github.com/DamonZS/Jianmu/internal/provider"
)

func TestTopoImportProtocolHandoff(t *testing.T) {
	const request = "BCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmno-_0"
	link := ImportLink([]string{"jianmu://import?preset=toporeduce&request=" + request})
	action, value, ok := topoLink(link)
	if !ok || action != "import" || value != request {
		t.Fatal("desktop did not receive the original import request")
	}
	preset, err := provider.ParseImport(link)
	if err != nil || preset.Preset != "toporeduce" || preset.Key != "" {
		t.Fatalf("legacy import must open the keyless preset: %v", err)
	}
}

func TestTopoDeepLinks(t *testing.T) {
	id := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for link, want := range map[string]string{
		"jianmu://toporeduce/import?request=" + id:            id,
		"jianmu://TOPOREDUCE/import/?request=" + id:           id,
		"jianmu://import?preset=toporeduce&request=" + id:     id,
		"jianmu://import?preset=toporeduce":                   "",
		"jianmu://import?preset=other&request=" + id:          "",
		"jianmu://import?preset=toporeduce&request=short":     "",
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

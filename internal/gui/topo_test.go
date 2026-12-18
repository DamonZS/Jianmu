package gui

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/provider"
)

func TestTopoKeyProtocolSurvivesEditorSave(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p := provider.Provider{ID: "imported", Name: "Imported", Preset: "toporeduce", TopoGrant: "fixture-grant", TopoUser: 7, TopoToken: 9,
		Chat: "https://api.toporeduce.cn/v1", ListOff: true, Models: []string{"fixture"}, TopoAPIs: map[string][]provider.Protocol{"fixture": {provider.Chat}}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) string {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), p.TopoGrant) {
			t.Fatalf("%s: unexpected status %d or exposed grant", path, response.Code)
		}
		return response.Body.String()
	}
	result := post("/api/keys/protocol", `{"id":"imported","ref":"topo","protocol":"anthropic"}`)
	if !strings.Contains(result, `"protocol":"anthropic"`) {
		t.Fatal("missing key protocol in editor state")
	}
	post("/api/provider/save", `{"id":"imported","from":"imported","name":"Renamed","preset":"toporeduce","chat":"https://api.toporeduce.cn/v1","models":["fixture"]}`)
	saved, err := provider.Find(p.ID)
	if err != nil || saved.Native("fixture") != provider.Anthropic || saved.Key != "" || saved.Name != "Renamed" {
		t.Fatal("saving the provider lost its protocol or exposed the key", err)
	}
}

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

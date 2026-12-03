package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/DamonZS/Jianmu/internal/agentenv"
	"github.com/DamonZS/Jianmu/internal/library"
)

func TestLibraryProjectPluginAPI(t *testing.T) {
	home := t.TempDir()
	for key, value := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "APPDATA": "", "LOCALAPPDATA": "", "PATH": ""} {
		t.Setenv(key, value)
	}
	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	dir := t.TempDir()
	if _, err := library.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	manifest := filepath.Join(source, ".claude-plugin")
	if err := os.MkdirAll(manifest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifest, "plugin.json"), []byte(`{"name":"project-kit","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(source, "skills", "project-check")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: project-check\ndescription: Check the project\n---\nRun checks.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := library.InstallPlugins(source, nil, []string{}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	post := func(name string, agents []string, status int) library.View {
		t.Helper()
		body, err := json.Marshal(map[string]any{"dir": dir, "name": name, "agents": agents})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/library/projects/plugin", bytes.NewReader(body)))
		if response.Code != status {
			t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
		}
		var view library.View
		if status == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return view
	}
	view := post("project-kit", []string{"claude", "codex"}, http.StatusOK)
	if len(view.Projects) != 1 || len(view.Projects[0].Plugins["project-kit"]) != 2 {
		t.Fatalf("installed plugin missing in response: %+v", view.Projects)
	}
	post("missing", []string{"claude"}, http.StatusBadRequest)
	post("project-kit", []string{"unsupported"}, http.StatusBadRequest)
	view = post("project-kit", []string{}, http.StatusOK)
	if len(view.Projects[0].Plugins) != 0 {
		t.Fatalf("plugin remains: %+v", view.Projects[0].Plugins)
	}
}

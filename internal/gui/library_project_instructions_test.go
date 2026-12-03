package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/agentenv"
	"github.com/DamonZS/Jianmu/internal/library"
)

func TestLibraryProjectInstructionsAPI(t *testing.T) {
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
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	post := func(input map[string]any, status int) *httptest.ResponseRecorder {
		t.Helper()
		input["dir"] = dir
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/library/projects/instructions", bytes.NewReader(body))
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
		}
		return response
	}
	post(map[string]any{"instr": "One.", "agents": []string{"claude", "codex"}}, http.StatusOK)
	response := post(map[string]any{"instr": "Two."}, http.StatusOK)
	var view library.View
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Projects) != 1 || view.Projects[0].Instr != "Two." || len(view.Projects[0].InstrAgents) != 2 || len(view.Projects[0].InstrFiles) != 2 {
		t.Fatalf("project response: %+v", view.Projects)
	}
	post(map[string]any{"agents": []string{"codex"}}, http.StatusOK)
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("Claude file remains: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(body), "Two.") {
		t.Fatalf("omitted text lost: %q, %v", body, err)
	}
	post(map[string]any{"agents": []string{"unsupported"}}, http.StatusBadRequest)
	post(map[string]any{"agents": []string{}}, http.StatusOK)
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("empty agents did not remove instructions: %v", err)
	}
}

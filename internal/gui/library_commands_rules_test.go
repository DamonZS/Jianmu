package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryCommandsAndRulesAPI(t *testing.T) {
	home := t.TempDir()
	for key, value := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "APPDATA": "", "LOCALAPPDATA": "", "PATH": ""} {
		t.Setenv(key, value)
	}
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	for _, item := range []struct {
		kind, payload string
	}{
		{"commands", `"command":{"name":"review","description":"Review changes","prompt":"Review $ARGUMENTS","agents":[]}`},
		{"rules", `"rule":{"name":"testing","body":"Run tests.","paths":["*.go"],"agents":[]}`},
	} {
		t.Run(item.kind, func(t *testing.T) {
			post := func(action, body string) map[string]json.RawMessage {
				t.Helper()
				request := httptest.NewRequest(http.MethodPost, "/api/library/"+item.kind+"/"+action, strings.NewReader(body))
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, request)
				if response.Code != http.StatusOK {
					t.Fatalf("%s: HTTP %d: %s", action, response.Code, response.Body.String())
				}
				var view map[string]json.RawMessage
				if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
					t.Fatal(err)
				}
				return view
			}
			view := post("save", "{"+item.payload+"}")
			var items []struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(view[item.kind], &items); err != nil || len(items) != 1 {
				t.Fatalf("saved items: %s, %v", view[item.kind], err)
			}
			name, _ := json.Marshal(items[0].Name)
			post("agents", `{"name":`+string(name)+`,"agents":[]}`)
			view = post("remove", `{"name":`+string(name)+`}`)
			if err := json.Unmarshal(view[item.kind], &items); err != nil || len(items) != 0 {
				t.Fatalf("removed items: %s, %v", view[item.kind], err)
			}
		})
	}
}

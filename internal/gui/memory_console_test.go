package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/memory"
)

func TestPanguConsoleAccess(t *testing.T) {
	mux := http.NewServeMux()
	memoryRoutes(mux)
	for _, path := range []string{"console", "curate"} {
		for _, source := range []struct{ ip, host, forwarded string }{
			{"192.0.2.1:9999", "localhost:3425", ""},
			{"127.0.0.1:9999", "example.org:8888", ""},
			{"127.0.0.1:9999", "localhost:8888", "192.0.2.1"},
		} {
			req := httptest.NewRequest("POST", "/api/memory/"+path, strings.NewReader(`{}`))
			req.Host, req.RemoteAddr = source.host, source.ip
			req.Header.Set("X-Forwarded-For", source.forwarded)
			out := httptest.NewRecorder()
			mux.ServeHTTP(out, req)
			if out.Code != http.StatusForbidden {
				t.Fatalf("%s allowed %v: %d", path, source, out.Code)
			}
		}
	}
	for _, handler := range []http.Handler{mux, ownWindow(mux)} {
		out := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://localhost:4567/api/memory/console", strings.NewReader(`{"start":true}`))
		req.RemoteAddr = "127.0.0.1:1234"
		handler.ServeHTTP(out, req)
		if out.Code != 200 || gjson.GetBytes(out.Body.Bytes(), "state").String() != "unavailable" || gjson.GetBytes(out.Body.Bytes(), "url").Exists() {
			t.Fatalf("without a managed service: %d %s", out.Code, out.Body)
		}
	}
}

func TestPanguConsoleBanks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project := memory.ProjectOf(t.TempDir())
	if err := memory.NoteProject(project); err != nil {
		t.Fatal(err)
	}
	bank := gateway.ProjectBank(project.Key)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.URL.Path != "/v1/default/banks" || req.URL.Query().Get("q") != "jianmu::" {
			t.Errorf("unexpected bank request: %s %s", req.Method, req.URL)
		}
		fmt.Fprintf(writer, `{"banks":[{"bank_id":"jianmu::%s","fact_count":8,"display_alias":"Demo"},{"bank_id":"jianmu::shared-123"},{"bank_id":"other::personal"},{"bank_id":"jianmu::personal"}]}`, bank)
	}))
	defer server.Close()
	banks := consoleBanks(t.Context(), server.URL)
	if len(banks) != 2 || banks[0].Scope != memory.ScopeOf(project) || banks[0].ID != bank || banks[0].Count != 8 || banks[0].Name != "Demo" || banks[1].Scope != memory.Global {
		t.Fatalf("wrong scopes: %+v", banks)
	}
}

func TestPanguCorrection(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	for _, invalid := range []memoryCorrection{
		{Bank: "shared-123", ID: id, Text: "test"}, {Bank: "project-../other", ID: id, Text: "test"},
		{Bank: "personal", ID: "../", Text: "test"}, {Bank: "personal", ID: id, State: "delete"},
		{Bank: "personal", ID: id, Text: "  "}, {Bank: "personal", ID: id, Text: "test", State: "valid"},
	} {
		if _, err := invalid.input(); err == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
	for _, test := range []struct{ text, state, want string }{
		{" Fix text ", "", `{"text":"Fix text"}`}, {"", "invalidated", `{"state":"invalidated"}`}, {"", "valid", `{"state":"valid"}`},
	} {
		input, err := (memoryCorrection{Bank: "personal", ID: id, Text: test.text, State: test.state}).input()
		if err != nil || input.Bank != "personal" || input.Name != id || !json.Valid(input.Arguments) || string(input.Arguments) != test.want {
			t.Fatalf("correction: %+v %v", input, err)
		}
	}
}

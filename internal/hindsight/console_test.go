package hindsight

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestConsoleDocumentEmbeddingMode(t *testing.T) {
	t.Setenv("HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER", "text")
	t.Setenv("HINDSIGHT_API_KB_EMBEDDINGS_BASE_URL", "https://example.invalid/")
	env := environment(t.TempDir(), "uvx")
	if !slices.Contains(env, "HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER=text") || slices.Contains(env, "HINDSIGHT_API_KB_EMBEDDINGS_BASE_URL=https://example.invalid/") {
		t.Fatal("only local text embeddings should pass through")
	}
	t.Setenv("HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER", "openai")
	if slices.Contains(environment(t.TempDir(), "uvx"), "HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER=openai") {
		t.Fatal("inherited an external embedding provider")
	}
}

func TestConsoleNeedsManagedDataplane(t *testing.T) {
	for _, test := range []struct {
		status, endpoint string
		ready            bool
	}{
		{"connected", APIURL(), true},
		{"disconnected", APIURL(), false},
		{"connected", "http://localhost:8888", false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			if req.URL.Path != "/api/health" || req.Method != "GET" {
				t.Errorf("unexpected request: %s %s", req.Method, req.URL)
			}
			fmt.Fprintf(writer, `{"status":"ok","dataplane":{"status":%q,"url":%q}}`, test.status, test.endpoint)
		}))
		got := consoleReady(t.Context(), server.URL)
		server.Close()
		if got != test.ready {
			t.Errorf("%s with %s: ready=%t", test.status, test.endpoint, got)
		}
	}
}

func TestConsoleStopsWithService(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client := &Client{console: controlPlane{ctx: ctx}}
	if got := client.Console(false); got.URL != "" || got.State == "starting" {
		t.Fatalf("polling launched the console: %+v", got)
	}
	cancel()
	if got := client.Console(true); got.State != "off" || got.URL != "" {
		t.Fatalf("console launched after shutdown: %+v", got)
	}
}

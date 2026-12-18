package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestKeyForAProtocolWithNoURLIsSaid(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
			`data: [DONE]`))
	}))
	defer srv.Close()
	body := `{"model":"relay/gpt-5.5","stream":false,"input":"hi"}`
	for _, c := range []struct {
		name  string
		keys  []provider.KeyAccount // after the first, k-resp set to Responses
		noURL provider.Protocol
		want  string
	}{
		{"no matching endpoint", nil, provider.Responses, ""},
		{"a key for Any beside it", []provider.KeyAccount{{Key: "k-any"}}, "", "/v1/chat/completions k-any"},
	} {
		p := provider.Provider{ID: "relay", Name: "Relay", Preset: "relay", Chat: srv.URL + "/v1", Models: []string{"gpt-5.5"},
			Key: "k-resp", KeyProtocol: provider.Responses, Keys: c.keys}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		s := New()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
		mu.Lock()
		got := seen
		seen = nil
		mu.Unlock()
		if c.want == "" {
			if rec.Code < 400 || len(got) != 0 {
				t.Fatalf("missing endpoint: %d, upstream saw %v", rec.Code, got)
			}
		} else if rec.Code != 200 || len(got) != 1 || got[0] != c.want {
			t.Fatalf("%s: %d %s, upstream saw %v", c.name, rec.Code, rec.Body.String(), got)
		}
		routes := s.Trace(context.Background(), 0, 0).Routes
		if len(routes) != 1 || len(routes[0].Order) != 1 {
			t.Fatalf("%s: routes %+v", c.name, routes)
		}
		if w := routes[0].Order[0]; w.NoURL != c.noURL {
			t.Fatalf("%s: noURL = %q, want %q (%+v)", c.name, w.NoURL, c.noURL, w)
		}
	}
}

package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/provider"
)

func TestKeyFallbackSwitchesProtocolURLAndAuth(t *testing.T) {
	type hit struct {
		path, bearer, apiKey string
	}
	for _, c := range []struct {
		name   string
		next   provider.KeyAccount
		path   string
		bearer string
		apiKey string
		want   string
	}{
		{"chat to responses", provider.KeyAccount{Key: "k-resp", Protocol: provider.Responses}, "/v1/responses", "k-resp", "", "fallback ok"},
		{"chat to anthropic", provider.KeyAccount{Key: "k-ant", Protocol: provider.Anthropic}, "/v1/messages", "", "k-ant", "from b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			var got []hit
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				got = append(got, hit{
					path:   r.URL.Path,
					bearer: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "),
					apiKey: r.Header.Get("x-api-key"),
				})
				if r.Header.Get("Authorization") == "Bearer k-chat" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusTooManyRequests)
					io.WriteString(w, `{"error":{"message":"first key limited"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if r.URL.Path == "/v1/messages" {
					io.WriteString(w, anthropicAnswer)
					return
				}
				io.WriteString(w, sse(
					`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r1","model":"m","usage":{"input_tokens":0,"output_tokens":0}}}`,
					`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"fallback ok"}`,
					`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","model":"m","status":"completed","usage":{"input_tokens":4,"output_tokens":2}}}`,
				))
			}))
			t.Cleanup(up.Close)
			p := provider.Provider{ID: "relay", Name: "Relay", Models: []string{"m"},
				Chat: up.URL + "/v1", BaseAPI: "chat",
				Key: "k-chat", KeyProtocol: provider.Chat, Keys: []provider.KeyAccount{c.next},
				Routing: provider.Ordered, AuthHeader: provider.AuthXAPIKey}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(
				`{"model":"relay/m","messages":[{"role":"user","content":"hi"}]}`))
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("reply: %d %s", rec.Code, rec.Body)
			}
			want := []hit{
				{path: "/v1/chat/completions", bearer: "k-chat"},
				{path: c.path, bearer: c.bearer, apiKey: c.apiKey},
			}
			if !slices.Equal(got, want) {
				t.Fatalf("upstream saw %+v, want %+v", got, want)
			}
		})
	}
}

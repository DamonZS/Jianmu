package agent

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestCursorLocalRoutesByAgent(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("JIANMU_ADDR", "")
	for _, id := range []string{"default-upstream", "cursor-upstream"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"test-completion","object":"chat.completion","model":"test-model","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, id)
		}))
		t.Cleanup(upstream.Close)
		if err := provider.Save(provider.Provider{ID: id, Chat: upstream.URL + "/v1", Key: "fixture-key", Models: []string{"test-model"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "cursor-route",
		Routing: provider.Ordered,
		Members: []string{"default-upstream/test-model", "cursor-upstream/test-model"},
		Rules:   []provider.Rule{{Agents: []string{CursorLocalID}, Use: "cursor-upstream/test-model"}},
	}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(gateway.New().Front())
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 10 * time.Second
	for _, check := range []struct{ key, ua, want string }{
		{gateway.Token, "other", "default-upstream"},
		{gateway.Token, "Cursor-CLI/3.34.23", "cursor-upstream"},
		{cursorLocalEnv(server.URL)["CURSOR_LOCAL_AGENT_API_KEY"], "other", "cursor-upstream"},
	} {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(
			`{"model":"group/cursor-route","messages":[{"role":"user","content":"hi"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+check.key)
		req.Header.Set("User-Agent", check.ua)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"`+check.want+`"`) {
			t.Errorf("%s: want reply from %s, got HTTP %d: %s", check.ua, check.want, res.StatusCode, body)
		}
	}
}

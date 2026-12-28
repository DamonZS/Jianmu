package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/catalog"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/usage"
)

func memoryUsageMux(t *testing.T) *http.ServeMux {
	t.Helper()
	sandboxHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"anthropic":{"id":"anthropic","models":{"sol":{"id":"sol","cost":{"input":2,"output":8,"cache_read":0.5,"cache_write":2.5}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://relay.example/v1", Catalog: "vendor"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	memoryRoutes(mux)
	return mux
}

func getMemoryUsage(t *testing.T, mux *http.ServeMux, target string) memoryUsage {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
	}
	var out memoryUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v: %s", target, err, rec.Body)
	}
	return out
}

func TestMemoryUsageToday(t *testing.T) {
	mux := memoryUsageMux(t)
	now := holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	start := usage.Today.Since(now)
	at := func(hours int) time.Time { return start.Add(time.Duration(hours) * time.Hour) }
	for _, r := range []usage.Record{
		{Time: at(2), Agent: "hindsight", Provider: "relay", Model: "sol", Input: 2000, Output: 500, CacheRead: 4000, CacheWrite: 1000, Status: 200,
			Session: "secret-session", ProviderKeyName: "secret-provider-key", CallerKeyName: "secret-caller-key"},
		{Time: at(3), Agent: "hindsight", Provider: "relay", Model: "sol", Kind: "reflect", Input: 1000, Output: 100, CacheRead: 200, Status: 200},
		{Time: at(4), Agent: "memory", Provider: "relay", Model: "sol", Input: 500, Output: 50, Status: 200},
		{Time: at(5), Agent: "memory", Provider: "relay", Model: "unlisted-memory-model", Kind: "reflect", Input: 300, Output: 30, Status: 200, CacheUnknown: true},
		{Time: at(6), Agent: "codex", Provider: "relay", Model: "sol", Kind: "memory_consolidation", Input: 9999, Output: 999, Status: 200},
		{Time: at(6), Agent: "codex", Provider: "relay", Model: "sol", ProviderKeyName: "hindsight", CallerKeyName: "memory", Input: 777, Output: 77, Status: 200},
		{Time: at(6), Agent: "hindsight-other", Provider: "relay", Model: "sol", Input: 1234, Output: 123, Status: 200},
		{Time: at(6), Agent: "hindsight", Provider: "relay", Model: "sol", Status: 429, Rejected: true},
		{Time: start.Add(-time.Minute), Agent: "hindsight", Provider: "relay", Model: "sol", Input: 1234, Output: 123, Status: 200},
	} {
		usage.Append(r)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/memory/hindsight?usage=today", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("usage=today: %d %s", rec.Code, rec.Body)
	}
	for _, secret := range []string{"secret-session", "secret-provider-key", "secret-caller-key"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("usage response leaked %q: %s", secret, rec.Body)
		}
	}
	got := getMemoryUsage(t, mux, "/api/memory/hindsight?usage=today")
	if got.CacheUnknown != 300 || got.CacheUnknownCalls != 1 {
		t.Fatalf("calls with unreported cache counted as misses: %+v", got)
	}
	if got.Calls != 4 || got.Input != 3800 || got.Output != 680 || got.CacheRead != 4200 || got.CacheWrite != 1000 || got.Unpriced != 1 {
		t.Fatalf("totals: %+v", got)
	}
	if want := (2000*2 + 500*8 + 4000*0.5 + 1000*2.5 + 1000*2 + 100*8 + 200*0.5 + 500*2 + 50*8) / 1e6; math.Abs(got.Cost-want) > 1e-12 {
		t.Fatalf("cost %v, want %v", got.Cost, want)
	}
	if len(got.Rows) != 4 {
		t.Fatalf("rows: %+v", got.Rows)
	}
	want := []struct {
		agent, model, kind                    string
		calls, in, out, read, write, unpriced int
		cost                                  float64
	}{
		{"hindsight", "sol", "", 1, 2000, 500, 4000, 1000, 0, 0.0125},
		{"hindsight", "sol", "reflect", 1, 1000, 100, 200, 0, 0, 0.0029},
		{"memory", "sol", "", 1, 500, 50, 0, 0, 0, 0.0014},
		{"memory", "unlisted-memory-model", "reflect", 1, 300, 30, 0, 0, 1, 0},
	}
	for i, w := range want {
		r := got.Rows[i]
		if r.Agent != w.agent || r.Model != w.model || r.Kind != w.kind || r.Calls != w.calls || r.Input != w.in || r.Output != w.out ||
			r.CacheRead != w.read || r.CacheWrite != w.write || r.Unpriced != w.unpriced || math.Abs(r.Cost-w.cost) > 1e-12 {
			t.Fatalf("row %d = %+v, want %+v", i, r, w)
		}
	}
	view := httptest.NewRecorder()
	mux.ServeHTTP(view, httptest.NewRequest("GET", "/api/memory/hindsight", nil))
	if view.Code != http.StatusOK || !strings.Contains(view.Body.String(), `"state"`) {
		t.Fatalf("default GET changed: %d %s", view.Code, view.Body)
	}
}

func TestMemoryUsageEmpty(t *testing.T) {
	mux := memoryUsageMux(t)
	holdUsageClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/memory/hindsight?usage=today", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rows":[]`) || !strings.Contains(rec.Body.String(), `"calls":0`) {
		t.Fatalf("empty usage: %d %s", rec.Code, rec.Body)
	}
}

func TestMemoryUsageOnlyOnDemand(t *testing.T) {
	mux := memoryUsageMux(t)
	old := usage.Clock
	usage.Clock = func() time.Time {
		t.Fatal("default GET read the usage clock")
		return time.Time{}
	}
	t.Cleanup(func() { usage.Clock = old })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/memory/hindsight", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("default GET: %d %s", rec.Code, rec.Body)
	}
}

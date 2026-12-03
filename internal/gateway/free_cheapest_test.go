package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/settings"
)

func TestGroupSpendsFreeThenCheapest(t *testing.T) {
	fresh(t)
	old := allowances
	t.Cleanup(func() { allowances = old })
	now := time.Now()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	window := func(used float64, resets time.Duration) provider.Allowance {
		return provider.Allowance{{Name: "Credits", Used: used, Resets: now.Add(resets), Span: 30 * 24 * time.Hour}}
	}
	share["free-late"] = window(30, 72*time.Hour)
	share["free-soon"] = provider.Allowance{{Name: "Credits", Used: 20, RunsOut: now.Add(26 * time.Hour)}}
	share["late"] = window(10, 480*time.Hour)
	share["soon"] = window(10, 120*time.Hour)
	share["dear"] = window(10, 2*time.Hour)
	price := func(value float64) *float64 { return &value }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"plan-a/m": {Input: price(1), Output: price(2), CacheRead: price(0.1), CacheWrite: price(0)},
		"plan-b/m": {Input: price(1), Output: price(2), CacheRead: price(0.1), CacheWrite: price(0)},
		"plan-c/m": {Input: price(5), Output: price(10), CacheRead: price(0.5), CacheWrite: price(0)},
		"relay/m":  {Input: price(0.5), Output: price(1), CacheRead: price(0.05), CacheWrite: price(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	account := func(agent, user, plan string) candidate {
		return candidate{p: provider.Provider{ID: agent, Account: &provider.Account{Agent: agent, User: user, Plan: plan}}, model: "m", rest: agent + "#" + user}
	}
	order := func(routing string) (string, []candidate, weighing) {
		group := provider.Provider{ID: provider.GroupPrefix + "mix", Routing: routing}
		candidates := []candidate{
			account("plan-c", "dear", "Pro"), account("plan-a", "late", "Pro"), account("workbuddy", "free-late", "Free plan"),
			{p: provider.Provider{ID: "relay", Key: "test-key"}, model: "m", rest: "relay#k"},
			account("plan-b", "soon", "Pro"), account("minimax-code", "free-soon", "Free"),
		}
		ordered, weights := weigh(group, candidates, "m", provider.Chat)
		var names []string
		for _, member := range ordered {
			name := member.p.ID
			if member.p.Account != nil {
				name = member.p.Account.User
			}
			names = append(names, name)
		}
		return strings.Join(names, ","), ordered, weights
	}
	got, candidates, weights := order("free-cheap")
	if want := "free-soon,free-late,relay,soon,late,dear"; got != want {
		t.Fatalf("free, then cheapest: %s, want %s", got, want)
	}
	group := provider.Provider{ID: provider.GroupPrefix + "mix", Routing: "free-cheap"}
	row := weighed(candidates[3], group, weights, false, provider.Chat)
	if row.Free || row.Expires == nil || row.Price == nil {
		t.Errorf("paid tie-break row must tell price and expiry: %+v", row)
	}
	if got, _, _ := order(provider.FreeExpiring); !strings.HasPrefix(got, "free-soon,free-late,dear,") {
		t.Errorf("FreeExpiring must retain Smart's paid order: %s", got)
	}
	share["free-soon"] = window(100, 26*time.Hour)
	share["free-late"] = window(100, 24*time.Hour)
	if got, _, _ := order("free-cheap"); !strings.HasPrefix(got, "relay,soon,late,dear,") {
		t.Errorf("free quota spent, cheapest paid must lead: %s", got)
	}
}

func TestFreeCheapestGroupDispatch(t *testing.T) {
	fresh(t)
	var failFree atomic.Bool
	var answered atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		key := request.Header.Get("Authorization")
		if failFree.Load() && key == "Bearer test-free" {
			writer.Header().Set("Content-Type", "application/json")
			writer.Header().Set("Retry-After", "60")
			writer.WriteHeader(http.StatusTooManyRequests)
			_, _ = writer.Write([]byte(`{"error":{"message":"rate limited"}}`))
			return
		}
		answered.Store(key)
		streamed(writer, request)
	}))
	t.Cleanup(upstream.Close)
	price := func(value float64) *float64 { return &value }
	for _, id := range []string{"dear", "cheap", "free"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "test-" + id, Chat: upstream.URL + "/v1", Models: []string{"m"}, CountFree: id == "free"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"dear/m":  {Input: price(10), Output: price(10), CacheRead: price(1), CacheWrite: price(0)},
		"cheap/m": {Input: price(1), Output: price(1), CacheRead: price(0.1), CacheWrite: price(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	server := New()
	for _, members := range [][]string{{"dear/m", "cheap/m", "free/m"}, {"dear/m", "cheap/m"}} {
		if err := provider.SaveGroup(provider.Group{Name: "Free cheap dispatch", Members: members, Routing: "free-cheap"}); err != nil {
			t.Fatal(err)
		}
		status, body := postAs(t, server, "", `{"model":"group/free-cheap-dispatch","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
		if status != 200 {
			t.Fatalf("status %d: %s", status, body)
		}
		want := "cheap"
		if len(members) == 3 {
			want = "free"
		}
		if route := server.trace.routes[len(server.trace.routes)-1]; route.Order[0].Provider != want {
			t.Fatalf("dispatch should prefer %s: %+v", want, route.Order)
		}
		if got := answered.Load(); got != "Bearer test-"+want {
			t.Fatalf("upstream answered using %v, want %s", got, want)
		}
		if len(members) == 3 {
			failFree.Store(true)
			status, body = postAs(t, server, "", `{"model":"group/free-cheap-dispatch","stream":true,"messages":[{"role":"user","content":"fallback"}]}`)
			if status != 200 || answered.Load() != "Bearer test-cheap" {
				t.Fatalf("free rate limited must fall back to cheapest: status=%d answered=%v body=%s", status, answered.Load(), body)
			}
		}
	}
}

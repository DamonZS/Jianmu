package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DamonZS/Jianmu/internal/topo"
)

// topoFixture answers the model list and records what the signed request
// carried, without a device credential or the network.
func topoFixture(t *testing.T, body string) (headers *[]http.Header, grants *[]string) {
	t.Helper()
	var mu sync.Mutex
	hs, gs := []http.Header{}, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("%s %s, want GET /v1/models", r.Method, r.URL.Path)
		}
		mu.Lock()
		hs = append(hs, r.Header.Clone())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	oldURL, oldClient, oldSign := topoModelsURL, topoClient, topoSignRelay
	topoModelsURL = srv.URL + "/v1/models"
	topoClient = srv.Client()
	topoSignRelay = func(_ context.Context, req *http.Request, grantID string) error {
		mu.Lock()
		gs = append(gs, grantID)
		mu.Unlock()
		req.Header.Set("Authorization", "DPoP test")
		return nil
	}
	t.Cleanup(func() {
		srv.Close()
		topoModelsURL, topoClient, topoSignRelay = oldURL, oldClient, oldSign
	})
	return &hs, &gs
}

func TestImportTopoDiscoversModelsWithTheGrant(t *testing.T) {
	foldHome(t)
	headers, grants := topoFixture(t, `{"data":[{"id":"topo-large"},{"id":"topo-small"}]}`)
	id, err := ImportTopo(context.Background(), topo.Grant{ID: "grant-1", UserID: 7, TokenID: 9, Name: "Team"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "toporeduce-u7-t9" {
		t.Fatalf("id = %q", id)
	}
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if p.Preset != "toporeduce" || !p.IsTopo() || p.TopoGrant != "grant-1" || p.TopoUser != 7 || p.TopoToken != 9 {
		t.Fatalf("provider: %+v", p)
	}
	if p.Key != "" || len(p.Keys) != 0 {
		t.Fatalf("a topo provider keeps no raw key: %+v", p)
	}
	if !slices.Equal(p.Models, []string{"topo-large", "topo-small"}) {
		t.Fatalf("models = %v", p.Models)
	}
	if !p.ListOff {
		t.Fatal("the raw model-list fetch should be off; ImportTopo asks it with the grant")
	}
	for _, ep := range []string{p.Chat, p.Responses, p.Anthropic, p.Gemini} {
		if !strings.HasPrefix(ep, "https://api.toporeduce.cn") {
			t.Fatalf("endpoint %q", ep)
		}
	}
	if !slices.Contains(AutoGroupSkip(), id) {
		t.Fatalf("new topo provider isn't kept out of found groups: %v", AutoGroupSkip())
	}
	if len(*grants) != 1 || (*grants)[0] != "grant-1" {
		t.Fatalf("signed with %v", *grants)
	}
	if h := (*headers)[0]; h.Get("Authorization") != "DPoP test" || h.Get("x-api-key") != "" || h.Get("api-key") != "" {
		t.Fatalf("model list headers: %v", h)
	}

	// The window's editor carries none of the grant fields: a save from it
	// keeps them, and the topo-only list fetch stays off.
	edited := *p
	edited.Name = "Mine"
	edited.TopoGrant, edited.TopoUser, edited.TopoToken, edited.TopoModels = "", 0, 0, nil
	edited.ListOff = false
	if err := Save(edited); err != nil {
		t.Fatal(err)
	}
	p, _ = Find(id)
	if p.TopoGrant != "grant-1" || p.TopoUser != 7 || p.TopoToken != 9 || !p.ListOff ||
		!slices.Equal(p.TopoModels, []string{"topo-large", "topo-small"}) {
		t.Fatalf("a window save lost the grant: %+v", p)
	}
}

func TestImportTopoUpdatesInPlaceAndKeepsPicks(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{"data":[{"id":"a"},{"id":"b"}]}`)
	id, err := ImportTopo(context.Background(), topo.Grant{ID: "g1", UserID: 8, TokenID: 1})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := Find(id)
	p.Name, p.Routing, p.Off = "Mine", "rotate", true
	p.Models = []string{"a"} // the user narrowed the picks
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	again, err := ImportTopo(context.Background(), topo.Grant{ID: "g2", UserID: 8, TokenID: 1, Name: "Renewed"})
	if err != nil {
		t.Fatal(err)
	}
	if again != id {
		t.Fatalf("re-import made %q, want %q", again, id)
	}
	p, _ = Find(id)
	if p.Name != "Mine" || p.Routing != "rotate" || !p.Off {
		t.Fatalf("custom settings were overwritten: %+v", p)
	}
	if p.TopoGrant != "g2" {
		t.Fatalf("grant = %q, want g2", p.TopoGrant)
	}
	if !slices.Equal(p.Models, []string{"a"}) {
		t.Fatalf("the user's picks changed: %v", p.Models)
	}
	var n int
	for _, q := range All() {
		if q.TopoUser == 8 && q.TopoToken == 1 {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d providers for one token", n)
	}
}

func TestImportTopoRefreshesUntouchedPicks(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{"data":[{"id":"a"},{"id":"b"}]}`)
	id, err := ImportTopo(context.Background(), topo.Grant{ID: "g1", UserID: 9, TokenID: 1})
	if err != nil {
		t.Fatal(err)
	}
	topoFixture(t, `{"models":[{"id":"a"},{"id":"c"},{"id":"c"}]}`)
	if _, err := ImportTopo(context.Background(), topo.Grant{ID: "g2", UserID: 9, TokenID: 1}); err != nil {
		t.Fatal(err)
	}
	p, _ := Find(id)
	if !slices.Equal(p.Models, []string{"a", "c"}) {
		t.Fatalf("models = %v", p.Models)
	}
}

func TestImportTopoIsDistinctPerToken(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{"data":[{"id":"m"}]}`)
	one, err := ImportTopo(context.Background(), topo.Grant{ID: "g1", UserID: 3, TokenID: 1})
	if err != nil {
		t.Fatal(err)
	}
	two, err := ImportTopo(context.Background(), topo.Grant{ID: "g2", UserID: 3, TokenID: 2})
	if err != nil {
		t.Fatal(err)
	}
	if one == two || one != "toporeduce-u3-t1" || two != "toporeduce-u3-t2" {
		t.Fatalf("ids: %q %q", one, two)
	}
}

func TestImportTopoLeavesManualPresetAlone(t *testing.T) {
	foldHome(t)
	if err := Save(Provider{ID: "manual", Name: "Manual", Preset: "toporeduce", Key: "k",
		Chat: "https://relay.example/v1", Anthropic: "https://relay.example"}); err != nil {
		t.Fatal(err)
	}
	topoFixture(t, `{"data":[{"id":"m"}]}`)
	if _, err := ImportTopo(context.Background(), topo.Grant{ID: "g", UserID: 6, TokenID: 1}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("manual")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://relay.example/v1" || p.Anthropic != "https://relay.example" {
		t.Fatalf("a manual preset's URLs changed: %+v", p)
	}
	if p.Responses != "" || p.Gemini != "" || p.TopoGrant != "" {
		t.Fatalf("a manual preset was made a topo provider: %+v", p)
	}
}

func TestTopoManualPresetKeepsOriginalAPIs(t *testing.T) {
	p, err := FromPreset("toporeduce")
	if err != nil {
		t.Fatal(err)
	}
	if p.Responses != "" || p.Gemini != "" || p.IsTopo() {
		t.Fatal("device-only settings applied to a manual preset")
	}
}

func TestImportTopoRefusesNoModels(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{}`)
	if _, err := ImportTopo(context.Background(), topo.Grant{ID: "g", UserID: 4, TokenID: 4}); err == nil {
		t.Fatal("imported a grant with no allowed models")
	}
}

func TestSignTopoOnlyOfficial(t *testing.T) {
	foldHome(t)
	var mu sync.Mutex
	var calls []string
	old := topoSignRelay
	topoSignRelay = func(_ context.Context, req *http.Request, grantID string) error {
		mu.Lock()
		calls = append(calls, grantID)
		mu.Unlock()
		req.Header.Set("Authorization", "DPoP proof")
		return nil
	}
	t.Cleanup(func() { topoSignRelay = old })

	p := Provider{Preset: "toporeduce", TopoGrant: "g", Key: "raw"}
	official := httptest.NewRequest(http.MethodPost, "https://api.toporeduce.cn/v1/chat/completions", nil)
	for _, h := range []string{"Authorization", "x-api-key", "api-key", "x-goog-api-key"} {
		official.Header.Set(h, "raw")
	}
	official.Header.Set("Content-Type", "application/json")
	if err := p.SignTopo(context.Background(), official); err != nil {
		t.Fatal(err)
	}
	if official.Header.Get("Authorization") != "DPoP proof" {
		t.Fatalf("authorization = %q", official.Header.Get("Authorization"))
	}
	for _, h := range []string{"x-api-key", "api-key", "x-goog-api-key"} {
		if official.Header.Get(h) != "" {
			t.Fatalf("%s survived: %v", h, official.Header)
		}
	}
	if official.Header.Get("Content-Type") != "application/json" {
		t.Fatal("an unrelated header was dropped")
	}
	mu.Lock()
	if len(calls) != 1 || calls[0] != "g" {
		mu.Unlock()
		t.Fatalf("signed with %v", calls)
	}
	mu.Unlock()

	elsewhere := httptest.NewRequest(http.MethodPost, "https://relay.example/v1/chat/completions", nil)
	for _, h := range []string{"Authorization", "x-api-key", "api-key", "x-goog-api-key"} {
		elsewhere.Header.Set(h, "raw")
	}
	if err := p.SignTopo(context.Background(), elsewhere); err == nil {
		t.Fatal("signed a request to a non-official origin")
	}
	for _, h := range []string{"Authorization", "x-api-key", "api-key", "x-goog-api-key"} {
		if elsewhere.Header.Get(h) != "" {
			t.Fatalf("%s went to a non-official origin: %v", h, elsewhere.Header)
		}
	}
	mu.Lock()
	if len(calls) != 1 {
		mu.Unlock()
		t.Fatalf("signed an unofficial request: %v", calls)
	}
	mu.Unlock()
}

func TestTopoNameSpaces(t *testing.T) {
	for in, want := range map[string]string{
		"":               "拓扑API",
		"  Team  ":       "拓扑API · Team",
		"\u3000团队\u3000": "拓扑API · 团队",
		"\u3000":         "拓扑API",
		"拓扑API":          "拓扑API",
		"Team\u3000Ops":  "拓扑API · Team\u3000Ops",
	} {
		if got := newTopoProvider(topo.Grant{Name: in}, []string{"m"}).Name; got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestImportTopoConcurrentImports(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{"data":[{"id":"m"}]}`)
	const n = 6
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = ImportTopo(context.Background(), topo.Grant{ID: "g", UserID: 50, TokenID: i + 1})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	f, err := read()
	if err != nil {
		t.Fatal(err)
	}
	var got int
	for _, p := range f.Providers {
		if p.TopoUser == 50 {
			got++
		}
	}
	if got != n {
		t.Fatalf("%d providers, want %d: one import's write was lost", got, n)
	}
}

func TestImportTopoConcurrentSameToken(t *testing.T) {
	foldHome(t)
	topoFixture(t, `{"data":[{"id":"m"}]}`)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = ImportTopo(context.Background(), topo.Grant{ID: "g", UserID: 51, TokenID: 1, Name: "n"})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	var got int
	for _, p := range All() {
		if p.TopoUser == 51 && p.TopoToken == 1 {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("%d providers for one token", got)
	}
}

func TestTopoProviderSignKeepsItsKeyOffTheRequest(t *testing.T) {
	foldHome(t)
	p := Provider{Preset: "toporeduce", TopoGrant: "g", Key: "raw", Chat: "https://api.toporeduce.cn/v1"}
	req := httptest.NewRequest(http.MethodPost, "https://api.toporeduce.cn/v1/chat/completions", nil)
	if err := p.Sign(context.Background(), req, Chat, nil); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("Authorization") != "" || req.Header.Get("x-api-key") != "" || req.Header.Get("api-key") != "" {
		t.Fatalf("raw key went on: %v", req.Header)
	}
}

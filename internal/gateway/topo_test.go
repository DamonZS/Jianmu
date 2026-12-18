package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DamonZS/Jianmu/internal/provider"
)

func TestForwardOnceSignsTopoForEveryProtocol(t *testing.T) {
	fresh(t)
	type heard struct {
		method string
		path   string
		header http.Header
	}
	var mu sync.Mutex
	var seen []heard
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, heard{r.Method, r.URL.Path, r.Header.Clone()})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	}))
	defer up.Close()
	to, _ := url.Parse(up.URL)

	old := signTopo
	var signed []string
	signTopo = func(_ context.Context, p provider.Provider, req *http.Request) error {
		if !p.IsTopo() {
			return nil
		}
		signed = append(signed, p.ID)
		req.Header.Set("Authorization", "DPoP fixture")
		req.Header.Set("DPoP", "proof")
		return nil
	}
	defer func() { signTopo = old }()

	tests := []struct {
		proto provider.Protocol
		path  string
		body  string
	}{
		{provider.Chat, "/chat/completions", `{"model":"m","messages":[]}`},
		{provider.Responses, "/responses", `{"model":"m","input":[]}`},
		{provider.Anthropic, "/v1/messages", `{"model":"m","max_tokens":1,"messages":[]}`},
		{provider.Gemini, "/models/m:generateContent", `{"contents":[]}`},
	}
	for _, tt := range tests {
		p := provider.Provider{
			ID:        "toporeduce-u7-t9",
			Name:      "Topo",
			Preset:    "toporeduce",
			TopoGrant: "g",
			Key:       "raw-key",
			Chat:      "https://api.toporeduce.cn/v1",
			Responses: "https://api.toporeduce.cn/v1",
			Anthropic: "https://api.toporeduce.cn",
			Gemini:    "https://api.toporeduce.cn/v1beta",
			Models:    []string{"m"},
		}
		s := New()
		s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
			return http.DefaultTransport.RoundTrip(r)
		})}
		res, err := s.forwardOnce(context.Background(), p, tt.proto, tt.path, []byte(tt.body), http.Header{})
		if err != nil {
			t.Fatalf("%s: %v", tt.proto, err)
		}
		res.Body.Close()
	}
	if !slices.Equal(signed, []string{"toporeduce-u7-t9", "toporeduce-u7-t9", "toporeduce-u7-t9", "toporeduce-u7-t9"}) {
		t.Fatalf("signed %v", signed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != len(tests) {
		t.Fatalf("%d requests, want %d", len(seen), len(tests))
	}
	for i, tt := range tests {
		h := seen[i]
		if h.method != http.MethodPost || !strings.HasSuffix(h.path, tt.path) {
			t.Errorf("%s: %s %s", tt.proto, h.method, h.path)
		}
		if h.header.Get("Authorization") != "DPoP fixture" || h.header.Get("DPoP") != "proof" {
			t.Errorf("%s: authorization %q, DPoP %q", tt.proto, h.header.Get("Authorization"), h.header.Get("DPoP"))
		}
		for _, name := range []string{"x-api-key", "api-key", "x-goog-api-key"} {
			if v := h.header.Get(name); v != "" {
				t.Errorf("%s: %s = %q, want none", tt.proto, name, v)
			}
		}
		if strings.Contains(h.header.Get("Authorization"), "raw-key") {
			t.Errorf("%s: the raw key went on", tt.proto)
		}
	}
}

func TestForwardOnceLeavesOtherProvidersUnsigned(t *testing.T) {
	fresh(t)
	var got http.Header
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer up.Close()
	to, _ := url.Parse(up.URL)

	old := signTopo
	signTopo = func(_ context.Context, p provider.Provider, req *http.Request) error {
		if p.IsTopo() {
			req.Header.Set("Authorization", "DPoP fixture")
		}
		return nil
	}
	defer func() { signTopo = old }()

	p := provider.Provider{ID: "plain", Key: "sk-plain", Chat: "https://api.toporeduce.cn/v1"}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	res, err := s.forwardOnce(context.Background(), p, provider.Chat, "/chat/completions", []byte(`{"model":"m","messages":[]}`), http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got.Get("Authorization") != "Bearer sk-plain" || got.Get("DPoP") != "" {
		t.Fatalf("plain provider: %v", got)
	}
}

func TestForwardOnceRefusesTopoOffOfficialOrigin(t *testing.T) {
	fresh(t)
	var hits int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer up.Close()
	to, _ := url.Parse(up.URL)

	old := signTopo
	signTopo = func(ctx context.Context, p provider.Provider, req *http.Request) error {
		return p.SignTopo(ctx, req)
	}
	defer func() { signTopo = old }()

	p := provider.Provider{
		ID:        "toporeduce-u7-t9",
		Preset:    "toporeduce",
		TopoGrant: "g",
		Chat:      "https://relay.example/v1",
		Models:    []string{"m"},
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	if _, err := s.forwardOnce(context.Background(), p, provider.Chat, "/chat/completions", []byte(`{"model":"m","messages":[]}`), http.Header{}); err == nil {
		t.Fatal("a topo provider sent to a non-official origin")
	}
	if hits != 0 {
		t.Fatalf("the non-official origin was asked %d times", hits)
	}
}

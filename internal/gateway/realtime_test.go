package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/access"
	"github.com/DamonZS/Jianmu/internal/budget"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/settings"
	"github.com/DamonZS/Jianmu/internal/usage"
)

// rtUp is a realtime vendor: DashScope's /api-ws/v1/realtime and OpenAI's
// /v1/realtime. Each text frame comes back as {"type":"echo","got":…},
// a binary frame as it came, a response.create gets a response.done with
// usage, and {"type":"close.me"} closes the session 1000 "bye".
type rtUp struct {
	mu     sync.Mutex
	opened []*http.Request
	keys   []string
	frames []string
	closed chan websocket.StatusCode // how each session's client side ended
	url    string
}

func (u *rtUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api-ws/v1/realtime" && r.URL.Path != "/v1/realtime" {
		http.Error(w, `{"error":{"message":"no such path"}}`, http.StatusNotFound)
		return
	}
	u.mu.Lock()
	u.keys = append(u.keys, r.Header.Get("Authorization"))
	u.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer sk-sp-k" {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
		return
	}
	u.mu.Lock()
	u.opened = append(u.opened, r.Clone(context.Background()))
	u.mu.Unlock()
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"realtime"}})
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := context.Background()
	for {
		typ, b, err := c.Read(ctx)
		if err != nil {
			u.closed <- websocket.CloseStatus(err)
			return
		}
		if typ == websocket.MessageBinary {
			c.Write(ctx, typ, b)
			continue
		}
		u.mu.Lock()
		u.frames = append(u.frames, string(b))
		u.mu.Unlock()
		switch gjson.GetBytes(b, "type").String() {
		case "close.me":
			c.Close(websocket.StatusNormalClosure, "bye")
			u.closed <- websocket.StatusNormalClosure
			return
		case "response.create":
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"response.audio.delta","delta":"QUJD"}`))
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":20,"input_token_details":{"cached_tokens":40}}}}`))
		default:
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"echo","got":`+string(b)+`}`))
		}
	}
}

func (u *rtUp) sessions() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.opened)
}

// rtServe has a Token Plan provider at the fake's DashScope base and an
// OpenAI-style one at its /v1, and the gateway served as the real server
// does; every session ends before the test's folders go.
func rtServe(t *testing.T) (*rtUp, *Server, *httptest.Server) {
	t.Helper()
	fresh(t)
	u := &rtUp{closed: make(chan websocket.StatusCode, 16)}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	u.url = up.URL
	for _, p := range []provider.Provider{
		{ID: "plan", Name: "Plan", Key: "sk-sp-k", Chat: up.URL + "/compatible-mode/v1", Models: []string{"qwen-audio-3.0-realtime-plus"}},
		{ID: "oa", Name: "OA", Key: "sk-sp-k", Chat: up.URL + "/v1", Models: []string{"gpt-realtime"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s, ts := sockServer(t)
	t.Cleanup(func() {
		s.realtimes.end()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.realtimes.wait(ctx)
	})
	return u, s, ts
}

func rtDial(t *testing.T, ts *httptest.Server, path string, h http.Header, protos ...string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+path, &websocket.DialOptions{HTTPHeader: h, Subprotocols: protos})
	if err == nil {
		t.Cleanup(func() { c.CloseNow() })
	}
	return c, resp, err
}

func rtRead(t *testing.T, c *websocket.Conn) (websocket.MessageType, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return typ, string(b)
}

func rtSend(t *testing.T, c *websocket.Conn, typ websocket.MessageType, s string) {
	t.Helper()
	if err := c.Write(context.Background(), typ, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func rtClosed(t *testing.T, u *rtUp) websocket.StatusCode {
	t.Helper()
	select {
	case st := <-u.closed:
		return st
	case <-time.After(30 * time.Second):
		t.Fatal("the vendor's side never ended")
		return 0
	}
}

// A Token Plan's realtime model: the session opens at the plan host's
// /api-ws/v1/realtime with the plan's key and the provider's own model id,
// text and audio frames go both ways as they are, a response.done's usage
// is recorded, and the vendor's close reaches the client with its code.
func TestRealtimeTokenPlanSession(t *testing.T) {
	u, _, ts := rtServe(t)
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if u.sessions() != 1 {
		t.Fatalf("%d sessions", u.sessions())
	}
	got := u.opened[0]
	if got.URL.Path != "/api-ws/v1/realtime" || got.URL.Query().Get("model") != "qwen-audio-3.0-realtime-plus" {
		t.Fatalf("opened %s", got.URL)
	}
	update := `{"type":"session.update","session":{"modalities":["text","audio"],"voice":"Cherry"}}`
	rtSend(t, c, websocket.MessageText, update)
	if typ, b := rtRead(t, c); typ != websocket.MessageText || gjson.Get(b, "got").Raw != update {
		t.Fatalf("echo %v %s", typ, b)
	}
	rtSend(t, c, websocket.MessageBinary, "\x00\x01pcm")
	if typ, b := rtRead(t, c); typ != websocket.MessageBinary || b != "\x00\x01pcm" {
		t.Fatalf("binary %v %q", typ, b)
	}
	rtSend(t, c, websocket.MessageText, `{"type":"input_audio_buffer.append","audio":"UklGRg=="}`)
	rtRead(t, c)
	rtSend(t, c, websocket.MessageText, `{"type":"response.create"}`)
	if _, b := rtRead(t, c); b != `{"type":"response.audio.delta","delta":"QUJD"}` {
		t.Fatalf("delta %s", b)
	}
	if _, b := rtRead(t, c); gjson.Get(b, "type").String() != "response.done" {
		t.Fatalf("done %s", b)
	}
	rtSend(t, c, websocket.MessageText, `{"type":"close.me"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _, err = c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.StatusNormalClosure || ce.Reason != "bye" {
		t.Fatalf("the client's session ended %v", err)
	}
	rtClosed(t, u)

	var recs []usage.Record
	for i := 0; i < 250; i++ {
		if recs = usage.Load(time.Time{}); len(recs) >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(recs) != 1 || recs[0].Operation != "realtime" || recs[0].Provider != "plan" || recs[0].Model != "qwen-audio-3.0-realtime-plus" ||
		recs[0].Requested != "plan/qwen-audio-3.0-realtime-plus" || recs[0].Input != 60 || recs[0].CacheRead != 40 || recs[0].Output != 20 || recs[0].Status != 200 {
		t.Fatalf("usage %+v", recs)
	}
}

// An OpenAI-style provider's session opens at base + /realtime; the
// client's subprotocols go on, less one carrying a key, and the vendor's
// choice comes back. A bare id no provider lists goes to the one
// DashScope provider. The client closing ends the vendor's side too.
func TestRealtimeOpenAIStyleAndClientClose(t *testing.T) {
	u, _, ts := rtServe(t)
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", http.Header{"OpenAI-Beta": {"realtime=v1"}}, "realtime", "openai-insecure-api-key.sk-leak", "openai-organization.org-leak", "openai-project.proj-leak")
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	got := u.opened[0]
	if got.URL.Path != "/v1/realtime" || got.URL.Query().Get("model") != "gpt-realtime" || got.Header.Get("OpenAI-Beta") != "realtime=v1" {
		t.Fatalf("opened %s %v", got.URL, got.Header)
	}
	if p := got.Header.Get("Sec-WebSocket-Protocol"); strings.Contains(p, "leak") || !strings.Contains(p, "realtime") {
		t.Fatalf("the vendor was offered %q", p)
	}
	if c.Subprotocol() != "realtime" {
		t.Fatalf("subprotocol %q", c.Subprotocol())
	}
	c.Close(websocket.StatusNormalClosure, "")
	if st := rtClosed(t, u); st != websocket.StatusNormalClosure {
		t.Fatalf("the vendor's side ended %d", st)
	}

	c, resp, err = rtDial(t, ts, "/realtime?model=qwen3-livetranslate-flash-realtime", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	if got := u.opened[1]; got.URL.Path != "/api-ws/v1/realtime" || got.URL.Query().Get("model") != "qwen3-livetranslate-flash-realtime" {
		t.Fatalf("opened %s", got.URL)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// Every guard an HTTP request meets holds a realtime session: no Upgrade
// is told what to send, no model and an unknown one are refused, a web
// page elsewhere, a sandboxed frame (Origin null), a localhost subdomain
// and a rebound name can't open one, a remote caller needs a key, a key
// held to other models is refused, and a vendor's refusal comes back as
// its status. None reaches the vendor but the last.
func TestRealtimeGuards(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("JIANMU_ADDR", "")
	t.Setenv("JIANMU_PUBLIC_URL", "")
	budget.Forget()
	keys, secrets := newCaller(t, "Laptop", "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"oa/*"}}); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(ts.URL + "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusUpgradeRequired || !strings.Contains(string(b), "WebSocket") {
		t.Errorf("a plain GET: %d %s", res.StatusCode, b)
	}
	remote := func(secret string) http.Header {
		h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}}
		if secret != "" {
			h.Set("Authorization", "Bearer "+secret)
		}
		return h
	}
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	refused := func(what, path string, h http.Header, want int) {
		t.Helper()
		_, resp, err := rtDial(t, ts, path, h)
		if err == nil {
			t.Errorf("%s opened a session", what)
			return
		}
		if resp == nil || resp.StatusCode != want {
			t.Errorf("%s: %v %v, want %d", what, err, resp, want)
		}
	}
	refused("no model", "/v1/realtime", nil, http.StatusBadRequest)
	refused("an unknown model", "/v1/realtime?model=nope/x", nil, http.StatusNotFound)
	for _, origin := range []string{"https://evil.example", "null", "http://evil.localhost:3425"} {
		refused("Origin "+origin, plan, http.Header{"Origin": {origin}}, http.StatusForbidden)
	}
	_, resp, err := rtDial(t, ts, plan, http.Header{
		"X-Test-Host": {"rebind.attacker.example:3425"},
		"User-Agent":  {"Mozilla/5.0 (Macintosh) Chrome/140"}, "Sec-Fetch-Site": {"same-origin"}, "Sec-Fetch-Mode": {"websocket"},
	})
	if err == nil || resp == nil || resp.StatusCode < 400 {
		t.Errorf("a rebound page: %v %v", err, resp)
	}
	refused("a remote caller without a key", plan, remote(""), http.StatusUnauthorized)
	refused("a key held to other models", plan, remote(secrets[1]), http.StatusForbidden)
	if u.sessions() != 0 {
		t.Fatalf("a refused session reached the vendor")
	}

	// a key: served
	c, resp, err := rtDial(t, ts, plan, remote(secrets[0]))
	if err != nil {
		t.Fatalf("keyed: %v %v", err, resp)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)

	// the vendor refusing the key: its status and message
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "sk-sp-wrong", Chat: u.url + "/compatible-mode/v1", Models: []string{"qwen-audio-3.0-realtime-plus"}}); err != nil {
		t.Fatal(err)
	}
	_, resp, err = rtDial(t, ts, plan, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a refused key: %v %v", err, resp)
	}
	b, _ = io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "bad key") {
		t.Errorf("the vendor's message: %s", b)
	}
}

// With secrets kept, a client's text frame goes out masked and the
// vendor's frames get the values back; an audio frame goes as it is.
func TestRealtimeMasked(t *testing.T) {
	u, _, ts := rtServe(t)
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	c, resp, err := rtDial(t, ts, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", nil)
	if err != nil {
		t.Fatalf("%v %v", err, resp)
	}
	secret := "sk-ant-api03-" + strings.Repeat("Ab3x", 20)
	rtSend(t, c, websocket.MessageText, `{"type":"conversation.item.create","item":{"type":"message","role":"user","content":[{"type":"input_text","text":"key `+secret+`"}]}}`)
	_, b := rtRead(t, c)
	if !strings.Contains(b, secret) {
		t.Errorf("the echo didn't get the value back: %s", b)
	}
	u.mu.Lock()
	sent := u.frames[0]
	u.mu.Unlock()
	if strings.Contains(sent, secret) || !strings.Contains(sent, "key ") {
		t.Fatalf("the vendor was sent %s", sent)
	}
	c.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

// A realtime session is opened by a GET, and a gateway key's limit holds
// it as it holds a chat: a key with something left opens one, a session
// that spends the rest is closed, and the key's next session is refused
// with a 429 before the vendor is asked. With the key limits plugin off,
// a limited key opens none (503).
func TestRealtimeHeldToKeyLimit(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("JIANMU_ADDR", "")
	t.Setenv("JIANMU_PUBLIC_URL", "")
	budget.Forget()
	pinLimitClock(t)
	was := realtimeKeyCheck
	realtimeKeyCheck = 20 * time.Millisecond
	t.Cleanup(func() { realtimeKeyCheck = was })
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 50}) // one response.done is 60 in and 20 out
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}

	c, resp, err := rtDial(t, ts, plan, h)
	if err != nil {
		t.Fatalf("a key with its limit unspent: %v %v", err, resp)
	}
	rtSend(t, c, websocket.MessageText, `{"type":"response.create"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if st := websocket.CloseStatus(err); st != websocket.StatusPolicyViolation {
			t.Fatalf("the session that spent the key's limit ended %v (%d), not closed for it", err, st)
		}
		break
	}
	rtClosed(t, u)

	_, resp, err = rtDial(t, ts, plan, h)
	if err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("a spent key's session: %v %v", err, resp)
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("%d sessions reached the vendor, want only the first", n)
	}

	withoutLimits(t)
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 100000})
	_, resp, err = rtDial(t, ts, plan, h)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a limited key with the plugin off: %v %v", err, resp)
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("a limited key reached the vendor with the plugin off")
	}
}

// A key allowed one request at a time holds its slot for as long as its
// realtime session lasts: a second session waits until the first ends.
func TestRealtimeHoldsKeySlot(t *testing.T) {
	u, server, ts := rtServe(t)
	t.Setenv("JIANMU_ADDR", "")
	t.Setenv("JIANMU_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "One")
	if _, err := access.Update("concurrency-key", access.Change{Key: keys[0].ID, MaxConcurrency: 1}); err != nil {
		t.Fatal(err)
	}
	const plan = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	h := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	first, resp, err := rtDial(t, ts, plan, h)
	if err != nil {
		t.Fatalf("the first session: %v %v", err, resp)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+plan, &websocket.DialOptions{HTTPHeader: h})
	cancel()
	if err == nil {
		t.Fatal("a second session opened beside the first on a key allowed one")
	}
	if n := u.sessions(); n != 1 {
		t.Fatalf("%d sessions reached the vendor", n)
	}
	within(t, "canceled upgrade leaves the key queue", func() bool {
		lane := server.KeyLanes()[keys[0].ID]
		return lane.Busy == 1 && lane.Waiting == 0
	})
	type dialResult struct {
		connection *websocket.Conn
		err        error
	}
	queued := make(chan dialResult, 1)
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		connection, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/realtime?model=plan/qwen-audio-3.0-realtime-plus", &websocket.DialOptions{HTTPHeader: h})
		queued <- dialResult{connection, err}
	}()
	within(t, "alias waits for the same key slot", func() bool {
		return server.KeyLanes()[keys[0].ID].Waiting == 1
	})
	first.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
	result := <-queued
	if result.err != nil {
		t.Fatalf("queued session after the first ended: %v", result.err)
	}
	defer result.connection.CloseNow()
	result.connection.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
	within(t, "realtime key slot released", func() bool { return len(server.KeyLanes()) == 0 })
}

func TestRealtimeHoldsConversationLimitUntilClose(t *testing.T) {
	upstream, _, server := rtServe(t)
	keys, secrets := newCaller(t, "Realtime")
	if _, err := access.Update("sessions-key", access.Change{Key: keys[0].ID, MaxSessions: 1}); err != nil {
		t.Fatal(err)
	}
	const path = "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus"
	headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	first, _, err := rtDial(t, server, path, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer first.CloseNow()
	second, response, err := rtDial(t, server, path, headers)
	if second != nil {
		second.CloseNow()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second upgrade: %v, %v", response, err)
	}
	if upstream.sessions() != 1 {
		t.Fatal("a refused conversation reached upstream")
	}
	first.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, upstream)
	within(t, "the session cap is released", func() bool {
		connection, _, err := rtDial(t, server, path, headers)
		if err != nil {
			return false
		}
		connection.Close(websocket.StatusNormalClosure, "")
		return true
	})
}

func TestRealtimeFrontKeyScopes(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("JIANMU_ADDR", "")
	t.Setenv("JIANMU_PUBLIC_URL", "")
	keys, secrets := newCaller(t, "Scoped", "Read only", "Accounts")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"oa/gpt-realtime"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("access-key", access.Change{Key: keys[1].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("accounts-key", access.Change{Key: keys[2].ID, Accounts: []string{"oa/" + provider.KeyID("sk-sp-k"), "plan/!" + provider.KeyID("sk-sp-k")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[2].ID, Models: []string{"oa/*", "plan/*"}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/realtime", "/realtime"} {
		for _, test := range []struct {
			name, secret, model string
			status              int
		}{
			{"no key", "", "oa/gpt-realtime", http.StatusUnauthorized},
			{"invalid key", "sk-jianmu-key-invalid", "oa/gpt-realtime", http.StatusUnauthorized},
			{"read only", secrets[1], "oa/gpt-realtime", http.StatusForbidden},
			{"other model", secrets[0], "plan/qwen-audio-3.0-realtime-plus", http.StatusForbidden},
			{"bare other model", secrets[0], "qwen-audio-3.0-realtime-plus", http.StatusForbidden},
			{"other account", secrets[2], "plan/qwen-audio-3.0-realtime-plus", http.StatusForbidden},
		} {
			t.Run(path+"/"+test.name, func(t *testing.T) {
				before := u.sessions()
				headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}}
				if test.secret != "" {
					headers.Set("Authorization", "Bearer "+test.secret)
				}
				_, response, err := rtDial(t, ts, path+"?model="+test.model, headers)
				if err == nil || response == nil || response.StatusCode != test.status {
					t.Fatalf("upgrade: %v %v, want %d", err, response, test.status)
				}
				body, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil || !gjson.GetBytes(body, "error.message").Exists() {
					t.Fatalf("gateway protocol error: %s (%v)", body, err)
				}
				if u.sessions() != before {
					t.Fatal("refused upgrade reached the vendor")
				}
			})
		}
		for _, secret := range []string{secrets[0], secrets[2]} {
			headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secret}}
			connection, response, err := rtDial(t, ts, path+"?model=oa/gpt-realtime", headers)
			if err != nil {
				t.Fatalf("allowed scope: %v %v", err, response)
			}
			connection.Close(websocket.StatusNormalClosure, "")
			rtClosed(t, u)
		}
	}
}

func TestRealtimeFrontScopedBudget(t *testing.T) {
	u, _, ts := rtServe(t)
	t.Setenv("JIANMU_ADDR", "")
	t.Setenv("JIANMU_PUBLIC_URL", "")
	budget.Forget()
	pinLimitClock(t)
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 50, Models: []string{"plan/*"}})
	headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	connection, response, err := rtDial(t, ts, "/realtime?model=plan/qwen-audio-3.0-realtime-plus", headers)
	if err != nil {
		t.Fatalf("unspent model: %v %v", err, response)
	}
	rtSend(t, connection, websocket.MessageText, `{"type":"response.create"}`)
	rtRead(t, connection)
	rtRead(t, connection)
	connection.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
	for _, model := range []string{"plan/qwen-audio-3.0-realtime-plus", "qwen-audio-3.0-realtime-plus"} {
		_, response, err := rtDial(t, ts, "/realtime?model="+model, headers)
		if err == nil || response == nil || response.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("spent model %s: %v %v", model, err, response)
		}
		if response.Header.Get(remoteKeyLimitHeader) != "" {
			t.Fatal("model limit rested the entire remote key")
		}
	}
	if u.sessions() != 1 {
		t.Fatal("spent model reached upstream")
	}
	connection, response, err = rtDial(t, ts, "/realtime?model=oa/gpt-realtime", headers)
	if err != nil {
		t.Fatalf("model outside the spent scope: %v %v", err, response)
	}
	connection.Close(websocket.StatusNormalClosure, "")
	rtClosed(t, u)
}

func TestRealtimeFrontRevokedKey(t *testing.T) {
	u, _, ts := rtServe(t)
	keys, secrets := newCaller(t, "Revoked")
	headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
	connection, response, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", headers)
	if err != nil {
		t.Fatalf("enabled key: %v %v", err, response)
	}
	if _, err := access.Update("off-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err = connection.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("revoked session: %v", err)
	}
	rtClosed(t, u)
}

func TestRealtimeShutdown(t *testing.T) {
	u, server, ts := rtServe(t)
	connection, response, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", nil)
	if err != nil {
		t.Fatalf("session: %v %v", err, response)
	}
	server.realtimes.end()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err = connection.Read(ctx)
	var closed websocket.CloseError
	if !errors.As(err, &closed) || closed.Code != websocket.StatusGoingAway || closed.Reason != "jianmu is restarting" {
		t.Fatalf("shutdown close: %v", err)
	}
	rtClosed(t, u)
	server.realtimes.wait(ctx)
	if ctx.Err() != nil {
		t.Fatal("shutdown left a realtime handler running")
	}
	_, response, err = rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", nil)
	if err == nil || response == nil || response.StatusCode != http.StatusServiceUnavailable || u.sessions() != 1 {
		t.Fatalf("upgrade during shutdown: %v %v", err, response)
	}
}

func TestRealtimeFrontProviderKeys(t *testing.T) {
	for _, held := range []bool{false, true} {
		name := "fallback"
		if held {
			name = "held account"
		}
		t.Run(name, func(t *testing.T) {
			upstream, _, server := rtServe(t)
			if err := provider.Save(provider.Provider{
				ID: "plan", Name: "Plan", Key: "wrong-key", Keys: []provider.KeyAccount{{Key: "sk-sp-k"}},
				Chat: upstream.url + "/compatible-mode/v1", Models: []string{"qwen-audio-3.0-realtime-plus"},
			}); err != nil {
				t.Fatal(err)
			}
			keys, secrets := newCaller(t, "Caller")
			if held {
				if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{"plan/" + provider.KeyID("sk-sp-k")}}); err != nil {
					t.Fatal(err)
				}
			}
			headers := http.Header{"X-Test-Remote": {"192.168.1.9:5000"}, "Authorization": {"Bearer " + secrets[0]}}
			connection, response, err := rtDial(t, server, "/v1/realtime?model=plan/qwen-audio-3.0-realtime-plus", headers)
			if err != nil {
				t.Fatalf("key selection: %v %v", err, response)
			}
			connection.Close(websocket.StatusNormalClosure, "")
			rtClosed(t, upstream)
			upstream.mu.Lock()
			attempted := append([]string(nil), upstream.keys...)
			upstream.mu.Unlock()
			if held {
				if len(attempted) != 1 || attempted[0] != "Bearer sk-sp-k" {
					t.Fatalf("a key outside caller scope was attempted: %v", attempted)
				}
			} else if len(attempted) != 2 || attempted[0] != "Bearer wrong-key" || attempted[1] != "Bearer sk-sp-k" {
				t.Fatalf("upstream keys were not tried in order: %v", attempted)
			}
		})
	}
}

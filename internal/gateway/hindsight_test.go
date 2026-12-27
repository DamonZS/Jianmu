package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memory"
	"github.com/DamonZS/Jianmu/internal/provider"
)

func useHindsight(t *testing.T, call hindsightRequest) {
	t.Helper()
	previous := hindsightAccess
	hindsightAccess = func() hindsightRequest { return call }
	t.Cleanup(func() { hindsightAccess = previous })
}

func TestHindsightAgentProtocols(t *testing.T) {
	fresh(t)
	panguSave(t, "Prefer short answers", memory.Preference, memory.Global, memory.Active)
	upstream := make(chan string, 12)
	serveOn(t, "mock", "key", []string{"test"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		upstream <- string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"id":"c1","model":"test","choices":[{"index":0,"delta":{"content":"answer"}}]}`, `data: {"id":"c1","model":"test","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, "data: [DONE]"))
	}))
	prompts := make(chan hindsight.Input, 12)
	writes := make(chan hindsight.Input, 12)
	useHindsight(t, func(ctx context.Context, method string, input hindsight.Input) (json.RawMessage, error) {
		if method == "prompt" {
			prompts <- input
			return json.RawMessage(`"project memory"`), nil
		}
		writes <- input
		return json.RawMessage(`true`), nil
	})
	handler := New().Handler()
	for _, test := range []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"mock/test","stream":true,"messages":[{"role":"system","content":"private instructions"},{"role":"user","content":"question"}]}`},
		{"/responses", `{"model":"mock/test","stream":true,"input":"question"}`},
		{"/v1/responses", `{"model":"mock/test","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"question"}]}]}`},
		{"/v1/messages", `{"model":"mock/test","max_tokens":100,"stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"question"}]}]}`},
		{"/v1beta/models/mock/test:streamGenerateContent", `{"contents":[{"role":"user","parts":[{"text":"question"}]}]}`},
		{"/api/chat", `{"model":"mock/test","messages":[{"role":"user","content":"question"}],"stream":true}`},
		{"/api/generate", `{"model":"mock/test","prompt":"question","stream":true}`},
	} {
		t.Run(test.path, func(t *testing.T) {
			req := httptest.NewRequest("POST", test.path, strings.NewReader(test.body))
			req.RemoteAddr = "127.0.0.1:4321"
			req.Header.Set("Authorization", "Bearer jianmu-codex")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "answer") {
				t.Fatalf("client: %d %s", rec.Code, rec.Body.String())
			}
			if sent := <-upstream; strings.Count(sent, "project memory") != 1 || strings.Count(sent, "Prefer short answers") != 1 || !strings.Contains(sent, "question") {
				t.Fatalf("missing or repeated Hindsight injection: %s", sent)
			}
			recall := <-prompts
			if recall.Query != "question" || recall.Bank != "personal" || recall.Session == "" {
				t.Fatalf("recall: %+v", recall)
			}
			select {
			case saved := <-writes:
				if saved.Session != recall.Session || !saved.Complete || len(saved.Turns) != 2 || saved.Turns[0].Content != "question" || saved.Turns[1].Content != "answer" {
					t.Fatalf("write-back: %+v", saved)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("missing Hindsight write-back")
			}
		})
	}
}

func TestHindsightFailOpenAndIsolation(t *testing.T) {
	fresh(t)
	lookup := MemoryProject
	t.Cleanup(func() { MemoryProject = lookup })
	root := t.TempDir()
	MemoryProject = func(dir string) (string, error) {
		if dir == root {
			return root, nil
		}
		return "", nil
	}
	useHindsight(t, func(ctx context.Context, method string, input hindsight.Input) (json.RawMessage, error) {
		if method != "prompt" {
			t.Errorf("partial stream retained: %+v", input)
		}
		return nil, errors.New("offline")
	})
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.RemoteAddr = "127.0.0.1:1111"
	req.Header.Set(SessionHeader, "same")
	personal := hindsightInput(req, "", "hello")
	project := hindsightInput(req, root, "hello")
	unknown := hindsightInput(req, t.TempDir(), "hello")
	req.RemoteAddr = "192.0.2.1:1234"
	remote := hindsightInput(req, root, "hello")
	if project.Project != root || unknown.Project != "" || remote.Project != "" || remote.Bank == project.Bank || personal.Bank == project.Bank || personal.Bank == remote.Bank || personal.Session == remote.Session {
		t.Fatal("shared gateway or project received personal memory")
	}
	const original = `{"stream":true,"model":"mock/test","messages":[{"role":"user","content":"hello"}]}`
	writer, body, finish := hindsightTurn(httptest.NewRecorder(), req, provider.Chat, []byte(original))
	if string(body) != original {
		t.Fatalf("failure changed request: %s", body)
	}
	io.WriteString(writer, "data: {\"choices\":[]}\n\n")
	finish()
}

func TestHindsightFastestAndManualExtraction(t *testing.T) {
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	got := make(chan string, 4)
	serveOn(t, "local", "testkey", []string{"slow", "fast"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- gjson.GetBytes(body, "model").String()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	useHindsight(t, func(ctx context.Context, method string, in hindsight.Input) (json.RawMessage, error) {
		t.Error("recursive Hindsight inference")
		return nil, errors.New("recursion")
	})
	if AutoMemory() == "" {
		t.Fatal("no cold-start text model")
	}
	for _, entry := range provider.Served() {
		if entry.Group == "" {
			pace := map[string]int{"fast": 100, "slow": 2}[entry.Model]
			noteSpeed(perKey(entry.Provider, entry.Model, provider.Chat)[0], 100, pace, 1000, time.Now())
		}
	}
	if selected := AutoMemory(); selected != "local/fast" {
		t.Fatalf("automatic model = %q", selected)
	}
	for selected, want := range map[string]string{"": "fast", "local/slow": "slow"} {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"stale","messages":[{"role":"user","content":"extract"}]}`))
		req.RemoteAddr = "127.0.0.1:4444"
		req.Header.Set("Authorization", "Bearer jianmu-hindsight")
		rec := httptest.NewRecorder()
		New().hindsightModel(selected).ServeHTTP(rec, req)
		if rec.Code != 200 || <-got != want {
			t.Fatalf("selected %q: %d %s", selected, rec.Code, rec.Body.String())
		}
	}
	entry, ok := provider.ServedEntryOf("local/fast")
	if !ok {
		t.Fatal("test model missing")
	}
	restAs(t, failQuota, perKey(entry.Provider, entry.Model, provider.Chat)[0].restID())
	if selected := AutoMemory(); selected != "local/slow" {
		t.Fatalf("spent fastest model still selected: %q", selected)
	}
}

func TestHindsightDirectAndRealtime(t *testing.T) {
	fresh(t)
	saved := make(chan hindsight.Input, 8)
	useHindsight(t, func(ctx context.Context, method string, input hindsight.Input) (json.RawMessage, error) {
		if method == "prompt" {
			return json.RawMessage(`"known fact"`), nil
		}
		saved <- input
		return json.RawMessage(`true`), nil
	})
	assertSaved := func() {
		t.Helper()
		select {
		case input := <-saved:
			if len(input.Turns) != 2 || input.Turns[0].Content != "question" || input.Turns[1].Content != "answer" {
				t.Fatalf("bad transcript: %+v", input)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing retained response")
		}
	}
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "known fact") {
			t.Errorf("Codex bypassed Hindsight: %s", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}]}}`))
	})
	request := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"question"}`))
	request.Header.Set("Authorization", "Bearer chatgpt-token")
	request.Header.Set("User-Agent", "codex/1")
	request.Header.Set("session_id", "codex-thread")
	New().Handler().ServeHTTP(httptest.NewRecorder(), request)
	assertSaved()
	up := newVendorAPI(t)
	up.answer = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`)
		return true
	}
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "test", Models: []string{"m"}})
	result := nativeDo(nativeServe(t), "POST", "http://127.0.0.1:3425"+NativePath+"vendor/v1/chat/completions", "127.0.0.1:50000", `{"model":"m","messages":[{"role":"user","content":"question"}]}`, "Content-Type", "application/json")
	if result.Code != 200 || len(up.asked()) != 1 || !strings.Contains(up.asked()[0].body, "known fact") {
		t.Fatalf("native request: %d %s", result.Code, result.Body)
	}
	assertSaved()
	session := realtimeSession{r: request}
	for _, frame := range []string{
		`{"type":"conversation.item.create","item":{"role":"user","content":[{"type":"input_text","text":"question"}]}}`,
		`{"type":"response.create","response":{"input":[{"role":"user","content":[{"type":"input_text","text":"question"}]}]}}`,
	} {
		if got := session.recallText(gjson.Get(frame, "type").String(), []byte(frame)); !strings.Contains(string(got), "known fact") {
			t.Fatalf("realtime bypassed memory: %s", got)
		}
		session.retainText([]byte(`{"response":{"status":"completed","output":[{"role":"assistant","content":[{"type":"output_text","text":"answer"}]}]}}`))
		assertSaved()
	}
}

func TestHindsightMemoryMCP(t *testing.T) {
	fresh(t)
	useHindsight(t, func(ctx context.Context, method string, input hindsight.Input) (json.RawMessage, error) {
		if method == "tools" {
			return json.RawMessage(`[{"name":"hindsight_reflect","inputSchema":{"type":"object"}}]`), nil
		}
		if input.Bank != "personal" || input.Name != "hindsight_reflect" || gjson.GetBytes(input.Arguments, "query").String() != "why" {
			t.Errorf("call: %+v", input)
		}
		return json.RawMessage(`{"content":[{"type":"text","text":"answer"}]}`), nil
	})
	handler := New().Handler()
	listed := mcpPostTo(handler, MemoryMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if !strings.Contains(listed.Body.String(), "memory_search") || !strings.Contains(listed.Body.String(), "hindsight_reflect") {
		t.Fatalf("missing memory tools: %s", listed.Body)
	}
	if reply, failed := memPost(t, handler, "hindsight_reflect", `{"query":"why"}`); failed || reply != "answer" {
		t.Fatalf("call: %q error=%v", reply, failed)
	}
}

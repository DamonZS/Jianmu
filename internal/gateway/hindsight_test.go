package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/catalog"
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

func TestHindsightWholeReplyFromStreamingProvider(t *testing.T) {
	fresh(t)
	var calls atomic.Int32
	serveOn(t, "local", "testkey", []string{"flash"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"id":"c","choices":[{"index":0,"delta":{"content":"{\"facts\":"}}]}`,
			`data: {"id":"c","choices":[{"index":0,"delta":{"content":"[]}"},"finish_reason":"stop"}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":37,"completion_tokens":5,"total_tokens":42}}`, "data: [DONE]"))
	}))
	handler := New().hindsightModel(hindsight.Config{Model: "local/flash"})
	request := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"local/flash","messages":[{"role":"user","content":"extract"}],"response_format":{"type":"json_object"}}`))
	request.RemoteAddr = "127.0.0.1:4444"
	request.Header.Set("Authorization", "Bearer jianmu-hindsight")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	answer := gjson.Parse(rec.Body.String())
	if calls.Load() != 1 || rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" || answer.Get("choices.0.message.content").String() != `{"facts":[]}` || answer.Get("usage.completion_tokens").Int() != 5 {
		t.Fatalf("%d calls; %d %s: %s", calls.Load(), rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

func TestHindsightStreamingErrorsAreNotFacts(t *testing.T) {
	for _, data := range []string{
		sse(`data: {"choices":[{"delta":{"content":"partial"}}]}`),
		sse(`data: {"error":{"message":"busy"}}`, "data: [DONE]"),
	} {
		if reply, err := memoryChatCompletion(strings.NewReader(data), "model"); err == nil || reply != nil {
			t.Fatalf("accepted a broken reply: %s", reply)
		}
	}
}

func TestHindsightExtractionEffort(t *testing.T) {
	fresh(t)
	up := thinkVendor(t, provider.Provider{ID: "vendor"}, "small", []string{"low", "high"})
	handler := New().hindsightModel(hindsight.Config{Model: "vendor/small"})
	for _, test := range []struct{ extra, effort string }{
		{`,"jianmu_task":"retain"`, "low"},
		{`,"jianmu_task":"retain","reasoning_effort":"high"`, "high"},
		{`,"jianmu_task":"reflect"`, ""},
		{`,"jianmu_task":"consolidation"`, ""},
		{"", ""},
	} {
		body := `{"model":"stale","messages":[{"role":"user","content":"prompt"}]` + test.extra + `}`
		request := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		request.RemoteAddr = "127.0.0.1:4444"
		request.Header.Set("Authorization", "Bearer jianmu-hindsight")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, request)
		got := gjson.Parse(up.last())
		if rec.Code != 200 || got.Get("jianmu_task").Exists() || got.Get("stream").Type != gjson.False || got.Get("reasoning_effort").String() != test.effort {
			t.Fatalf("wanted effort %q, sent %s: %d", test.effort, up.last(), rec.Code)
		}
	}
	if up.count() != 5 {
		t.Fatalf("replayed an extraction: %d calls", up.count())
	}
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
	if AutomaticMemory().Fastest == "" {
		t.Fatal("no cold-start text model")
	}
	for _, entry := range provider.Served() {
		if entry.Group == "" {
			pace := map[string]int{"fast": 100, "slow": 2}[entry.Model]
			noteSpeed(perKey(entry.Provider, entry.Model, provider.Chat)[0], 100, pace, 1000, time.Now())
		}
	}
	if selected := AutomaticMemory().Fastest; selected != "local/fast" {
		t.Fatalf("automatic model = %q", selected)
	}
	for selected, want := range map[string]string{"": "fast", "local/slow": "slow"} {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"stale","messages":[{"role":"user","content":"extract"}]}`))
		req.RemoteAddr = "127.0.0.1:4444"
		req.Header.Set("Authorization", "Bearer jianmu-hindsight")
		rec := httptest.NewRecorder()
		New().hindsightModel(hindsight.Config{Model: selected}).ServeHTTP(rec, req)
		if rec.Code != 200 || <-got != want {
			t.Fatalf("selected %q: %d %s", selected, rec.Code, rec.Body.String())
		}
	}
	entry, ok := provider.ServedEntryOf("local/fast")
	if !ok {
		t.Fatal("test model missing")
	}
	restAs(t, failQuota, perKey(entry.Provider, entry.Model, provider.Chat)[0].restID())
	if selected := AutomaticMemory().Fastest; selected != "local/slow" {
		t.Fatalf("spent fastest model still selected: %q", selected)
	}
}

func TestHindsightSmartMemoryRoutes(t *testing.T) {
	fresh(t)
	forgetSpeeds()
	t.Cleanup(forgetSpeeds)
	var calls int
	var sent gjson.Result
	serveOn(t, "local", "testkey", []string{"unpriced", "flagship", "mini"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls++
		sent = gjson.ParseBytes(body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	for model, price := range map[string]catalog.Price{"flagship": {Input: 5, Output: 20}, "mini": {Input: 0.1, Output: 0.4}} {
		if err := provider.SetModelPrice("local/"+model, &price); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range provider.Served() {
		if entry.Group == "" {
			noteSpeed(perKey(entry.Provider, entry.Model, provider.Chat)[0], 100, map[string]int{"unpriced": 500, "flagship": 100, "mini": 2}[entry.Model], 1000, time.Now())
		}
	}
	fastest := hindsight.Config{Fastest: true}
	if models := fastest.Models(AutomaticMemory); models.Extract != "local/unpriced" || models.Consolidate != models.Extract || models.Reflect != models.Extract {
		t.Fatalf("fastest selection: %+v", models)
	}
	handler := New().hindsightModel(hindsight.Config{})
	for _, test := range []struct{ task, message, format, want string }{
		{"retain", "classify", `{}`, "mini"},
		{"consolidation", "resolve conflicts", `{"type":"json_object"}`, "flagship"},
		{"consolidation", "compare", `{"type":"json_schema","json_schema":{"schema":{"title":"_DedupDecision"}}}`, "mini"},
		{"consolidation", "\n\nSchema:\n{\"title\":\"_DedupDecision\"}\n\ncompare", `{"type":"json_object"}`, "mini"},
		{"reflect", "reflect", `{}`, "flagship"},
	} {
		body := `{"model":"stale","jianmu_task":"` + test.task + `","messages":[{"role":"user","content":` + strconv.Quote(test.message) + `}],"response_format":` + test.format + `}`
		before := calls
		request := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		request.RemoteAddr = "127.0.0.1:4444"
		request.Header.Set("Authorization", "Bearer jianmu-hindsight")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, request)
		if rec.Code != 200 || calls != before+1 || sent.Get("model").String() != test.want || sent.Get("jianmu_task").Exists() {
			t.Errorf("%s: want one call to %s, got %d calls, %d: %s", test.task, test.want, calls-before, rec.Code, sent.Raw)
		}
	}
	if err := provider.SetModelPrice("local/unpriced", &catalog.Price{}); err != nil {
		t.Fatal(err)
	}
	if models := AutomaticMemory(); models.Extract != "local/unpriced" || models.Reflect != "local/flagship" {
		t.Fatalf("explicitly free model: %+v", models)
	}
	entry, _ := provider.ServedEntryOf("local/unpriced")
	restAs(t, failQuota, perKey(entry.Provider, entry.Model, provider.Chat)[0].restID())
	if models := AutomaticMemory(); models.Extract != "local/mini" {
		t.Fatalf("out of quota: %+v", models)
	}
}

func TestHindsightStageOverrides(t *testing.T) {
	models := hindsight.Config{Model: "local/default", ConsolidateModel: "local/strong", ReflectModel: "local/deep"}.Models(AutomaticMemory)
	for _, test := range []struct{ task, want string }{
		{"retain", "local/default"}, {"consolidation", "local/strong"}, {"reflect", "local/deep"},
	} {
		run := memoryRun{models: models}
		body, target := run.request(provider.Responses, []byte(`{"model":"stale","input":"question","jianmu_task":"`+test.task+`"}`))
		if target != test.want || gjson.GetBytes(body, "model").String() != target || gjson.GetBytes(body, "jianmu_task").Exists() {
			t.Errorf("%s: %s", test.task, body)
		}
	}
}

func TestHindsightReflectionHonorsModelRegardlessOfPrompt(t *testing.T) {
	models := hindsight.Config{ExtractModel: "local/cheap", ConsolidateModel: "local/strong", ReflectModel: "local/deep"}.Models(AutomaticMemory)
	const opening = "A developer is starting a coding session in this repository with this goal:\n\n<goal>\n"
	for _, test := range []struct{ query, want string }{
		{opening + "fix the layout\n</goal>", "local/deep"},
		{"Which decisions led to the new layout?", "local/deep"},
		{"Explain this example: " + opening, "local/deep"},
	} {
		message := "## Current Date and Time\nThe current date and time is 2026-12-28.\n\n" + test.query
		input := `{"jianmu_task":"reflect","messages":[{"role":"system","content":"instructions"},{"role":"user","content":` + strconv.Quote(message) + `}]}`
		run := memoryRun{models: models}
		body, target := run.request(provider.Chat, []byte(input))
		if target != test.want || gjson.GetBytes(body, "messages.1.content").String() != message {
			t.Errorf("%q routed to %s, want %s", test.query, target, test.want)
		}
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

func TestPanguSearchPagesMCP(t *testing.T) {
	fresh(t)
	handler := New().Handler()
	list := func() string {
		return mcpPostTo(handler, MemoryMCPPath, here, toolsList).Body.String()
	}
	useHindsight(t, nil)
	if cold := list(); !strings.Contains(cold, `"jianmu_search_pages"`) || strings.Contains(cold, "hindsight_search_pages") {
		t.Fatalf("page search missing before the service is ready: %s", cold)
	}
	if _, failed := memPost(t, handler, "jianmu_search_pages", `{"query":"build"}`); !failed {
		t.Fatal("page search succeeded without the service")
	}
	project := gitRepo(t, t.TempDir(), "https://example.org/project.git")
	useHindsight(t, func(ctx context.Context, method string, input hindsight.Input) (json.RawMessage, error) {
		if method == "tools" {
			return json.RawMessage(`[{"name":"hindsight_search_pages","description":"Search project pages","inputSchema":{"type":"object","required":["query"]},"annotations":{"readOnlyHint":true}},{"name":"hindsight_read_page","inputSchema":{"type":"object"}}]`), nil
		}
		if method != "call" || input.Name != "hindsight_search_pages" || input.Bank != ProjectBank(memory.ProjectOf(project).Key) || gjson.GetBytes(input.Arguments, "query").String() != "build" {
			t.Errorf("wrong page search: %+v", input)
		}
		return json.RawMessage(`{"content":[{"type":"text","text":"Keep hindsight_search_pages in this record"}]}`), nil
	})
	warm := list()
	search := gjson.Get(warm, `result.tools.#(name=="jianmu_search_pages")`)
	if strings.Count(warm, `"jianmu_search_pages"`) != 1 || strings.Contains(warm, "hindsight_search_pages") || !strings.Contains(warm, "hindsight_read_page") || search.Get("inputSchema.required.0").String() != "query" || !search.Get("annotations.readOnlyHint").Bool() {
		t.Fatalf("unexpected page tools: %s", warm)
	}
	for _, name := range []string{"jianmu_search_pages", "hindsight_search_pages"} {
		if reply, failed := memPost(t, handler, name, `{"query":"build"}`, MemoryCwdHeader, project); failed || reply != "Keep hindsight_search_pages in this record" {
			t.Fatalf("%s reply: %q error=%v", name, reply, failed)
		}
	}
}

func TestPanguSearchPagesOff(t *testing.T) {
	fresh(t)
	useHindsight(t, nil)
	if err := hindsight.Save(hindsight.Config{On: false}); err != nil {
		t.Fatal(err)
	}
	list := mcpPostTo(New().Handler(), MemoryMCPPath, here, toolsList).Body.String()
	if strings.Contains(list, "search_pages") || !strings.Contains(list, "memory_search") {
		t.Fatalf("tools with conversation memory off: %s", list)
	}
}

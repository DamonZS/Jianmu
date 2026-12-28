package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/catalog"
	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/tidwall/gjson"
)

func memoryPost(handler http.Handler, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest("POST", path, strings.NewReader(body))
	request.RemoteAddr = "127.0.0.1:4444"
	request.Header.Set("Authorization", "Bearer jianmu-hindsight")
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, request)
	return reply
}

func TestPanguLocalDecisions(t *testing.T) {
	fresh(t)
	handler := New().hindsightModel(hindsight.Config{Model: "private/test"})
	for _, test := range []struct{ input, question, want string }{
		{`{"new_fact":{"text":"Use Go 1.26."},"existing_observations":{"o0":{"text":"Use Go 1.26"}}}`, "relation", "restates"},
		{`{"new_fact":{"text":"Use Go 1.26."},"existing_observations":{"o0":{"text":"Use Go 1.25."}}}`, "relation", "changes"},
		{`{"new_fact":{"text":"Do not use Go"},"existing_observations":{"o0":{"text":"Use Go"}}}`, "relation", "changes"},
		{`{"new_fact":{"text":"Stage 1","occurred_start":"2026-02-22"},"existing_observations":{"o0":{"text":"Stage 1","occurred_start":"2026-02-21"}}}`, "relation", "changes"},
		{"Page topic: runtime\n\nNew memory: Use Go 1.26.\n\nThe page as it reads now:\n# Runtime\n- Use Go 1.26.", "impact", "no"},
		{"Page topic: runtime\n\nNew memory: Use Go 1.26.\n\nThe page as it reads now:\n- Do not use Go 1.26.", "impact", "yes"},
	} {
		body, _ := json.Marshal(map[string]any{"input": test.input, "questions": []any{map[string]string{"name": test.question, "type": "choice"}}})
		reply := memoryPost(handler, "/v1/decisions", string(body))
		if got := gjson.Get(reply.Body.String(), "answers.0.choice").String(); reply.Code != 200 || got != test.want {
			t.Errorf("%s: want %s, got %d %s", test.input, test.want, reply.Code, reply.Body)
		}
	}
	if reply := memoryPost(handler, "/v1/decisions", `{"input":"x","questions":[{"name":"unknown"}]}`); reply.Code < 400 {
		t.Fatal("accepted an unrelated decision request")
	}
	request := httptest.NewRequest("POST", "/v1/decisions", nil)
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, request)
	if denied.Code != http.StatusNotFound {
		t.Fatal("decision callback accepted a request without a memory identity")
	}
	const candidates = `{"new_fact":{"text":"Use pnpm"},"existing_observations":{"o0":{"text":"Use npm"},"o1":{"text":"Use pnpm"}}}`
	var questions []map[string]string
	for _, name := range []string{"relation", "match", "covers_o0", "covers_o1", "touches_o1"} {
		questions = append(questions, map[string]string{"name": name, "type": "choice"})
	}
	body, _ := json.Marshal(map[string]any{"input": candidates, "questions": questions})
	reply := memoryPost(handler, "/v1/decisions", string(body))
	if got := gjson.Get(reply.Body.String(), "answers.#.choice").String(); got != `["restates","o1","no","yes","no"]` {
		t.Fatalf("wrong observation chosen: %s", reply.Body)
	}
}

func TestPanguSpendByTask(t *testing.T) {
	fresh(t)
	var calls int
	var model string
	serveOn(t, "local", "testkey", []string{"mini", "strong"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		model = gjson.GetBytes(body, "model").String()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}]}`)
	}))
	server := New()
	if err := provider.SetModelPrice("local/strong", &catalog.Price{Output: 15}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelPrice("local/mini", &catalog.Price{Output: 1}); err != nil {
		t.Fatal(err)
	}
	handler := server.hindsightModel(hindsight.Config{})
	const simple = "## INPUT\n\n### New facts\n\n[F1] Use Go.\n\n### Existing observations\n\n[]"
	for _, test := range []struct{ task, message, want, kind string }{
		{"retain", "extract", "mini", "pangu_retain"},
		{"consolidation", simple, "mini", "pangu_consolidate"},
		{"consolidation", simple + "\n\nReturn valid json only.", "mini", "pangu_consolidate"},
		{"consolidation", simple + "\n\nUnknown instruction.", "strong", "pangu_consolidate"},
		{"consolidation", strings.Replace(simple, "Use Go.", "Use Go.\n[F2] Run tests.", 1), "strong", "pangu_consolidate"},
		{"consolidation", strings.Replace(simple, "[]", `[{"id":"O1"}]`, 1), "strong", "pangu_consolidate"},
		{"consolidation", strings.Replace(simple, "Use Go.", "Do not use Go anymore.", 1), "strong", "pangu_consolidate"},
		{"consolidation", strings.Replace(simple, "Use Go.", "改为 Go，禁止使用旧脚本", 1), "strong", "pangu_consolidate"},
		{"page", "update knowledge page", "strong", "pangu_page"},
		{"reflect", "why this design?", "strong", "pangu_reflect"},
	} {
		text, _ := json.Marshal(test.message)
		before := calls
		reply := memoryPost(handler, "/v1/chat/completions", `{"model":"stale","jianmu_task":"`+test.task+`","messages":[{"role":"system","content":"fixed"},{"role":"user","content":`+string(text)+`}]}`)
		routes := server.Trace(t.Context(), 0, 0).Routes
		if reply.Code != 200 || model != test.want || calls != before+1 || len(routes) == 0 || routes[len(routes)-1].Kind != test.kind {
			t.Errorf("%s: want one %s call to %s, got %s, status %d, calls %d", test.message, test.kind, test.want, model, reply.Code, calls-before)
		}
	}
	manual := server.hindsightModel(hindsight.Config{ConsolidateModel: "local/strong"})
	text, _ := json.Marshal(simple)
	reply := memoryPost(manual, "/v1/chat/completions", `{"model":"stale","jianmu_task":"consolidation","messages":[{"role":"system","content":"fixed"},{"role":"user","content":`+string(text)+`}]}`)
	if reply.Code != http.StatusOK || model != "strong" {
		t.Fatalf("overrode explicit consolidation model: %s, %d", model, reply.Code)
	}
}

func TestPanguPromptCache(t *testing.T) {
	fresh(t)
	var keys []string
	serveOn(t, "local", "testkey", []string{"mini"}, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		key := gjson.GetBytes(body, cacheKeyField).String()
		keys = append(keys, key)
		if len(keys) == 6 && key != "" {
			http.Error(writer, "unsupported prompt_cache_key", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		io.WriteString(writer, `{"choices":[{"message":{"role":"assistant","content":"{}"},"finish_reason":"stop"}]}`)
	}))
	handler := New().hindsightModel(hindsight.Config{Model: "local/mini"})
	for _, turn := range []struct{ task, prefix, user, extra string }{
		{"retain", "extract", "one", ""}, {"retain", "extract", "two", ""},
		{"page", "extract", "one", ""}, {"retain", "different", "two", ""},
		{"retain", "extract", "one", `,"prompt_cache_key":"explicit"`},
		{"retain", "extract", "three", ""}, {"retain", "extract", "four", ""},
	} {
		body := `{"model":"mini","jianmu_task":"` + turn.task + `","messages":[{"role":"system","content":"` + turn.prefix + `"},{"role":"user","content":"` + turn.user + `"}]` + turn.extra + `}`
		if reply := memoryPost(handler, "/v1/chat/completions", body); reply.Code != http.StatusOK {
			t.Fatal(reply.Code, reply.Body)
		}
	}
	if len(keys) != 8 || keys[0] == "" || keys[0] != keys[1] || keys[0] == keys[2] || keys[0] == keys[3] || keys[4] != "explicit" || keys[5] != keys[0] || keys[6] != "" || keys[7] != "" {
		t.Fatalf("unexpected prompt cache keys: %q", keys)
	}
}

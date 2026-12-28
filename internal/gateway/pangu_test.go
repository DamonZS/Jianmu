package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memory"
	"github.com/DamonZS/Jianmu/internal/provider"
)

func panguSave(t *testing.T, text, kind, scope, status string) *memory.Memory {
	t.Helper()
	saved, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope, Status: &status}, memory.FromUser, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestPanguScopedRecall(t *testing.T) {
	fresh(t)
	dir := gitRepo(t, t.TempDir(), "https://example.org/demo.git")
	project := memory.ScopeOf(memory.ProjectOf(dir))
	panguSave(t, "Answer in Chinese", memory.Preference, memory.Global, memory.Active)
	panguSave(t, "Prefer pnpm", memory.Rule, memory.Global, memory.Active)
	panguSave(t, "Give examples", memory.Rule, "agent:codex", memory.Active)
	kept := panguSave(t, "Build with atlas", memory.Fact, project, memory.Active)
	panguSave(t, "Build elsewhere", memory.Fact, "project:elsewhere", memory.Active)
	panguSave(t, "Build for Claude", memory.Rule, "agent:claude", memory.Active)
	panguSave(t, "Build candidate", memory.Rule, project, memory.Candidate)
	panguSave(t, "Build archived", memory.Rule, project, memory.Archived)
	panguSave(t, "Build superseded", memory.Rule, project, memory.Superseded)
	panguSave(t, "Unrelated fact", memory.Fact, project, memory.Active)
	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	request.RemoteAddr = "127.0.0.1:1111"
	request.Header.Set("Authorization", "Bearer jianmu-codex")
	body := `{"model":"test","messages":[{"role":"system","content":` + strconv.Quote("CWD: "+dir+"\nPrefer pnpm") + `},{"role":"user","content":"Build"}]}`
	turn := func() string {
		_, sent, finish := hindsightTurn(httptest.NewRecorder(), request, provider.Chat, []byte(body))
		finish()
		return string(sent)
	}
	if got := turn(); got != body {
		t.Fatalf("off: %s", got)
	}
	useHindsight(t, func(ctx context.Context, method string, in hindsight.Input) (json.RawMessage, error) {
		if method != "prompt" || in.Query != "Build" {
			t.Fatalf("prompt received injected context: %s %+v", method, in)
		}
		if strings.HasPrefix(in.Bank, "shared-") {
			return json.RawMessage(`"Guest memory"`), nil
		}
		return json.RawMessage(`"Answer in Chinese. Hindsight context"`), nil
	})
	got := turn()
	for _, want := range []string{"Answer in Chinese", "Hindsight context", "Give examples", "Build with atlas", "Prefer pnpm"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("expected %q once in %s", want, got)
		}
	}
	for _, excluded := range []string{"elsewhere", "Claude", "candidate", "archived", "superseded", "Unrelated"} {
		if strings.Contains(got, excluded) {
			t.Errorf("unexpected %q in %s", excluded, got)
		}
	}
	request.RemoteAddr = "192.0.2.1:5000"
	if got := turn(); !strings.Contains(got, "Guest memory") || strings.Contains(got, "Chinese") || strings.Contains(got, "examples") || strings.Contains(got, "atlas") {
		t.Fatalf("shared caller: %s", got)
	}
	request.RemoteAddr = "127.0.0.1:1111"
	useHindsight(t, func(context.Context, string, hindsight.Input) (json.RawMessage, error) {
		return nil, errors.New("offline")
	})
	edited := "Build with comet"
	if _, err := memory.Edit(kept.ID, memory.Input{Text: &edited}, true); err != nil {
		t.Fatal(err)
	}
	if got := turn(); !strings.Contains(got, edited) || strings.Contains(got, "atlas") {
		t.Fatalf("edit during outage: %s", got)
	}
	if _, err := memory.Forget(kept.ID); err != nil {
		t.Fatal(err)
	}
	if got := turn(); strings.Contains(got, edited) || !strings.Contains(got, "Answer in Chinese") {
		t.Fatalf("archive during outage: %s", got)
	}
}

func TestPanguLocalWhileServiceUnavailable(t *testing.T) {
	fresh(t)
	kept := panguSave(t, "Use metric units", memory.Preference, memory.Global, memory.Active)
	stop := hindsight.Start(t.Context(), nil, func() hindsight.Models { return hindsight.Models{} })
	defer stop()
	for deadline := time.Now().Add(3 * time.Second); ; {
		if view, _ := hindsight.Read(); view.Problem == "model" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("service did not reach no-model state")
		}
		time.Sleep(10 * time.Millisecond)
	}
	request := httptest.NewRequest("POST", "/v1/realtime", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	session := realtimeSession{r: request}
	frame := `{"item":{"role":"user","content":[{"type":"input_text","text":"distance"}]}}`
	if sent := session.recallText("conversation.item.create", []byte(frame)); !strings.Contains(string(sent), kept.Text) {
		t.Fatalf("no local recall without engine: %s", sent)
	}
	session.retainText([]byte(`{"response":{"status":"completed","output":[{"role":"assistant","content":[{"type":"output_text","text":"5 km"}]}]}}`))
	if err := memory.Remove(kept.ID); err != nil {
		t.Fatal(err)
	}
	if sent := session.recallText("conversation.item.create", []byte(frame)); string(sent) != frame {
		t.Fatalf("deleted memory: %s", sent)
	}
}

func TestPanguMemorySearch(t *testing.T) {
	fresh(t)
	kept := panguSave(t, "Build with atlas", memory.Fact, memory.Global, memory.Active)
	var queries int
	useHindsight(t, func(ctx context.Context, method string, in hindsight.Input) (json.RawMessage, error) {
		queries++
		if method != "recall" || in.Query != "build" {
			t.Fatalf("unexpected request: %s %+v", method, in)
		}
		return json.RawMessage(`[{"bank":"personal","id":"fact-1","text":"Build with atlas.","type":"world","documentId":"doc-1"},{"bank":"personal","id":"fact-2","text":"Build using comet","type":"world","documentId":"doc-2"},{"bank":"personal","id":"fact-3","text":"build using comet!","type":"experience","documentId":"doc-3"},{"bank":"personal","id":"fact-4","text":"Other build","type":"observation","documentId":"doc-4"}]`), nil
	})
	handler := New().Handler()
	result, failed := memPost(t, handler, memorySearchTool, `{"query":"build","limit":2}`)
	if failed || !strings.Contains(result, kept.ID) || strings.Count(result, kept.Text) != 1 || !strings.Contains(result, "[盘古记忆] Build using comet") || strings.Contains(result, "Other build") {
		t.Fatalf("joint search: %s", result)
	}
	for _, args := range []string{`{}`, `{"query":"build","kind":"fact"}`, `{"query":"build","tags":["local"]}`} {
		if _, failed := memPost(t, handler, memorySearchTool, args); failed {
			t.Fatalf("local search: %s", args)
		}
	}
	if queries != 1 {
		t.Fatalf("engine queried %d times", queries)
	}
	useHindsight(t, func(context.Context, string, hindsight.Input) (json.RawMessage, error) {
		return nil, errors.New("offline")
	})
	if result, failed := memPost(t, handler, memorySearchTool, `{"query":"build"}`); failed || !strings.Contains(result, kept.ID) {
		t.Fatalf("local result lost: %s", result)
	}
}

func TestPanguSearchScopes(t *testing.T) {
	fresh(t)
	dir := gitRepo(t, t.TempDir(), "https://example.org/receipt.git")
	request := httptest.NewRequest("POST", "/", nil)
	request.RemoteAddr = "127.0.0.1:1234"
	project := hindsightScope(request, dir).Bank
	var last hindsight.Input
	useHindsight(t, func(ctx context.Context, method string, in hindsight.Input) (json.RawMessage, error) {
		last = in
		return json.RawMessage(`[{"bank":"personal","id":"fact-1","text":"Project records","type":"world","documentId":"doc-1"},{"bank":"personal","id":"fact-2","text":"project  records!","type":"world","documentId":"doc-2"},{"bank":"personal","id":"fact-3","text":"Hindsight page records","type":"experience","documentId":"doc-3"}]`), nil
	})
	handler := New().Handler()
	for scope, want := range map[string][]string{"global": {"personal"}, "project": {project}, "all": {"personal", project}} {
		got, failed := memPost(t, handler, memorySearchTool, `{"scope":"`+scope+`","query":"records"}`, MemoryCwdHeader, dir)
		if failed || got != "[盘古记忆] Project records\n[盘古记忆] Hindsight page records" || last.Bank != "" || !slices.Equal(last.Banks, want) {
			t.Fatalf("scope %s: %q %+v", scope, got, last)
		}
	}
	query := memory.Query{Text: "records", Status: memory.Active, Limit: 200}
	if got := PanguSearch(t.Context(), query, nil); len(got) != 2 || last.Bank != "all" {
		t.Fatalf("Library search: %v %+v", got, last)
	}
	got := PanguSearch(t.Context(), query, nil)
	want := []memory.RecallHit{
		{Bank: "personal", ID: "fact-1", Text: "Project records", Type: "world", DocumentID: "doc-1"},
		{Bank: "personal", ID: "fact-3", Text: "Hindsight page records", Type: "experience", DocumentID: "doc-3"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("recall metadata: %+v", got)
	}
	for _, status := range []string{memory.Candidate, memory.Archived, memory.Superseded} {
		query.Status = status
		if got := PanguSearch(t.Context(), query, nil); len(got) != 0 {
			t.Fatalf("%s: %v", status, got)
		}
	}
	query.Status = memory.Active
	query.Scopes = []string{"agent:codex"}
	if got := PanguSearch(t.Context(), query, nil); len(got) != 0 {
		t.Fatalf("agent-only search included project results: %v", got)
	}
}

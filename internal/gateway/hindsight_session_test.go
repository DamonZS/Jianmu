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
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/provider"
)

type hindsightProbe struct {
	prompts chan hindsight.Input
	retains chan hindsight.Input
}

func startHindsightProbe(t *testing.T) *hindsightProbe {
	t.Helper()
	hindsightLinks.Lock()
	hindsightLinks.m = map[string]hindsightLink{}
	hindsightLinks.Unlock()
	p := &hindsightProbe{prompts: make(chan hindsight.Input, 64), retains: make(chan hindsight.Input, 64)}
	useHindsight(t, func(ctx context.Context, method string, in hindsight.Input) (json.RawMessage, error) {
		switch method {
		case "prompt":
			p.prompts <- in
			return json.RawMessage(`""`), nil
		case "retain":
			p.retains <- in
			return json.RawMessage(`true`), nil
		}
		return nil, errors.New("unexpected hindsight method " + method)
	})
	return p
}

func (p *hindsightProbe) turn(t *testing.T, req *http.Request, proto provider.Protocol, body, reply string) hindsight.Input {
	t.Helper()
	w := httptest.NewRecorder()
	writer, _, finish := hindsightTurn(w, req, proto, []byte(body))
	if _, err := io.WriteString(writer, reply); err != nil {
		t.Fatal(err)
	}
	finish()
	select {
	case in := <-p.prompts:
		if reply != "" {
			select {
			case <-p.retains:
			case <-time.After(2 * time.Second):
				t.Fatal("missing hindsight retain")
			}
		}
		return in
	case <-time.After(2 * time.Second):
		t.Fatal("missing hindsight prompt")
		return hindsight.Input{}
	}
}

func panguRequest(headers ...string) *http.Request {
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.RemoteAddr = "127.0.0.1:40123"
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return req
}

func panguChatBody(extra string, messages ...string) string {
	return `{"model":"mock/test"` + extra + `,"messages":[` + strings.Join(messages, ",") + `]}`
}

func panguChatUser(text string) string {
	return `{"role":"user","content":` + strconv.Quote(text) + `}`
}

func panguChatAssistant(text string) string {
	return `{"role":"assistant","content":` + strconv.Quote(text) + `}`
}

func panguChatToolCall(id, name string) string {
	return `{"role":"assistant","content":null,"tool_calls":[{"id":` + strconv.Quote(id) + `,"type":"function","function":{"name":` + strconv.Quote(name) + `,"arguments":"{}"}}]}`
}

func panguChatToolResult(id, text string) string {
	return `{"role":"tool","tool_call_id":` + strconv.Quote(id) + `,"content":` + strconv.Quote(text) + `}`
}

func panguChatReply(text string) string {
	return `{"id":"c1","choices":[{"index":0,"message":{"role":"assistant","content":` + strconv.Quote(text) + `},"finish_reason":"stop"}]}`
}

func panguChatToolReply(id, name string) string {
	return `{"id":"c1","choices":[{"index":0,"message":` + panguChatToolCall(id, name) + `,"finish_reason":"tool_calls"}]}`
}

type panguProtocolCase struct {
	name      string
	proto     provider.Protocol
	body      func(...string) string
	user      func(string) string
	assistant func(string) string
	reply     func(string) string
}

func panguProtocols() []panguProtocolCase {
	q := strconv.Quote
	return []panguProtocolCase{
		{"chat", provider.Chat,
			func(msgs ...string) string {
				return `{"model":"mock/test","messages":[` + strings.Join(msgs, ",") + `]}`
			},
			func(s string) string { return `{"role":"user","content":` + q(s) + `}` },
			func(s string) string { return `{"role":"assistant","content":` + q(s) + `}` },
			func(s string) string {
				return `{"id":"c1","choices":[{"index":0,"message":{"role":"assistant","content":` + q(s) + `},"finish_reason":"stop"}]}`
			},
		},
		{"responses", provider.Responses,
			func(msgs ...string) string {
				return `{"model":"mock/test","input":[` + strings.Join(msgs, ",") + `]}`
			},
			func(s string) string {
				return `{"type":"message","role":"user","content":[{"type":"input_text","text":` + q(s) + `}]}`
			},
			func(s string) string {
				return `{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + q(s) + `}]}`
			},
			func(s string) string {
				return `{"id":"resp_1","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + q(s) + `}]}]}`
			},
		},
		{"messages", provider.Anthropic,
			func(msgs ...string) string {
				return `{"model":"mock/test","max_tokens":64,"messages":[` + strings.Join(msgs, ",") + `]}`
			},
			func(s string) string {
				return `{"role":"user","content":[{"type":"text","text":` + q(s) + `}]}`
			},
			func(s string) string {
				return `{"role":"assistant","content":[{"type":"text","text":` + q(s) + `}]}`
			},
			func(s string) string {
				return `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":` + q(s) + `}],"stop_reason":"end_turn"}`
			},
		},
	}
}

func TestHindsightNoHeaderTurnsKeepSession(t *testing.T) {
	for _, tc := range panguProtocols() {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			p := startHindsightProbe(t)
			req := panguRequest("Authorization", "Bearer pangu-no-header-"+tc.name)
			first := p.turn(t, req, tc.proto,
				tc.body(tc.user("hello")),
				tc.reply("Hi there!"))
			second := p.turn(t, req, tc.proto,
				tc.body(tc.user("hello"), tc.assistant("Hi there!"), tc.user("help me")),
				tc.reply("Sure."))
			third := p.turn(t, req, tc.proto,
				tc.body(tc.user("hello"), tc.assistant("Hi there!"), tc.user("help me"), tc.assistant("Sure."), tc.user("thanks")),
				tc.reply("Welcome."))
			if first.Session == "" || second.Session != first.Session || third.Session != first.Session {
				t.Fatalf("no-header turns lost the session: %q, %q, %q", first.Session, second.Session, third.Session)
			}
		})
	}
}

func TestHindsightSameGreetingStaysApart(t *testing.T) {
	fresh(t)
	p := startHindsightProbe(t)
	req := panguRequest("Authorization", "Bearer pangu-greeting")
	a := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hello")),
		panguChatReply("Hello, A."))
	b := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hello")),
		panguChatReply("Hello, B."))
	if a.Session == b.Session {
		t.Fatalf("two greetings shared a session: %q", a.Session)
	}
	a2 := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hello"), panguChatAssistant("Hello, A."), panguChatUser("next a")),
		panguChatReply("A done."))
	b2 := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hello"), panguChatAssistant("Hello, B."), panguChatUser("next b")),
		panguChatReply("B done."))
	if a2.Session != a.Session || b2.Session != b.Session || a2.Session == b2.Session {
		t.Fatalf("greeting continuations: a=%q a2=%q b=%q b2=%q", a.Session, a2.Session, b.Session, b2.Session)
	}

	// Identical first responses cannot distinguish two chats: they must not merge.
	x := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hi")),
		panguChatReply("Same reply."))
	y := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hi")),
		panguChatReply("Same reply."))
	x2 := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hi"), panguChatAssistant("Same reply."), panguChatUser("x next")),
		panguChatReply("x done."))
	y2 := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("hi"), panguChatAssistant("Same reply."), panguChatUser("y next")),
		panguChatReply("y done."))
	if x.Session == y.Session || x2.Session == y2.Session || x2.Session == x.Session || x2.Session == y.Session || y2.Session == x.Session || y2.Session == y.Session {
		t.Fatalf("identical greetings merged: x=%q x2=%q y=%q y2=%q", x.Session, x2.Session, y.Session, y2.Session)
	}
}

func TestHindsightReliableBodyIdentity(t *testing.T) {
	t.Run("prompt_cache_key is not a session", func(t *testing.T) {
		fresh(t)
		p := startHindsightProbe(t)
		req := panguRequest("Authorization", "Bearer pangu-cache-key")
		first := p.turn(t, req, provider.Chat,
			panguChatBody(`,"prompt_cache_key":"thread-1"`, panguChatUser("hello")),
			panguChatReply("Hi."))
		continuation := p.turn(t, req, provider.Chat,
			panguChatBody(`,"prompt_cache_key":"thread-1"`, panguChatUser("hello"), panguChatAssistant("Hi."), panguChatUser("next")),
			panguChatReply("Done."))
		sameKeyOther := p.turn(t, req, provider.Chat,
			panguChatBody(`,"prompt_cache_key":"thread-1"`, panguChatUser("another conversation")),
			panguChatReply("Sure."))
		otherKey := p.turn(t, req, provider.Chat,
			panguChatBody(`,"prompt_cache_key":"thread-2"`, panguChatUser("hello")),
			panguChatReply("Hi."))
		if first.Session == "" || continuation.Session != first.Session {
			t.Fatalf("history continuation lost the session: %q, %q", first.Session, continuation.Session)
		}
		if sameKeyOther.Session == first.Session || otherKey.Session == first.Session {
			t.Fatalf("prompt_cache_key bound sessions: first=%q same=%q other=%q", first.Session, sameKeyOther.Session, otherKey.Session)
		}
	})

	t.Run("client_metadata and metadata.user_id", func(t *testing.T) {
		fresh(t)
		p := startHindsightProbe(t)
		req := panguRequest("Authorization", "Bearer pangu-metadata")
		first := p.turn(t, req, provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-1"}`, panguChatUser("hello")),
			panguChatReply("Hi."))
		next := p.turn(t, req, provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-1"}`, panguChatUser("later")),
			panguChatReply("Sure."))
		other := p.turn(t, req, provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-2"}`, panguChatUser("hello")),
			panguChatReply("Hi."))
		if first.Session == "" || next.Session != first.Session || other.Session == first.Session {
			t.Fatalf("client_metadata sessions: %q, %q, %q", first.Session, next.Session, other.Session)
		}
		claude := p.turn(t, req, provider.Anthropic,
			`{"model":"mock/test","max_tokens":64,"metadata":{"user_id":"{\"device_id\":\"d\",\"session_id\":\"cc-1\"}"},"messages":[{"role":"user","content":[{"type":"text","text":"hello"}]}]}`,
			`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"Hi."}],"stop_reason":"end_turn"}`)
		claudeNext := p.turn(t, req, provider.Anthropic,
			`{"model":"mock/test","max_tokens":64,"metadata":{"user_id":"{\"device_id\":\"d\",\"session_id\":\"cc-1\"}"},"messages":[{"role":"user","content":[{"type":"text","text":"later"}]}]}`,
			`{"id":"msg_2","type":"message","role":"assistant","content":[{"type":"text","text":"Sure."}],"stop_reason":"end_turn"}`)
		if claude.Session != claudeNext.Session || claude.Session == first.Session {
			t.Fatalf("metadata.user_id session: %q, %q", claude.Session, claudeNext.Session)
		}
		legacy := p.turn(t, req, provider.Anthropic,
			`{"model":"mock/test","max_tokens":64,"metadata":{"user_id":"user_abc_account__session_legacy-1"},"messages":[{"role":"user","content":[{"type":"text","text":"hello"}]}]}`,
			`{"id":"msg_3","type":"message","role":"assistant","content":[{"type":"text","text":"Hi."}],"stop_reason":"end_turn"}`)
		legacyNext := p.turn(t, req, provider.Anthropic,
			`{"model":"mock/test","max_tokens":64,"metadata":{"user_id":"user_abc_account__session_legacy-1"},"messages":[{"role":"user","content":[{"type":"text","text":"later"}]}]}`,
			`{"id":"msg_4","type":"message","role":"assistant","content":[{"type":"text","text":"Sure."}],"stop_reason":"end_turn"}`)
		if legacy.Session != legacyNext.Session || legacy.Session == claude.Session {
			t.Fatalf("legacy metadata.user_id session: %q, %q", legacy.Session, legacyNext.Session)
		}
		device := `,"metadata":{"user_id":"{\"device_id\":\"d\"}"}`
		unboundA := p.turn(t, req, provider.Chat,
			panguChatBody(device, panguChatUser("one")), panguChatReply("R1."))
		unboundB := p.turn(t, req, provider.Chat,
			panguChatBody(device, panguChatUser("two")), panguChatReply("R2."))
		if unboundA.Session == unboundB.Session {
			t.Fatalf("metadata without session_id bound: %q", unboundA.Session)
		}
	})

	t.Run("header wins and stays scoped", func(t *testing.T) {
		fresh(t)
		p := startHindsightProbe(t)
		req := panguRequest(SessionHeader, "header-1", "Authorization", "Bearer pangu-header")
		one := p.turn(t, req, provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-1"},"prompt_cache_key":"thread-1"`, panguChatUser("hello")),
			panguChatReply("Hi."))
		two := p.turn(t, req, provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-2"},"prompt_cache_key":"thread-2"`, panguChatUser("later")),
			panguChatReply("Sure."))
		if one.Session == "" || two.Session != one.Session {
			t.Fatalf("header did not win: %q, %q", one.Session, two.Session)
		}
		otherAgent := p.turn(t, panguRequest(SessionHeader, "header-1", "Authorization", "Bearer pangu-header", "User-Agent", "claude-cli/2.1.0"), provider.Chat,
			panguChatBody("", panguChatUser("hello")), panguChatReply("Hi."))
		otherKey := p.turn(t, panguRequest(SessionHeader, "header-1", "Authorization", "Bearer pangu-other-key"), provider.Chat,
			panguChatBody("", panguChatUser("hello")), panguChatReply("Hi."))
		noHeader := p.turn(t, panguRequest("Authorization", "Bearer pangu-header"), provider.Chat,
			panguChatBody(`,"client_metadata":{"session_id":"ws-1"}`, panguChatUser("hello")), panguChatReply("Hi."))
		if otherAgent.Session == one.Session || otherKey.Session == one.Session || noHeader.Session == one.Session {
			t.Fatalf("header crossed scope: one=%q other-agent=%q other-key=%q no-header=%q", one.Session, otherAgent.Session, otherKey.Session, noHeader.Session)
		}
	})
}

func TestHindsightToolTurnKeepsSession(t *testing.T) {
	fresh(t)
	p := startHindsightProbe(t)
	req := panguRequest("Authorization", "Bearer pangu-tool")
	first := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("find the file")),
		panguChatToolReply("call_1", "read_file"))
	second := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("find the file"), panguChatToolCall("call_1", "read_file"), panguChatToolResult("call_1", "contents")),
		panguChatReply("Found it."))
	third := p.turn(t, req, provider.Chat,
		panguChatBody("", panguChatUser("find the file"), panguChatToolCall("call_1", "read_file"), panguChatToolResult("call_1", "contents"), panguChatAssistant("Found it."), panguChatUser("thanks")),
		panguChatReply("Welcome."))
	if first.Session == "" || second.Session != first.Session || third.Session != first.Session {
		t.Fatalf("tool turns lost the session: %q, %q, %q", first.Session, second.Session, third.Session)
	}
}

func TestHindsightStreamedTurnKeepsSession(t *testing.T) {
	fresh(t)
	p := startHindsightProbe(t)
	req := panguRequest("Authorization", "Bearer pangu-stream")
	stream := sse(
		`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"Hi there!"}}]}`,
		`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		"data: [DONE]",
	)
	first := p.turn(t, req, provider.Chat,
		panguChatBody(`,"stream":true`, panguChatUser("hello")),
		stream)
	second := p.turn(t, req, provider.Chat,
		panguChatBody(`,"stream":true`, panguChatUser("hello"), panguChatAssistant("Hi there!"), panguChatUser("next")),
		stream)
	if first.Session == "" || second.Session != first.Session {
		t.Fatalf("streamed turns lost the session: %q, %q", first.Session, second.Session)
	}
}

func TestHindsightSessionIsolation(t *testing.T) {
	fresh(t)
	p := startHindsightProbe(t)

	codex := p.turn(t, panguRequest("Authorization", "Bearer pangu-agent-isolation", "User-Agent", "codex_cli_rs/0.1"), provider.Chat,
		panguChatBody("", panguChatUser("hello")), panguChatReply("Hi."))
	claude := p.turn(t, panguRequest("Authorization", "Bearer pangu-agent-isolation", "User-Agent", "claude-cli/2.1.0"), provider.Chat,
		panguChatBody("", panguChatUser("hello")), panguChatReply("Hi."))
	if codex.Session == claude.Session {
		t.Fatal("agents shared a session")
	}

	keyA := p.turn(t, panguRequest("Authorization", "Bearer pangu-key-a"), provider.Chat,
		panguChatBody("", panguChatUser("secret a")), panguChatReply("A."))
	keyANext := p.turn(t, panguRequest("Authorization", "Bearer pangu-key-a"), provider.Chat,
		panguChatBody("", panguChatUser("secret a"), panguChatAssistant("A."), panguChatUser("next a")), panguChatReply("A2."))
	keyB := p.turn(t, panguRequest("Authorization", "Bearer pangu-key-b"), provider.Chat,
		panguChatBody("", panguChatUser("secret a")), panguChatReply("A."))
	if keyA.Session == keyB.Session || keyANext.Session != keyA.Session {
		t.Fatalf("credentials shared a session: %q %q %q", keyA.Session, keyB.Session, keyANext.Session)
	}

	remoteA := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	remoteA.RemoteAddr = "192.0.2.1:5000"
	remoteB := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	remoteB.RemoteAddr = "192.0.2.2:5000"
	guestA := p.turn(t, remoteA, provider.Chat,
		panguChatBody("", panguChatUser("guest hello")), panguChatReply("Hi guest."))
	guestANext := p.turn(t, remoteA, provider.Chat,
		panguChatBody("", panguChatUser("guest hello"), panguChatAssistant("Hi guest."), panguChatUser("next")), panguChatReply("Done."))
	guestB := p.turn(t, remoteB, provider.Chat,
		panguChatBody("", panguChatUser("guest hello")), panguChatReply("Hi guest."))
	if guestA.Session == "" || guestANext.Session != guestA.Session || guestA.Session == guestB.Session {
		t.Fatalf("shared guests merged: %q %q %q", guestA.Session, guestANext.Session, guestB.Session)
	}

	dirA := gitRepo(t, t.TempDir(), "https://example.org/a.git")
	dirB := gitRepo(t, t.TempDir(), "https://example.org/b.git")
	project := func(dir string, turns ...string) string {
		body := panguChatBody("", turns...)
		return strings.Replace(body, `"messages":[`, `"messages":[{"role":"system","content":`+strconv.Quote("CWD: "+dir)+`},`, 1)
	}
	projA := p.turn(t, panguRequest("Authorization", "Bearer pangu-project"), provider.Chat,
		project(dirA, panguChatUser("project hello")), panguChatReply("Hi project."))
	projANext := p.turn(t, panguRequest("Authorization", "Bearer pangu-project"), provider.Chat,
		project(dirA, panguChatUser("project hello"), panguChatAssistant("Hi project."), panguChatUser("next")), panguChatReply("Done."))
	projB := p.turn(t, panguRequest("Authorization", "Bearer pangu-project"), provider.Chat,
		project(dirB, panguChatUser("project hello")), panguChatReply("Hi project."))
	if projA.Session == "" || projANext.Session != projA.Session || projA.Session == projB.Session {
		t.Fatalf("projects shared a session: %q %q %q", projA.Session, projANext.Session, projB.Session)
	}
}

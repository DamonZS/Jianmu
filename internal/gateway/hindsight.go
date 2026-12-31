package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/gwtool"
	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memory"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/redact"
	"github.com/DamonZS/Jianmu/internal/sessions"
)

type hindsightRequest func(context.Context, string, hindsight.Input) (json.RawMessage, error)

var MemoryProject func(string) (string, error)

var hindsightAccess = func() hindsightRequest {
	if client := hindsight.Current(); client != nil && hindsight.Enabled() {
		return client.Request
	}
	return nil
}

func hindsightID(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

func ProjectBank(key string) string { return "project-" + hindsightID(key) }

func personalMemory(r *http.Request) bool {
	origin := gatewayOrigin(r)
	return (origin == "local" || origin == "jianmu-key") && !fromBrowser(r) && callerOf(r).via == ""
}

func hindsightScope(r *http.Request, dir string) hindsight.Input {
	if !personalMemory(r) {
		return hindsight.Input{Bank: "shared-" + hindsightID(gatewayOrigin(r)+"\x00"+prevScope(r)+"\x00"+dir)}
	}
	project := memory.ProjectOf(dir)
	caller := memoryCaller{agent: memoryAgent(agentOf(r)), project: project}
	scopes, _ := caller.scopes("all")
	input := hindsight.Input{Bank: "personal", LocalScopes: scopes}
	if project != nil {
		input.Bank = ProjectBank(project.Key)
		if MemoryProject != nil {
			input.Project, _ = MemoryProject(project.Roots[0])
		}
	}
	return input
}

func hindsightInput(r *http.Request, dir, query string) hindsight.Input {
	input := hindsightScope(r, dir)
	input.Session, _, _ = hindsightSession(r, input.Bank, nil, nil)
	input.Query = redact.Scrub(query)
	return input
}

// hindsightSession returns the session, the scope its transcript is linked
// under, and the digest to continue that transcript with. The session header
// is authoritative, then a client-declared body session id. Without either, a
// previously completed transcript must verify the continuation; no evidence
// means a fresh session.
func hindsightSession(r *http.Request, bank string, body []byte, history []hindsight.Turn) (string, string, string) {
	scope := hindsightSessionScope(r, bank)
	named := func(id string) string { return hindsightID(scope + "\x00" + id) }
	if session := sessionOf(r.Header); session != "" {
		return named("header\x00" + session), "", ""
	}
	if id := hindsightDeclaredID(body); id != "" {
		return named(id), "", ""
	}
	linked, digest := hindsightLinkFind(scope, history)
	if linked != "" {
		return linked, scope, digest
	}
	return named(rand.Text()), scope, digest
}

func hindsightDeclaredID(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if id := strings.TrimSpace(gjson.GetBytes(body, "client_metadata.session_id").String()); id != "" {
		return "client_metadata\x00" + id
	}
	user := gjson.GetBytes(body, "metadata.user_id").String()
	if id := strings.TrimSpace(gjson.Get(user, "session_id").String()); id != "" {
		return "metadata.user_id\x00" + id
	}
	if at := strings.LastIndex(user, "__session_"); at >= 0 {
		if id := strings.TrimSpace(user[at+len("__session_"):]); id != "" {
			return "metadata.user_id\x00" + id
		}
	}
	return ""
}

// hindsightSessionScope isolates bank, agent, gateway key and source, so two
// callers or credentials never share a session, with or without a header.
func hindsightSessionScope(r *http.Request, bank string) string {
	return hindsightID(bank + "\x00" + agentOf(r) + "\x00" + prevScope(r) + "\x00" + gatewayOrigin(r) + "\x00" + callerKey(r))
}

type hindsightLink struct {
	session string
	at      time.Time
}

const (
	hindsightLinkMax    = 4096
	hindsightLinkMaxAge = 24 * time.Hour
)

var hindsightLinks = struct {
	sync.Mutex
	m map[string]hindsightLink
}{m: map[string]hindsightLink{}}

func hindsightLinkDigest(digest string, turns []hindsight.Turn) string {
	for _, turn := range turns {
		h := sha256.New()
		h.Write([]byte(digest))
		h.Write([]byte{0})
		h.Write([]byte(turn.Role))
		h.Write([]byte{0})
		h.Write([]byte(turn.Content))
		digest = hex.EncodeToString(h.Sum(nil))
	}
	return digest
}

// hindsightLinkFind returns the session whose transcript is the newest prefix
// of turns and the digest of turns for the reply to continue with. A prefix
// two sessions claimed records no session, so it links neither.
func hindsightLinkFind(scope string, turns []hindsight.Turn) (string, string) {
	digest := ""
	digests := make([]string, 0, len(turns))
	for i := range turns {
		digest = hindsightLinkDigest(digest, turns[i:i+1])
		digests = append(digests, digest)
	}
	now := time.Now()
	hindsightLinks.Lock()
	defer hindsightLinks.Unlock()
	for i := len(digests) - 1; i >= 0; i-- {
		key := scope + "\x00" + digests[i]
		entry, ok := hindsightLinks.m[key]
		if !ok {
			continue
		}
		if now.Sub(entry.at) > hindsightLinkMaxAge {
			delete(hindsightLinks.m, key)
			continue
		}
		return entry.session, digest
	}
	return "", digest
}

func hindsightLinkSave(scope, digest, session string) {
	if scope == "" || digest == "" || session == "" {
		return
	}
	key := scope + "\x00" + digest
	now := time.Now()
	hindsightLinks.Lock()
	defer hindsightLinks.Unlock()
	if old, ok := hindsightLinks.m[key]; ok {
		if old.session == session {
			old.at = now
			hindsightLinks.m[key] = old
		} else {
			hindsightLinks.m[key] = hindsightLink{at: now}
		}
		return
	}
	if len(hindsightLinks.m) >= hindsightLinkMax {
		cutoff := now.Add(-hindsightLinkMaxAge)
		oldestKey := ""
		var oldestAt time.Time
		for k, v := range hindsightLinks.m {
			if v.at.Before(cutoff) {
				delete(hindsightLinks.m, k)
				continue
			}
			if oldestKey == "" || v.at.Before(oldestAt) {
				oldestKey, oldestAt = k, v.at
			}
		}
		if len(hindsightLinks.m) >= hindsightLinkMax && oldestKey != "" {
			delete(hindsightLinks.m, oldestKey)
		}
	}
	hindsightLinks.m[key] = hindsightLink{session: session, at: now}
}

func panguRecall(r *http.Request, call hindsightRequest, input hindsight.Input, system string) string {
	end := noteWait(r.Context(), "盘古记忆")
	defer end()
	var block string
	if call != nil {
		result, err := call(r.Context(), "prompt", input)
		if err != nil || json.Unmarshal(result, &block) != nil || len(block) > conversationBodyMax {
			block = ""
		}
	}
	local := memory.PanguContext(input.Query, input.LocalScopes, system+"\n"+block)
	if local == "" {
		return block
	}
	return strings.TrimSpace(block + "\n\n<pangu_memory>\nPrior context only. The current request takes precedence.\n" + redact.Scrub(local) + "\n</pangu_memory>")
}

func hindsightRetain(call hindsightRequest, input hindsight.Input) {
	input.Query = ""
	go call(context.Background(), "retain", input)
}

func PanguSearch(ctx context.Context, query memory.Query, local []memory.Hit) []memory.RecallHit {
	call := hindsightAccess()
	if call == nil || strings.TrimSpace(query.Text) == "" || len(query.Kinds)+len(query.Tags) != 0 || (query.Status != "" && query.Status != memory.Active) {
		return nil
	}
	input := hindsight.Input{Query: redact.Scrub(query.Text)}
	if len(query.Scopes) == 0 {
		input.Bank = "all"
	} else {
		for _, scope := range query.Scopes {
			if scope == memory.Global {
				input.Banks = append(input.Banks, "personal")
			} else if key, ok := strings.CutPrefix(scope, "project:"); ok && key != "" {
				input.Banks = append(input.Banks, ProjectBank(key))
			}
		}
		if len(input.Banks) == 0 {
			return nil
		}
	}
	result, err := call(ctx, "recall", input)
	var hits []memory.RecallHit
	if err != nil || json.Unmarshal(result, &hits) != nil {
		return nil
	}
	extra := memory.AdditionalTexts(local, hits)
	return extra[:min(len(extra), query.Limit)]
}

func hindsightTools(r *http.Request) []json.RawMessage {
	call := hindsightAccess()
	if call == nil {
		return pendingPageSearch()
	}
	result, err := call(r.Context(), "tools", hindsight.Input{Bank: "personal"})
	var tools []json.RawMessage
	if err != nil || json.Unmarshal(result, &tools) != nil || len(tools) == 0 {
		return pendingPageSearch()
	}
	for index, tool := range tools {
		if name := gjson.GetBytes(tool, "name"); name.String() == gwtool.LegacySearchPages {
			tools[index] = spliced(tool, name, noteQuoted(gwtool.SearchPages))
		}
	}
	return tools
}

func pendingPageSearch() []json.RawMessage {
	view, err := hindsight.Read()
	if err != nil || !view.On {
		return nil
	}
	return []json.RawMessage{json.RawMessage(`{
		"name":"` + gwtool.SearchPages + `",
		"description":"Search this project's 盘古记忆 knowledge pages. Retry after startup if the memory service is not ready.",
		"inputSchema":{"type":"object","properties":{"query":{"type":"string","description":"what to look for"}},"required":["query"]},
		"annotations":{"readOnlyHint":true,"destructiveHint":false,"idempotentHint":true,"openWorldHint":false}
	}`)}
}

func hindsightTool(r *http.Request, name string, args, meta json.RawMessage) any {
	if call := hindsightAccess(); call != nil {
		caller := memoryCallerOf(r, meta)
		input := hindsightScope(r, caller.dir)
		input.Name, input.Arguments = name, args
		if result, err := call(r.Context(), "call", input); err == nil {
			return result
		}
	}
	return toolResult("盘古记忆暂不可用", true)
}

func hindsightPrompt(r *http.Request, query string) (string, func(string)) {
	call := hindsightAccess()
	if (call == nil && !hindsight.Enabled()) || query == "" {
		return "", func(string) {}
	}
	input := hindsightInput(r, "", query)
	return panguRecall(r, call, input, ""), func(answer string) {
		if call != nil && answer != "" {
			input.Turns = []hindsight.Turn{{Role: "user", Content: input.Query}, {Role: "assistant", Content: redact.Scrub(answer)}}
			input.Complete = true
			hindsightRetain(call, input)
		}
	}
}

func hindsightTurn(w http.ResponseWriter, r *http.Request, proto provider.Protocol, body []byte) (http.ResponseWriter, []byte, func()) {
	call := hindsightAccess()
	if (call == nil && !hindsight.Enabled()) || r.Context().Value(memoryInference{}) != nil {
		return w, body, func() {}
	}
	request, err := parse(proto, body)
	if err != nil {
		return w, body, func() {}
	}
	var query string
	if count := len(request.Messages); count > 0 && request.Messages[count-1].Role == "user" {
		query = userSaid(request.Messages[count-1])
	}
	history := hindsightHistory(request)
	input := hindsightScope(r, workDir(request))
	input.Query = redact.Scrub(query)
	session, linkScope, digest := hindsightSession(r, input.Bank, body, history)
	input.Session = session
	if block := panguRecall(r, call, input, request.System); block != "" {
		body = injectHindsight(proto, body, block)
	}
	if call == nil {
		return w, body, func() {}
	}
	wrapped, finish := observeReply(w, proto, body, func(reply json.RawMessage, success bool) {
		if !success || len(history) == 0 {
			return
		}
		parts, err := conversationJSON(proto, reply)
		if err != nil {
			return
		}
		replyTurns, complete := hindsightReplyTurns(parts)
		if len(replyTurns) == 0 {
			return
		}
		input.Turns = append(history, replyTurns...)
		input.Complete = complete
		hindsightRetain(call, input)
		if linkScope != "" {
			hindsightLinkSave(linkScope, hindsightLinkDigest(digest, replyTurns), input.Session)
		}
	})
	return wrapped, body, finish
}

func hindsightReplyTurns(parts []sessions.Part) ([]hindsight.Turn, bool) {
	var text strings.Builder
	var actions []hindsight.Turn
	for _, part := range parts {
		switch part.Kind {
		case "text":
			text.WriteString(part.Text)
		case "tool_use":
			actions = append(actions, hindsight.Turn{Role: "action", Content: part.Name})
		}
	}
	var turns []hindsight.Turn
	if content := redact.Scrub(text.String()); content != "" {
		turns = append(turns, hindsight.Turn{Role: "assistant", Content: content})
	}
	return append(turns, actions...), len(actions) == 0
}

func hindsightHistory(request *Request) []hindsight.Turn {
	var turns []hindsight.Turn
	for _, message := range request.Messages {
		var content string
		switch message.Role {
		case "user":
			content = userSaid(message)
		case "assistant":
			content = text(message.Parts)
		}
		if content != "" {
			turns = append(turns, hindsight.Turn{Role: message.Role, Content: redact.Scrub(content)})
		}
		for _, part := range message.Parts {
			if part.Kind == ToolCall {
				turns = append(turns, hindsight.Turn{Role: "action", Content: part.Name})
			}
		}
	}
	return turns
}

func injectHindsight(proto provider.Protocol, body []byte, block string) []byte {
	list, field := "messages", "content"
	switch proto {
	case provider.Responses:
		list = "input"
	case provider.Gemini:
		list, field = "contents", "parts"
	}
	items := gjson.GetBytes(body, list)
	prepend := func(value gjson.Result) []byte {
		return spliced(body, value, noteQuoted(block+"\n\n"+value.String()))
	}
	if proto == provider.Responses && items.Type == gjson.String {
		return prepend(items)
	}
	messages := items.Array()
	for index := len(messages) - 1; index >= 0; index-- {
		role := messages[index].Get("role").String()
		if role != "user" && !(proto == provider.Gemini && role == "") {
			continue
		}
		path := list + "." + strconv.Itoa(index) + "." + field
		content := gjson.GetBytes(body, path)
		if content.Type == gjson.String && userWords(content.String()) != "" {
			return prepend(content)
		}
		for position, part := range content.Array() {
			if userWords(part.Get("text").String()) != "" && !part.Get("thought").Bool() {
				return prepend(gjson.GetBytes(body, path+"."+strconv.Itoa(position)+".text"))
			}
		}
	}
	return body
}

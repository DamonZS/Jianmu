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

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memory"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/redact"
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
	session := sessionOf(r.Header)
	if session == "" {
		session = rand.Text()
	}
	input.Session = hindsightID(input.Bank + "\x00" + agentOf(r) + "\x00" + session)
	input.Query = redact.Scrub(query)
	return input
}

func panguRecall(r *http.Request, call hindsightRequest, input hindsight.Input, system string) string {
	end := noteWait(r.Context(), "jianmu")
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
		return nil
	}
	result, err := call(r.Context(), "tools", hindsight.Input{Bank: "personal"})
	if err != nil {
		return nil
	}
	var tools []json.RawMessage
	if json.Unmarshal(result, &tools) != nil {
		return nil
	}
	return tools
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
	return toolResult("jianmu memory is unavailable", true)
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
	input := hindsightInput(r, workDir(request), query)
	if block := panguRecall(r, call, input, request.System); block != "" {
		body = injectHindsight(proto, body, block)
	}
	if call == nil {
		return w, body, func() {}
	}
	wrapped, finish := observeReply(w, proto, body, func(reply json.RawMessage, success bool) {
		if !success {
			return
		}
		parts, err := conversationJSON(proto, reply)
		if err != nil {
			return
		}
		input.Turns = hindsightHistory(request)
		before := len(input.Turns)
		if before == 0 {
			return
		}
		input.Complete = true
		for _, part := range parts {
			switch part.Kind {
			case "text":
				input.Turns = append(input.Turns, hindsight.Turn{Role: "assistant", Content: redact.Scrub(part.Text)})
			case "tool_use":
				input.Turns = append(input.Turns, hindsight.Turn{Role: "action", Content: part.Name})
				input.Complete = false
			}
		}
		if len(input.Turns) > before {
			hindsightRetain(call, input)
		}
	})
	return wrapped, body, finish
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

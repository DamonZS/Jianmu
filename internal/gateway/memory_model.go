package gateway

import (
	"cmp"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/lazyre"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/routes"
	"github.com/DamonZS/Jianmu/internal/settings"
)

func AutomaticMemory() hindsight.Models {
	type option struct {
		entry       *provider.Entry
		cost, delay float64
	}
	type measured struct {
		index     int
		ttft, tps float64
	}
	var options []option
	var seen []measured
	var paces []float64
	now, at, set := time.Now(), priceClock(), settings.Shared()
	entries := provider.Served()
	for index := range entries {
		entry := &entries[index]
		if !entry.ChatCandidate() || entry.Model == provider.CodexAutoReview {
			continue
		}
		if len(entry.Inputs) > 0 && !slices.Contains(entry.Inputs, "text") || len(entry.Outputs) > 0 && !slices.Contains(entry.Outputs, "text") {
			continue
		}
		position := len(options)
		for _, seat := range perKey(entry.Provider, entry.Model, provider.Chat) {
			if _, resting := restingOf(seat); resting || !seat.full(now).IsZero() {
				continue
			}
			if len(options) == position {
				cost := math.Inf(1)
				if price, known := entry.Provider.PriceAt(set, entry.Model, at); known {
					price = price.In(at)
					cost = price.Input + price.Output
				}
				options = append(options, option{entry, cost, math.Inf(1)})
			}
			if ttft, tps := speedOf(seat, now); ttft > 0 {
				seen = append(seen, measured{position, ttft, tps})
				if tps > 0 {
					paces = append(paces, tps)
				}
			}
		}
	}
	if len(options) == 0 {
		return hindsight.Models{}
	}
	var mid float64
	if len(paces) > 0 {
		slices.Sort(paces)
		mid = paces[len(paces)/2]
	}
	for _, item := range seen {
		candidate := &options[item.index]
		candidate.delay = min(candidate.delay, routes.Estimate(item.ttft, item.tps, mid))
	}
	fastest := slices.MinFunc(options, func(left, right option) int { return cmp.Compare(left.delay, right.delay) })
	slices.SortStableFunc(options, func(left, right option) int {
		return cmp.Or(cmp.Compare(left.cost, right.cost), cmp.Compare(left.delay, right.delay))
	})
	var priced []provider.Entry
	for _, candidate := range options {
		if math.IsInf(candidate.cost, 1) {
			break
		}
		priced = append(priced, *candidate.entry)
	}
	strong := cmp.Or(provider.StrongestModel(set, priced), options[0].entry.ID)
	return hindsight.Models{Fastest: fastest.entry.ID, Extract: options[0].entry.ID, Consolidate: strong, Reflect: strong}
}

type memoryInference struct{}

type memoryRun struct {
	models     hindsight.Models
	smartMerge bool
	kind       string
	cacheKey   string
}

func MemoryInference(ctx context.Context, model string, tidy bool) context.Context {
	kind := "pangu_learn"
	if tidy {
		kind = "pangu_tidy"
	}
	return context.WithValue(ctx, memoryInference{}, &memoryRun{models: hindsight.Models{Extract: model}, kind: kind})
}

func (run *memoryRun) request(from provider.Protocol, body []byte) ([]byte, string) {
	models := run.models
	task := gjson.GetBytes(body, "jianmu_task").String()
	model := models.Extract
	light := false
	switch task {
	case "retain":
		run.kind, light = "pangu_retain", true
	case "consolidation":
		run.kind = "pangu_consolidate"
		if memoryDedup(body) {
			run.kind, light = "pangu_dedup", true
		} else if run.smartMerge && simpleConsolidation(body) {
			light = true
		} else {
			model = models.Consolidate
		}
	case "page":
		run.kind, model = "pangu_page", models.Consolidate
	case "reflect":
		run.kind, model = "pangu_reflect", models.Reflect
	}
	prefix := gjson.GetBytes(body, "system").String()
	if from == provider.Responses {
		prefix = gjson.GetBytes(body, "instructions").String()
	} else if from == provider.Chat && gjson.GetBytes(body, "messages.0.role").String() == "system" {
		system := gjson.GetBytes(body, "messages.0.content")
		prefix = system.String()
		if system.Type == gjson.String && (task == "page" || task == "reflect") {
			body, prefix = memoryToolPrefix(body, system)
		}
	}
	if run.kind != "" && prefix != "" {
		run.cacheKey = hindsightID(run.kind + "\x00" + prefix)
	}
	body = withoutFields(body, "jianmu_task")
	if from == provider.Chat {
		body = memoryChatRequest(body, model, light)
	}
	return withModel(body, model), model
}

func memoryToolPrefix(body []byte, system gjson.Result) ([]byte, string) {
	const tools = "\n\n## Functions\n\nYou act by calling these functions:\n\n"
	text := system.String()
	bank := strings.Index(text, "\n\n## Memory Bank: ")
	functions := strings.LastIndex(text, tools)
	if bank <= 0 || functions <= bank {
		return body, text
	}
	schema := text[functions+len(tools):]
	if !strings.HasPrefix(schema, "[") || !gjson.Valid(schema) {
		return body, text
	}
	prefix := text[:bank] + text[functions:]
	return spliced(body, system, noteQuoted(prefix+text[bank:functions])), prefix
}

var changedFact = lazyre.New(`(?i)\b(not|no|never|instead|replace[ds]?|formerly|revert\w*|changed?|correction|deprecated|supersede[ds]?|conflict\w*|nicht|kein|statt)\b|改[为為]|不再|不要|取消|废弃|禁[止用]|更正|取代|而非|[冲衝]突|矛盾|撤销|廃止|変更`)

func simpleConsolidation(body []byte) bool {
	input := gjson.GetBytes(body, "messages.1.content").String()
	_, data, ok := strings.Cut(input, "## INPUT\n\n### New facts\n\n")
	if !ok || strings.Contains(input, "## CAPACITY CONSTRAINT") {
		return false
	}
	facts, existing, ok := strings.Cut(data, "\n\n### Existing observations\n\n")
	existing = strings.TrimSuffix(strings.TrimSpace(existing), "\n\nReturn valid json only.")
	return ok && existing == "[]" && strings.HasPrefix(facts, "[F1] ") && !strings.Contains(facts, "\n") && !changedFact.MatchString(facts)
}

func memoryDedup(body []byte) bool {
	if schema := gjson.GetBytes(body, "response_format.json_schema.schema"); schema.Exists() {
		return schema.Get("title").String() == "_DedupDecision"
	}
	message := strings.TrimSpace(gjson.GetBytes(body, "messages.0.content").String())
	_, text, _ := strings.Cut(message, "\n")
	schema, _, _ := strings.Cut(text, "\n")
	return gjson.Get(schema, "title").String() == "_DedupDecision"
}

func memoryChatRequest(body []byte, model string, light bool) []byte {
	if !gjson.GetBytes(body, "stream").Exists() {
		body = withFields(body, map[string]any{"stream": false})
	}
	if !light || namesReasoning(provider.Chat, body) {
		return body
	}
	if deepseekModel(model) {
		return thinkingOffUnlessAsked(body)
	}
	return withFixedEffort(provider.Chat, body, leastEffort(model))
}

func memoryChatCompletion(reader io.Reader, model string) ([]byte, error) {
	var reply collector
	var decoder chatDecoder
	var done bool
	err := readSSE(reader, func(_, data string) error {
		if data == "[DONE]" {
			done = true
		}
		return decoder.decode(data, reply.add)
	})
	if err != nil {
		return nil, err
	}
	if reply.err != "" {
		return nil, errors.New(reply.err)
	}
	if !done && reply.res.Stop == "" {
		return nil, errEndedShort
	}
	return renderChat(reply.finish(), model), nil
}

func (s *Server) hindsightModel(cfg hindsight.Config) http.Handler {
	gateway := s.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || callerKey(r) != TokenFor("hindsight") || fromBrowser(r) {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/v1/systemone":
			if !cfg.LocalDecision {
				http.NotFound(w, r)
				return
			}
			memorySystemOne(w, r, hindsight.Current().Decide)
			return
		case "/v1/decisions":
			memoryDecision(w, r)
			return
		case "/v1/chat/completions", "/v1/responses":
		default:
			http.NotFound(w, r)
			return
		}
		run := &memoryRun{models: cfg.Models(AutomaticMemory), smartMerge: cfg.Model == "" && cfg.ConsolidateModel == "" && !cfg.Fastest}
		ctx := context.WithValue(r.Context(), memoryInference{}, run)
		gateway.ServeHTTP(w, r.WithContext(ctx))
	})
}

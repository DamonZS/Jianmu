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

func MemoryInference(ctx context.Context, model string) context.Context {
	return context.WithValue(ctx, memoryInference{}, hindsight.Models{Extract: model})
}

func memoryRequest(models hindsight.Models, from provider.Protocol, body []byte) ([]byte, string) {
	task := gjson.GetBytes(body, "jianmu_task").String()
	model := models.Extract
	light := task == "retain"
	switch task {
	case "consolidation":
		light = memoryDedup(body)
		if !light {
			model = models.Consolidate
		}
	case "reflect":
		_, query, _ := strings.Cut(gjson.GetBytes(body, "messages.1.content").String(), "\n\n")
		light = strings.HasPrefix(query, "A developer is starting a coding session in this repository with this goal:\n\n<goal>\n")
		if !light {
			model = models.Reflect
		}
	}
	body = withoutFields(body, "jianmu_task")
	if from == provider.Chat {
		body = memoryChatRequest(body, model, light)
	}
	return withModel(body, model), model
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
		if r.Method != http.MethodPost || (r.URL.Path != "/v1/chat/completions" && r.URL.Path != "/v1/responses") || callerKey(r) != TokenFor("hindsight") || fromBrowser(r) {
			http.NotFound(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), memoryInference{}, cfg.Models(AutomaticMemory))
		gateway.ServeHTTP(w, r.WithContext(ctx))
	})
}

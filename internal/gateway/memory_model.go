package gateway

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/routes"
)

func AutoMemory() string {
	type measured struct {
		id        string
		ttft, tps float64
	}
	var seen []measured
	var paces []float64
	var first string
	now := time.Now()
	for _, entry := range provider.Served() {
		if entry.Group != "" || entry.Model == provider.CodexAutoReview {
			continue
		}
		if len(entry.Inputs) > 0 && !slices.Contains(entry.Inputs, "text") || len(entry.Outputs) > 0 && !slices.Contains(entry.Outputs, "text") {
			continue
		}
		for _, seat := range perKey(entry.Provider, entry.Model, provider.Chat) {
			if _, resting := restingOf(seat); resting || !seat.full(now).IsZero() {
				continue
			}
			if first == "" {
				first = entry.ID
			}
			if ttft, tps := speedOf(seat, now); ttft > 0 {
				seen = append(seen, measured{entry.ID, ttft, tps})
				if tps > 0 {
					paces = append(paces, tps)
				}
			}
		}
	}
	var mid, best float64
	if len(paces) > 0 {
		slices.Sort(paces)
		mid = paces[len(paces)/2]
	}
	for _, item := range seen {
		if estimate := routes.Estimate(item.ttft, item.tps, mid); best == 0 || estimate < best {
			first, best = item.id, estimate
		}
	}
	return first
}

type memoryInference struct{}

func MemoryInference(ctx context.Context, model string) context.Context {
	return context.WithValue(ctx, memoryInference{}, model)
}

func (s *Server) hindsightModel(selected string) http.Handler {
	gateway := s.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || (r.URL.Path != "/v1/chat/completions" && r.URL.Path != "/v1/responses") || callerKey(r) != TokenFor("hindsight") || fromBrowser(r) {
			http.NotFound(w, r)
			return
		}
		model := selected
		if model == "" {
			model = AutoMemory()
		}
		if model == "" {
			writeError(w, provider.Chat, http.StatusServiceUnavailable, "no model for Hindsight")
			return
		}
		gateway.ServeHTTP(w, r.WithContext(MemoryInference(r.Context(), model)))
	})
}

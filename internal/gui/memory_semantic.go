package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memembed"
	"github.com/DamonZS/Jianmu/internal/memory"
)

// keepEmbedding reads new memories for search by meaning while the
// backend runs, when it is switched on (memembed.Keep).
func keepEmbedding(ctx context.Context) { memembed.Keep(ctx, time.Minute) }

func memorySemanticRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory/semantic", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, memembed.Now())
	})
	// {on}: switched on, the model is fetched when it isn't on disk;
	// switched off, it is deleted
	mux.HandleFunc("POST /api/memory/semantic", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := memembed.Set(in.On); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, memembed.Now())
	})
	mux.HandleFunc("POST /api/memory/rank", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Q      string `json:"q"`
			Status string `json:"status"`
			Scope  string `json:"scope"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		out := struct {
			IDs       []string           `json:"ids"`
			Hindsight []string           `json:"hindsight,omitempty"`
			Hits      []memory.RecallHit `json:"hits,omitempty"`
		}{}
		if strings.TrimSpace(in.Q) == "" || (!memembed.On() && !hindsight.Enabled()) {
			writeJSON(rw, out)
			return
		}
		statuses := []string{in.Status}
		if in.Status == memory.Archived {
			statuses = append(statuses, memory.Superseded)
		}
		out.IDs = []string{}
		query := memory.Query{Text: in.Q, Limit: 200}
		if in.Scope != "" {
			query.Scopes = []string{in.Scope}
		}
		for _, st := range statuses {
			query.Status = st
			hits, err := memory.Rank(query)
			if err != nil {
				fail(rw, err)
				return
			}
			for _, h := range hits {
				out.IDs = append(out.IDs, h.ID)
			}
			found := gateway.PanguSearch(r.Context(), query, hits)
			out.Hindsight = nil
			for _, hit := range found {
				out.Hindsight = append(out.Hindsight, hit.Text)
			}
			out.Hits = found
		}
		writeJSON(rw, out)
	})
}

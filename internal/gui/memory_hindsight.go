package gui

import (
	"encoding/json"
	"net/http"

	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/hindsight"
)

func memoryHindsightRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/memory/console", memoryConsole)
	mux.HandleFunc("POST /api/memory/curate", memoryCurate)
	view := func(rw http.ResponseWriter, _ *http.Request) {
		state, err := hindsight.Read()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			hindsight.View
			hindsight.Models
		}{state, gateway.AutomaticMemory()})
	}
	mux.HandleFunc("GET /api/memory/hindsight", func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("usage") == "today" {
			writeJSON(rw, memoryUsageToday())
			return
		}
		view(rw, r)
	})
	mux.HandleFunc("POST /api/memory/hindsight", func(rw http.ResponseWriter, r *http.Request) {
		var in hindsight.Config
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := hindsight.Save(in); err != nil {
			fail(rw, err)
			return
		}
		view(rw, r)
	})
}

package gui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

const topoOrigin = "https://api.toporeduce.cn"

type topoHost interface {
	topoOpen(page string) error
	topoStatus() topoStatus
}

type topoStatus struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Unread bool   `json:"unread"`
	Notice string `json:"notice,omitempty"`
}

func topoPage(page string) bool {
	switch page {
	case "tokens", "settings", "logs", "dashboard", "wallet", "announcements", "login":
		return true
	}
	return false
}

func validTopoRequest(request string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(request)
	return err == nil && len(raw) == 32
}

func topoLink(link string) (string, string, bool) {
	parsed, err := url.Parse(link)
	if err != nil || !strings.EqualFold(parsed.Scheme, "jianmu") || parsed.Host != "toporeduce" || parsed.User != nil {
		return "", "", false
	}
	switch parsed.Path {
	case "/import":
		request := parsed.Query().Get("request")
		return "import", request, validTopoRequest(request)
	case "/open":
		page := parsed.Query().Get("page")
		return "open", page, topoPage(page)
	}
	return "", "", false
}

func topoRoutes(mux *http.ServeMux, windows Windows) {
	desktop, ok := windows.(topoHost)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/topo/status", func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		writeJSON(writer, desktop.topoStatus())
	})
	mux.HandleFunc("POST /api/topo/open", func(writer http.ResponseWriter, req *http.Request) {
		var input struct{ Page string }
		if json.NewDecoder(req.Body).Decode(&input) != nil || (!topoPage(input.Page) && input.Page != "external" && input.Page != "logout") {
			fail(writer, errors.New("无效的拓扑页面"))
			return
		}
		if err := desktop.topoOpen(input.Page); err != nil {
			fail(writer, err)
			return
		}
		writeJSON(writer, desktop.topoStatus())
	})
}

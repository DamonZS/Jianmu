package gui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/DamonZS/Jianmu/internal/topo"
)

const topoOrigin = "https://api.toporeduce.cn"

type topoHost interface {
	topoOpen(page string) error
	topoStatus() topoStatus
}

type topoStatus struct {
	ID      int           `json:"id"`
	Name    string        `json:"name"`
	Unread  bool          `json:"unread"`
	Notice  string        `json:"notice,omitempty"`
	Balance *topo.Balance `json:"balance,omitempty"`
}

func topoPage(page string) bool {
	switch page {
	case "tokens", "settings", "logs", "dashboard", "wallet", "announcements", "login":
		return true
	}
	return false
}

func validTopoRequest(request string) bool {
	if len(request) != 43 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(request)
	return err == nil && len(raw) == 32
}

func topoLink(link string) (string, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(parsed.Scheme, "jianmu") || parsed.User != nil {
		return "", "", false
	}
	query := parsed.Query()
	if strings.EqualFold(parsed.Host, "import") && query.Get("preset") == "toporeduce" && query.Has("request") && len(query) == 2 {
		request := query.Get("request")
		return "import", request, validTopoRequest(request)
	}
	if !strings.EqualFold(parsed.Host, "toporeduce") {
		return "", "", false
	}
	switch strings.TrimSuffix(parsed.Path, "/") {
	case "/import":
		request := query.Get("request")
		return "import", request, validTopoRequest(request)
	case "/open":
		page := query.Get("page")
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

package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCodexPluginRoutesAreDesktopOnly(t *testing.T) {
	const path = "/api/library/codex-plugins"
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	web := webHandler("3430", "test-key", 0, nil, mux)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, peer := range []string{"192.0.2.10:50000", "127.0.0.1:50000"} {
			r := httptest.NewRequest(method, "http://localhost:3430"+path, strings.NewReader(`{"action":"upgrade-marketplace","marketplace":"local"}`))
			r.RemoteAddr = peer
			r.AddCookie(&http.Cookie{Name: "jianmu_web_3430", Value: "test-key"})
			w := httptest.NewRecorder()
			web.ServeHTTP(w, r)
			if w.Code != http.StatusForbidden || w.Header().Get("Content-Type") != "application/json" || !strings.Contains(w.Body.String(), "desktop window") {
				t.Errorf("web %s from %s: HTTP %d %s", method, peer, w.Code, w.Body.String())
			}
		}
	}

	for _, tc := range []struct{ input, want string }{
		{`{"action":"upgrade-marketplace"}`, "name one marketplace"},
		{`{"action":"upgrade-marketplace","marketplace":"one","cwd":"elsewhere"}`, "invalid Codex plugin action JSON"},
		{`{"action":"upgrade-marketplace","marketplace":"one"} {}`, "invalid Codex plugin action JSON"},
	} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.input))
		w := httptest.NewRecorder()
		ownWindow(mux).ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("desktop %s: HTTP %d %s, want %q", tc.input, w.Code, w.Body.String(), tc.want)
		}
	}
}

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/artifact"
)

func pageCall(h http.Handler, ref, what string, call any) (int, map[string]any) {
	body, _ := json.Marshal(call)
	r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+ref+"/_api/"+what, strings.NewReader(string(body)))
	r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	r.Header.Set("Origin", "null")
	r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	r.Header.Set("Sec-Fetch-Mode", "cors")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func selfPage(t *testing.T, raw string, files map[string][]byte) *artifact.Artifact {
	t.Helper()
	caps, err := artifact.ParseCapabilities(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>List</title><p>0"), Files: files, Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func ptok(t *testing.T, id string) string {
	t.Helper()
	token, err := artifact.PageToken(id)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

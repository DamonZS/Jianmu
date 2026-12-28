package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestHindsightMemorySettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	memoryRoutes(mux)
	request := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/memory/hindsight", strings.NewReader(body)))
		return rec
	}
	initial := request("GET", "")
	if gjson.Get(initial.Body.String(), "localDecision").Bool() {
		t.Fatal("local container download must be opt-in")
	}
	if initial.Code != 200 || !gjson.Get(initial.Body.String(), "on").Bool() || gjson.Get(initial.Body.String(), "model").String() != "" {
		t.Fatalf("Pangu Memory should start on with automatic selection: %s", initial.Body)
	}
	for _, choice := range []struct{ body, want string }{
		{`{"on":true,"model":"vendor/small"}`, "vendor/small"},
		{`{"on":true,"model":""}`, ""},
	} {
		if got := request("POST", choice.body); got.Code != 200 {
			t.Fatalf("save: %d %s", got.Code, got.Body)
		}
		got := request("GET", "")
		data := gjson.Parse(got.Body.String())
		if !data.Get("on").Bool() || data.Get("model").String() != choice.want || !data.Get("auto").Exists() || data.Get("problem").String() != "gateway" {
			t.Fatalf("saved settings without gateway: %s", got.Body)
		}
	}
	for _, key := range []string{"model", "extractModel", "consolidateModel", "reflectModel"} {
		if got := request("POST", `{"on":true,"`+key+`":"missing-provider"}`); got.Code == 200 {
			t.Fatalf("accepted an unqualified %s", key)
		}
	}
	if got := request("POST", `{"on":true,"localDecision":true,"fastest":true,"extractModel":"local/small","consolidateModel":"local/strong","reflectModel":"local/deep"}`); got.Code != 200 {
		t.Fatalf("save stage choices: %s", got.Body)
	}
	stages := gjson.Parse(request("GET", "").Body.String())
	if !stages.Get("localDecision").Bool() || stages.Get("decisionState").String() == "ready" {
		t.Fatalf("local decision settings without a running gateway: %s", stages.Raw)
	}
	if !stages.Get("fastest").Bool() || stages.Get("reflectModel").String() != "local/deep" || !stages.Get("autoExtract").Exists() || !stages.Get("autoConsolidate").Exists() || !stages.Get("autoReflect").Exists() {
		t.Fatalf("stage choices: %s", stages.Raw)
	}
	if view, err := readDistill(); err != nil || view.Auto != "local/small" || view.AutoDream != "local/strong" || view.Model != "" {
		t.Fatalf("automatic learning and tidy: %+v %v", view, err)
	}
	if got := request("POST", `{"on":false}`); gjson.Get(got.Body.String(), "state").String() != "off" {
		t.Fatalf("off: %s", got.Body)
	}
	if got := request("GET", ""); got.Code != 200 || gjson.Get(got.Body.String(), "on").Type != gjson.False {
		t.Fatalf("Pangu Memory ignored the saved off switch: %s", got.Body)
	}
}

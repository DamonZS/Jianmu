package hindsight

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDecisionPluginIdentity(t *testing.T) {
	const question = `{"model":"hs-decide-1-flash","state":"Question: q","questions":{"sufficient":{"type":"score"}}}`
	const answer = `{"answers":{"sufficient":{"score":2,"probabilities":{"2":0.96,"0":0.04}}}}`
	var verified atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		if request.URL.Path != "/v1/systemone" || request.Header.Get("Authorization") != "Bearer fixture" || string(body) != question {
			t.Error("wrong model request")
		}
		if verified.Load() {
			writer.Header().Set("x-hindsight-decision-model", "hs-decide-1-flash")
		}
		io.WriteString(writer, answer)
	}))
	defer server.Close()
	client := &Client{}
	client.decision.endpoint.Store(&decisionEndpoint{url: server.URL + "/v1/systemone", key: "fixture"})
	if client.Decide(t.Context(), []byte(question)) != nil || client.decision.state() != "fallback" {
		t.Fatal("accepted unverified model")
	}
	verified.Store(true)
	if result := client.Decide(t.Context(), []byte(question)); string(result) != answer || client.decision.state() != "ready" {
		t.Fatalf("lost evidence score: %s", result)
	}
}

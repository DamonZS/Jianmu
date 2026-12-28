package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
)

func TestPanguSemanticDecision(t *testing.T) {
	fresh(t)
	server := New()
	local := server.hindsightModel(hindsight.Config{LocalDecision: true})
	const path = "/v1/systemone"
	for _, test := range []struct{ name, kind, state, answer, fallback string }{
		{"relation", "choice", `{"new_fact":{"text":"Run pnpm"},"existing_observations":{"o0":{"text":"Use pnpm"}}}`, `{"choice":"restates"}`, "changes"},
		{"impact", "choice", `"Page topic: publishing\n\nNew memory: Team lunch\n\nThe page as it reads now:\nShip on Friday"`, `{"choice":"no"}`, "yes"},
		{"sufficient", "score", `"Question: where?\n\nEvidence:\nParis"`, `{"score":2}`, ""},
		{"rank", "choice", `"Question: where?"`, `{"probabilities":{"c0":0.1,"c1":0.9}}`, ""},
	} {
		body := `{"model":"hs-decide-1-flash","state":` + test.state + `,"questions":{"` + test.name + `":{"type":"` + test.kind + `"}}}`
		if reply := memoryPost(server.hindsightModel(hindsight.Config{}), path, body); reply.Code != 404 {
			t.Fatal("model endpoint exposed without opt-in")
		}
		reply := memoryPost(local, path, body)
		if test.fallback == "" {
			if reply.Code != 400 {
				t.Fatalf("should let the agent decide when to stop: %s", reply.Body)
			}
		} else if gjson.Get(reply.Body.String(), "answers."+test.name+".choice").String() != test.fallback {
			t.Fatalf("missing local fallback: %s", reply.Body)
		}
		request := httptest.NewRequest("POST", path, strings.NewReader(body))
		reply = httptest.NewRecorder()
		memorySystemOne(reply, request, func(_ context.Context, raw []byte) json.RawMessage {
			if string(raw) != body {
				t.Fatal("decision input changed")
			}
			return json.RawMessage(`{"answers":{"` + test.name + `":` + test.answer + `}}`)
		})
		if reply.Code != http.StatusOK || gjson.Get(reply.Body.String(), "answers."+test.name).Raw != test.answer {
			t.Fatalf("decision not returned: %s", reply.Body)
		}
	}
}

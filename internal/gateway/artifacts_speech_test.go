package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/artifact"
)

func TestArtifactSpeechShellEntryPaths(t *testing.T) {
	handler := artifacts(t)
	id := publishFor(t, handler, map[string]any{"tts": map[string]any{}})
	for _, ref := range []string{id, id + "@1"} {
		for _, entry := range []string{"", artifact.Page} {
			response := pageGet(handler, ArtifactPagePath+ref+"/"+entry, "Sec-Fetch-Dest", "document")
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"api":"`+ArtifactPagePath+ref+`/_api"`) {
				t.Fatalf("entry %s/%s: shell must address the artifact API", ref, entry)
			}
		}
	}
}

func TestArtifactSpeechIdentity(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/a/speech/_api/tts", nil)
	request.Header.Set(AgentHeader, "codex")
	request.Header.Set("Authorization", "Bearer "+TokenFor("codex"))
	inner := artifactSpeechInner(request, []byte(`{"input":"hello"}`))
	if callerFrom(inner).agent != "artifacts" || inner.Context().Value(callerCtx{}).(caller).agent != "artifacts" {
		t.Fatal("speech must be attributed to artifacts")
	}
	if inner.Header.Get("Authorization") != "" || inner.Header.Get(AgentHeader) != "" {
		t.Fatal("the page must not choose the inner speech identity")
	}
}

func publishFor(t *testing.T, handler http.Handler, caps map[string]any) string {
	t.Helper()
	args := map[string]any{"html": "<!doctype html><html><head><title>Speech</title></head><body><h1>Speech</h1>"}
	if caps != nil {
		args["capabilities"] = caps
	}
	said, failed := artifactsCall(t, handler, artifactPublishTool, args)
	if failed {
		t.Fatalf("publish: %s", said)
	}
	return publishedID(t, said)
}

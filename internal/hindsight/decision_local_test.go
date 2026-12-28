package hindsight

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestLocalDecisionContainer(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_CONTEXT", "")
	for _, test := range []struct {
		host    string
		health  int
		started bool
	}{
		{"npipe:////./pipe/dockerDesktopLinuxEngine", 200, true},
		{"unix:///var/run/docker.sock", 503, true},
		{"ssh://remote.example", 200, false},
		{"npipe:////remote/pipe/docker_engine", 200, false},
	} {
		t.Run(test.host, func(t *testing.T) {
			model := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != "/health" || !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer ") {
					t.Error("invalid readiness probe")
				}
				writer.WriteHeader(test.health)
			}))
			defer model.Close()
			var name string
			removed := 0
			base, key, stop := decisionContainer(t.Context(), func(_ context.Context, args ...string) (string, error) {
				if args[0] == "context" {
					return test.host, nil
				}
				if !test.started || args[0] != "--host" || args[1] != test.host {
					t.Fatal("not using approved local Docker host")
				}
				switch args[2] {
				case "run":
					if !slices.Contains(args, "127.0.0.1::8000") || !slices.Contains(args, localDecisionImage) {
						t.Fatal("wrong image or port")
					}
					name = args[slices.Index(args, "--name")+1]
				case "port":
					return strings.TrimPrefix(model.URL, "http://"), nil
				case "inspect":
					return "false", nil
				case "rm":
					if args[len(args)-1] != name {
						t.Error("stopped an unrelated container")
					}
					removed++
				}
				return "", nil
			})
			if test.started && test.health == 200 {
				if base != model.URL || key == "" || removed != 0 {
					t.Fatal("healthy container not available")
				}
			} else if base != "" || key != "" {
				t.Error("failed local service should fall back")
			}
			stop()
			if test.started != (removed == 1) {
				t.Errorf("unexpected removals: %d", removed)
			}
		})
	}
}

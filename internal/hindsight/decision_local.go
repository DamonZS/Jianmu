package hindsight

import (
	"context"
	"crypto/rand"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/DamonZS/Jianmu/internal/proc"
)

const localDecisionImage = "images.hindsight.ai/hs-decide-1-flash:1127"

func startLocalDecision(ctx context.Context) (string, string, func()) {
	docker := proc.FindTool("docker")
	if proc.Isolated() || docker == "" {
		return "", "", func() {}
	}
	return decisionContainer(ctx, func(ctx context.Context, args ...string) (string, error) {
		out, err := proc.CommandContext(ctx, docker, args...).Output()
		return strings.TrimSpace(string(out)), err
	})
}

func decisionContainer(parent context.Context, docker func(context.Context, ...string) (string, error)) (string, string, func()) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()
	skip := func() {}
	host := os.Getenv("DOCKER_HOST")
	if host == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		var err error
		host, err = docker(ctx, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return "", "", skip
		}
	}
	if !strings.HasPrefix(host, "unix:///") && !strings.HasPrefix(host, "npipe:////./pipe/") {
		return "", "", skip
	}
	name := "jianmu-decision-" + rand.Text()
	key := rand.Text()
	remove := sync.OnceFunc(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		docker(cleanup, "--host", host, "rm", "--force", name)
	})
	_, err := docker(ctx, "--host", host, "run", "--detach", "--rm", "--name", name,
		"--gpus", "all", "--ipc=host", "--publish", "127.0.0.1::8000", localDecisionImage, "--api-key", key)
	if err != nil {
		if ctx.Err() != nil {
			remove()
		}
		return "", "", skip
	}
	address, err := docker(ctx, "--host", host, "port", name, "8000/tcp")
	if err == nil && strings.HasPrefix(address, "127.0.0.1:") {
		base := "http://" + address
		for attempt := 0; ctx.Err() == nil; attempt++ {
			if decisionReady(ctx, base, key) {
				return base, key, remove
			}
			if attempt%5 == 0 {
				running, err := docker(ctx, "--host", host, "inspect", "--format", "{{.State.Running}}", name)
				if err != nil || running != "true" {
					break
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
	remove()
	return "", "", skip
}

func decisionReady(ctx context.Context, base, key string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return false
	}
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := decisionHTTP.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

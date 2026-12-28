package hindsight

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

type decisionService struct {
	endpoint atomic.Pointer[decisionEndpoint]
	starting atomic.Bool
}

type decisionEndpoint struct {
	url, key string
	failed   atomic.Bool
}

func (service *decisionService) state() string {
	if service.starting.Load() {
		return "starting"
	}
	if endpoint := service.endpoint.Load(); endpoint != nil && !endpoint.failed.Load() {
		return "ready"
	}
	return "fallback"
}

func (service *decisionService) start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	service.starting.Store(true)
	done := make(chan struct{})
	go func() {
		defer close(done)
		base, key, stop := startLocalDecision(ctx)
		defer stop()
		if base != "" {
			service.endpoint.Store(&decisionEndpoint{url: base + "/v1/systemone", key: key})
		}
		service.starting.Store(false)
		<-ctx.Done()
		service.endpoint.Store(nil)
	}()
	return func() { cancel(); <-done }
}

var decisionHTTP = &http.Client{
	Timeout:       4 * time.Second,
	Transport:     &http.Transport{Proxy: nil},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (client *Client) Decide(ctx context.Context, body []byte) json.RawMessage {
	if client == nil {
		return nil
	}
	endpoint := client.decision.endpoint.Load()
	if endpoint == nil {
		return nil
	}
	answer := endpoint.ask(ctx, body)
	endpoint.failed.Store(answer == nil)
	return answer
}

func (endpoint *decisionEndpoint) ask(ctx context.Context, body []byte) json.RawMessage {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.url, bytes.NewReader(body))
	if err != nil {
		return nil
	}
	request.Header.Set("Authorization", "Bearer "+endpoint.key)
	request.Header.Set("Content-Type", "application/json")
	reply, err := decisionHTTP.Do(request)
	if err != nil {
		return nil
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK || reply.Header.Get("x-hindsight-decision-model") == "" {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(reply.Body, 2<<20))
	var result struct{ Answers map[string]json.RawMessage }
	if err != nil || json.Unmarshal(raw, &result) != nil || len(result.Answers) == 0 {
		return nil
	}
	return raw
}

package gateway

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DamonZS/Jianmu/internal/lazyre"
)

type speechMinuteLimit struct {
	sync.Mutex
	most int
	at   map[string][]time.Time
}

func newSpeechMinuteLimit(most int) *speechMinuteLimit {
	return &speechMinuteLimit{most: most, at: map[string][]time.Time{}}
}

func (limit *speechMinuteLimit) allow(key string, now time.Time) bool {
	limit.Lock()
	defer limit.Unlock()
	keep := limit.at[key][:0]
	for _, at := range limit.at[key] {
		if now.Sub(at) < time.Minute {
			keep = append(keep, at)
		}
	}
	if len(keep) >= limit.most {
		limit.at[key] = keep
		return false
	}
	limit.at[key] = append(keep, now)
	return true
}

func artifactSpeechInner(request *http.Request, body []byte) *http.Request {
	inner, _ := http.NewRequestWithContext(request.Context(), http.MethodPost, "/v1/messages", bytes.NewReader(body))
	inner.RemoteAddr = "127.0.0.1:0"
	inner.Host = request.Host
	inner.RequestURI = "/v1/messages"
	inner.Pattern = "POST /v1/messages"
	inner.Header.Set("Content-Type", "application/json")
	inner.Header.Set("x-api-key", TokenFor("artifacts"))
	return inner.WithContext(context.WithValue(inner.Context(), callerCtx{}, callerFrom(inner)))
}

var (
	speechMDLink   = lazyre.New(`!?\[([^\]]*)\]\([^)]*\)`)
	speechMDMarks  = lazyre.New("(?m)^\\s{0,3}(#{1,6}\\s+|>\\s?|[-*+]\\s+|\\d+\\.\\s+)|[*_`~]+")
	speechMDFences = lazyre.New("(?s)```[^\n]*\n(.*?)```")
)

func plainOfMarkdown(text string) string {
	text = speechMDFences.ReplaceAllString(text, "$1")
	text = speechMDLink.ReplaceAllString(text, "$1")
	return strings.TrimSpace(speechMDMarks.ReplaceAllString(text, ""))
}

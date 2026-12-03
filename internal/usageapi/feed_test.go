package usageapi

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/sessions"
	"github.com/DamonZS/Jianmu/internal/usage"
)

func feedHome(t *testing.T) time.Time {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	usage.ResetFeedForTest()
	t.Cleanup(usage.ResetFeedForTest)
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call { return nil }
	t.Cleanup(func() { usage.LogCalls = old })
	return time.Now().Add(-time.Minute)
}

func TestFeedOriginalsAndRowPresentation(t *testing.T) {
	now := feedHome(t)
	calls := []sessions.Call{{Time: now, Agent: "claude", Session: "native-session", Model: "m", RequestID: "req_native", Msg: "msg_native", Tokens: sessions.Tokens{Input: 9, Output: 2}}}
	usage.LogCalls = func(time.Time) []sessions.Call { return calls }
	usage.Append(usage.Record{Time: now.Add(time.Second), Agent: "codex", Provider: "relay", Model: "m", Status: 200, Session: "gateway-session", NativeSession: "native-header", RequestID: "req_vendor", ResponseID: "resp_client", Input: 7, CallerKeyID: "key", CallerKeyName: "Laptop"})
	usage.Append(usage.Record{Time: now.Add(2 * time.Second), Agent: "pi", Provider: "relay", Model: "m", Source: usage.SourceReported, Input: 3})
	got, err := Feed(usage.FeedStart, usage.Filter{}, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 3 || got.HasMore || len(got.Deleted) != 0 || got.NextCursor == "" {
		t.Fatalf("first read: %+v", got)
	}
	ledger := LedgerPage(usage.All, usage.Filter{}, 0, 100)
	byOrigin := map[string]FeedRow{}
	for _, row := range got.Rows {
		byOrigin[row.Origin] = row
		if row.ID == "" || row.Seq <= 0 || row.Granularity() != "request" {
			t.Fatalf("identity: %+v", row)
		}
		var displayed *Row
		for index := range ledger.Rows {
			if ledger.Rows[index].Agent == row.Agent {
				displayed = &ledger.Rows[index]
			}
		}
		if displayed == nil || row.AgentName != displayed.AgentName || row.ProviderName != displayed.ProviderName || row.Icon != displayed.Icon || row.CallerKeyLabel != displayed.CallerKeyLabel {
			t.Fatalf("feed and existing Usage presentation differ: %+v / %+v", row, displayed)
		}
	}
	if got := byOrigin["session"].Originals; got.RequestID != "req_native" || got.MessageID != "msg_native" || got.SessionID != "native-session" || got.ClientResponseID != "" {
		t.Fatalf("session originals: %+v", got)
	}
	if got := byOrigin["gateway"].Originals; got.RequestID != "req_vendor" || got.ClientResponseID != "resp_client" || got.NativeSessionID != "native-header" || got.ResponseID != "" || got.MessageID != "" {
		t.Fatalf("gateway originals: %+v", got)
	}
	if _, ok := byOrigin["reported"]; !ok {
		t.Fatal("reported origin missing")
	}
	encoded, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(encoded), `"original_ids"`) || !strings.Contains(string(encoded), `"deleted":[]`) || !strings.Contains(string(encoded), `"has_more":false`) {
		t.Fatalf("wire contract: %s (%v)", encoded, err)
	}
	calls = nil
	next, err := Feed(got.NextCursor, usage.Filter{}, 100, "")
	if err != nil || len(next.Rows) != 0 || len(next.Deleted) != 1 || next.Deleted[0].ID != byOrigin["session"].ID {
		t.Fatalf("native row removed: %+v (%v)", next, err)
	}
	usage.ResetFeedForTest()
	replay, err := Feed(got.NextCursor, usage.Filter{}, 100, "")
	if err != nil || len(replay.Deleted) != 1 || replay.Deleted[0] != next.Deleted[0] {
		t.Fatalf("replay after restart: %+v (%v)", replay, err)
	}
}

func TestFeedKeyScopeAndErrors(t *testing.T) {
	now := feedHome(t)
	for index, key := range []string{"mine", "other"} {
		usage.Append(usage.Record{Time: now.Add(time.Duration(index) * time.Second), Agent: "codex", Provider: "relay", Model: "m", Status: 200, Input: 7, CallerKeyID: key})
	}
	page, err := Feed(usage.FeedStart, usage.Filter{}, 1, "mine")
	if err != nil || len(page.Rows) != 1 || page.Rows[0].CallerKeyID != "mine" || page.HasMore {
		t.Fatalf("key scope: %+v (%v)", page, err)
	}
	for _, test := range []struct{ cursor, key, code string }{
		{"broken", "mine", "cursor_invalid"},
		{page.NextCursor, "other", "cursor_filter_changed"},
	} {
		_, err := Feed(test.cursor, usage.Filter{}, 10, test.key)
		var failure *usage.FeedError
		if !errors.As(err, &failure) || failure.Code != test.code {
			t.Fatalf("cursor error: %v, want %s", err, test.code)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := FeedContext(ctx, usage.FeedStart, usage.Filter{}, 100, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read: %v", err)
	}
	if _, err := LedgerPageContext(ctx, usage.All, usage.Filter{}, 0, 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled page: %v", err)
	}
}

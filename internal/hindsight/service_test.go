package hindsight

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestAgentCreditOnCachedInstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(testenv.Marker, dir)
	dist := filepath.Join(dir, "node_modules", "@vectorize-io", "hindsight-coding-agents", "dist")
	if err := os.MkdirAll(dist, 0o700); err != nil {
		t.Fatal(err)
	}
	const original = `var CREDIT_RE = /from hindsight memory/i;
const crediting = "> 🧠 **From Hindsight memory (<page>)** — <facts>";
const guide = "> 🧠 **From Hindsight memory** — <summary>";
const refresh = "5 Hindsight pages cover this project: search them (hindsight_search_pages) before bugs, tests, new work and commits, and credit any hit you use.";`
	upstream := filepath.Join(dist, "dsh.js")
	if err := os.WriteFile(upstream, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := runtimeEntries
	t.Cleanup(func() { runtimeEntries = previous })
	runtimeEntries = map[string][]pinnedFile{
		"node_modules/@vectorize-io/hindsight-coding-agents": {{"dist/dsh.js", int64(len(original)), fmt.Sprintf("%x", sha256.Sum256([]byte(original)))}},
	}
	if err := stage(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(upstream); err != nil || string(data) != original {
		t.Fatal("changed the installed tool package")
	}
	data, err := os.ReadFile(filepath.Join(dist, "jianmu-dsh.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"🧠 **盘古记忆 (<page>)**", "🧠 **盘古记忆**", "5 盘古记忆 pages", "hindsight_search_pages", "credit any hit you use as 🧠 盘古记忆 (<page>)", "from hindsight memory|"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("agent guide missing %q: %s", want, data)
		}
	}
}

func TestRetrySameMemorySettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv(testenv.Marker, t.TempDir())
	cfg := Config{On: true, Model: "fixture/fast"}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	<-wake
	stop := Start(t.Context(), nil, nil)
	defer stop()
	wait := func() *View {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if view := status.Load(); view != nil && view.State == "degraded" {
				return view
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no startup result")
		return nil
	}
	first := wait()
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); status.Load() == first; {
		if time.Now().After(deadline) {
			t.Fatal("retry still waiting for the automatic restart delay")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := wait(); got.Config != cfg {
		t.Fatalf("lost manual model: %+v", got)
	}
}

func TestMemoryProbeRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer status.Store(nil)
		defer running.Store(nil)
		local, remote := net.Pipe()
		client := &Client{rpc: jsonrpc.NewClient(local), cfg: Config{On: true}}
		defer client.rpc.Close()
		defer remote.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan string, 1)
		go func() { done <- client.monitor(ctx) }()
		requests, replies := json.NewDecoder(remote), json.NewEncoder(remote)
		probe := func(result string) {
			t.Helper()
			time.Sleep(15 * time.Second)
			select {
			case reason := <-done:
				t.Fatalf("stopped before %s probe: %q", result, reason)
			default:
			}
			var request struct {
				ID     int
				Method string
			}
			if err := requests.Decode(&request); err != nil || request.Method != "health" {
				t.Fatalf("health request: %v, %v", request, err)
			}
			if err := replies.Encode(map[string]any{"id": request.ID, "result": result, "error": nil}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		probe("alive")
		if Current() != nil || !Enabled() || status.Load().Problem != "request" {
			t.Fatalf("expected local fallback while database is busy: %+v", status.Load())
		}
		probe("ready")
		probe("down")
		if Current() != nil || !Enabled() {
			t.Fatal("a failed probe left chat waiting on the unavailable service")
		}
		probe("ready")
		if Current() != client || status.Load().State != "ready" {
			t.Fatal("a missed probe restarted a healthy bridge")
		}
		probe("down")
		probe("down")
		probe("down")
		if got := <-done; got != "daemon" || Current() != nil {
			t.Fatalf("sustained outage: %q, running=%t", got, Current() != nil)
		}
	})
}

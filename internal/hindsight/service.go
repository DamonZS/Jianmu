package hindsight

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/rpc"
	"net/rpc/jsonrpc"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/edit"
	"github.com/DamonZS/Jianmu/internal/gwtool"
	"github.com/DamonZS/Jianmu/internal/proc"
)

//go:embed bridge.mjs prompt.mjs package.json package-lock.json brand/*.png
var files embed.FS

var apiPort = "9078"

func APIURL() string { return "http://127.0.0.1:" + apiPort }

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Input struct {
	Bank        string          `json:"bank,omitempty"`
	Banks       []string        `json:"banks,omitempty"`
	LocalScopes []string        `json:"-"`
	Project     string          `json:"project,omitempty"`
	Session     string          `json:"session,omitempty"`
	Query       string          `json:"query,omitempty"`
	Turns       []Turn          `json:"turns,omitempty"`
	Complete    bool            `json:"complete,omitempty"`
	Name        string          `json:"name,omitempty"`
	Arguments   json.RawMessage `json:"arguments,omitempty"`
}

type Client struct {
	rpc      *rpc.Client
	cfg      Config
	console  controlPlane
	decision decisionService
}

var running atomic.Pointer[Client]

func Current() *Client { return running.Load() }

func (client *Client) call(ctx context.Context, method string, args, result any) error {
	call := client.rpc.Go(method, args, result, nil)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case finished := <-call.Done:
		return finished.Error
	}
}

func (client *Client) Request(ctx context.Context, method string, input Input) (json.RawMessage, error) {
	limit := 30 * time.Second
	if method == "call" {
		limit = 6 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var reply json.RawMessage
	if err := client.call(ctx, method, input, &reply); err != nil {
		if running.Load() == client && !errors.Is(err, context.Canceled) {
			problem := "request"
			if method == "retain" {
				problem = "write"
			}
			report(client.cfg, "degraded", problem)
		}
		return nil, err
	}
	return reply, nil
}

type ModelHandler func(Config) http.Handler

func Start(parent context.Context, handler ModelHandler, auto func() Models) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer status.Store(nil)
		manage(ctx, handler, auto)
	}()
	return func() { cancel(); <-done }
}

func manage(ctx context.Context, handler ModelHandler, auto func() Models) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var previous Config
	var stop context.CancelFunc
	var exited <-chan string
	var retry time.Time
	for {
		cfg, err := load()
		if err != nil {
			cfg = Config{}
		}
		if !cfg.On {
			report(cfg, "off", "")
		}
		if cfg != previous {
			if exited != nil {
				stop()
				<-exited
				exited = nil
			}
			retry = time.Time{}
			previous = cfg
		}
		if cfg.On && exited == nil && time.Now().After(retry) {
			models := cfg.Models(auto)
			if models.Extract == "" {
				report(cfg, "degraded", "model")
			} else {
				report(cfg, "starting", "")
				exited, stop = launch(ctx, handler, cfg, models)
			}
		}
		select {
		case <-ctx.Done():
			if exited != nil {
				stop()
				<-exited
			}
			return
		case problem := <-exited:
			stop()
			exited = nil
			report(previous, "degraded", problem)
			retry = time.Now().Add(time.Minute)
		case <-wake:
			retry = time.Time{}
		case <-tick.C:
		}
	}
}

func launch(parent context.Context, handler ModelHandler, cfg Config, models Models) (<-chan string, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	exited := make(chan string, 1)
	go func() { exited <- serve(ctx, handler, cfg, models) }()
	return exited, cancel
}

func stage(ctx context.Context, dir string) error {
	lock, _ := files.ReadFile("package-lock.json")
	if err := installRuntime(ctx, dir, lock); err != nil {
		return err
	}
	dist := filepath.Join(dir, "node_modules", "@vectorize-io", "hindsight-coding-agents", "dist")
	data, err := os.ReadFile(filepath.Join(dist, "dsh.js"))
	if err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(dist, "jianmu-dsh.mjs"), []byte(agentLabels.Replace(string(data))))
}

const runtimeSearchSpec = `name: "` + gwtool.LegacySearchPages + `"`

var agentLabels = strings.NewReplacer(
	runtimeSearchSpec, runtimeSearchSpec,
	gwtool.LegacySearchPages, gwtool.SearchPages,
	"**From Hindsight memory", "**盘古记忆",
	"credit any hit you use.", "credit any hit you use as 🧠 盘古记忆 (<page>).",
	"Hindsight page", "盘古记忆 page",
	"a Hindsight memory", "a 盘古记忆 entry",
	"Hindsight tools", "盘古记忆 tools",
	"Hindsight runtime diagnostics", "盘古记忆 runtime diagnostics",
	"Hindsight is still learning", "盘古记忆 is still learning",
	"No synthesis is injected automatically in this configuration; call hindsight_reflect only when those pages are too shallow and deeper reasoning is needed.", "Use hindsight_reflect only for unresolved questions that need deeper reasoning.",
	"retrieved by Hindsight", "retrieved by 盘古记忆",
	`/from hindsight memory/i`, `/from hindsight memory|🧠\s*\**(?:jianmu\b|盘古记忆)/i`,
	`/hindsight_(?:[a-z]+_)*[a-z]+$/`, `/(?:hindsight_(?:[a-z]+_)*[a-z]+|jianmu_search_pages)$/`,
)

var runtimeEntries = map[string][]pinnedFile{
	"node_modules/@vectorize-io/hindsight-all": {
		{"dist/index.js", 9185, "df2c3734f1e64e984287e2719acbeeea907ca46f1802f2cc0f78dc4a89ddfffb"},
		{"package.json", 1350, "e36f9208facb8416f00d7bd509f78d892fc4b4972271b4861d1fa6a5d7169e69"},
	},
	"node_modules/@vectorize-io/hindsight-coding-agents": {
		{"dist/dsh.js", 822209, "e39664c250c48d874a0dae5cfd93eb175559cdac51d6ffe5c1c8f23c2e96e899"},
		{"package.json", 5116, "10fa2506cfdbcb94b6098fd27f7f157ffb24bb779a26f06fc33fd79259595834"},
	},
}

func installRuntime(ctx context.Context, dir string, lock []byte) error {
	var manifest struct {
		Packages map[string]struct{ Resolved, Integrity string }
	}
	if err := json.Unmarshal(lock, &manifest); err != nil {
		return err
	}
	for name, entries := range runtimeEntries {
		target := filepath.Join(dir, name)
		if filesMatch(target, entries) {
			continue
		}
		if proc.Isolated() {
			return errors.New("memory runtime installation disabled in the test sandbox")
		}
		pkg := manifest.Packages[name]
		content, err := npmArchive(ctx, pkg.Resolved, strings.TrimPrefix(pkg.Integrity, "sha512-"), 32<<20)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(target, 0o700); err != nil {
			return err
		}
		if err := extractPackage(bytes.NewReader(content), target, "package/"); err != nil {
			return err
		}
		if !filesMatch(target, entries) {
			return errors.New("memory runtime files do not match package")
		}
	}
	return nil
}

type pipe struct {
	io.Reader
	io.WriteCloser
}

func environment(home, uvx string) []string {
	var env []string
	for _, field := range os.Environ() {
		name, _, _ := strings.Cut(field, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "HINDSIGHT_") {
			env = append(env, field)
		}
	}
	if os.Getenv("HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER") == "text" {
		env = append(env, "HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER=text")
	}
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			env = append(env, "ComSpec="+exe, "JIANMU_HINDSIGHT_EMBED=1")
		}
	}
	return append(env, "HOME="+home, "USERPROFILE="+home, "PATH="+filepath.Dir(uvx)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func serve(ctx context.Context, handler ModelHandler, cfg Config, selected Models) string {
	dir := appdir.Join(appdir.Cache(), "hindsight")
	home := appdir.Join(appdir.Config(), "hindsight")
	if os.MkdirAll(home, 0o700) != nil || os.MkdirAll(dir, 0o700) != nil {
		return "runtime"
	}
	node := cfg.tool(ctx, dir, "node")
	if node == "" {
		return "node"
	}
	uvx := cfg.tool(ctx, dir, "uvx")
	if uvx == "" {
		return "uvx"
	}
	cfg.preparing("runtime", nil)
	if stage(ctx, dir) != nil {
		return "runtime"
	}
	cfg.preparing("python", nil)
	env := preparePython(ctx, dir, uvx, environment(home, uvx))
	if env == nil {
		return "python"
	}
	cfg.preparing("models", nil)
	models := cfg.prepareModels(ctx, dir, home, startupModels, orderedSources("https://huggingface.co", "https://hf-mirror.com"))
	if models == nil {
		return "models"
	}
	cfg.preparing("startup", nil)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "gateway"
	}
	modelServer := &http.Server{
		Handler:           handler(cfg),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	defer modelServer.Close()
	go modelServer.Serve(listener)
	bridge, _ := files.ReadFile("bridge.mjs")
	prompt, _ := files.ReadFile("prompt.mjs")
	child, kill := context.WithCancel(context.WithoutCancel(ctx))
	defer kill()
	cmd := proc.CommandContext(child, node, "--input-type=module", "--eval", string(prompt)+"\n"+string(bridge))
	cmd.Dir, cmd.Env = dir, env
	input, err := cmd.StdinPipe()
	if err != nil {
		return "runtime"
	}
	output, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "runtime"
	}
	client := &Client{rpc: jsonrpc.NewClient(pipe{output, input}), cfg: cfg}
	defer func() {
		client.rpc.Close()
		force := time.AfterFunc(15*time.Second, kill)
		defer force.Stop()
		cmd.Wait()
	}()
	start, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	var state string
	params := map[string]string{"model": selected.Extract, "consolidate": selected.Consolidate, "reflect": selected.Reflect,
		"url": "http://" + listener.Addr().String() + "/v1", "port": apiPort,
		"embedding": models[0], "reranker": models[1]}
	if cfg.LocalDecision {
		params["localDecision"] = "true"
	}
	if err := client.call(start, "start", params, &state); errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	} else if err != nil {
		return "startup"
	}
	switch state {
	case "ready":
	case "port", "timeout":
		return state
	default:
		return "startup"
	}
	consoleCtx, stopConsole := context.WithCancel(ctx)
	if cfg.LocalDecision {
		stopDecision := client.decision.start(ctx)
		defer stopDecision()
	}
	client.console.ctx = consoleCtx
	client.console.node = node
	defer func() {
		stopConsole()
		client.console.wait()
	}()
	return client.monitor(ctx)
}

func (client *Client) monitor(ctx context.Context) string {
	running.Store(client)
	defer running.Store(nil)
	report(client.cfg, "ready", "")
	check := time.NewTicker(15 * time.Second)
	defer check.Stop()
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-check.C:
			probe, stop := context.WithTimeout(ctx, 5*time.Second)
			var state string
			err := client.call(probe, "health", struct{}{}, &state)
			stop()
			if err == nil && state == "ready" {
				misses = 0
				running.Store(client)
				report(client.cfg, "ready", "")
				continue
			}
			running.Store(nil)
			report(client.cfg, "degraded", "request")
			if err == nil && state == "alive" {
				misses = 0
				continue
			}
			misses++
			if misses >= 3 || errors.Is(err, rpc.ErrShutdown) || errors.Is(err, io.ErrUnexpectedEOF) {
				return "daemon"
			}
		}
	}
}

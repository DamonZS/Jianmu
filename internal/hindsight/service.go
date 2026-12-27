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
	"github.com/DamonZS/Jianmu/internal/proc"
)

//go:embed bridge.mjs package.json package-lock.json brand/*.png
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
	rpc     *rpc.Client
	cfg     Config
	console controlPlane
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

type ModelHandler func(string) http.Handler

func Start(parent context.Context, handler ModelHandler, auto func() string) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer status.Store(nil)
		manage(ctx, handler, auto)
	}()
	return func() { cancel(); <-done }
}

func manage(ctx context.Context, handler ModelHandler, auto func() string) {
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
			model := cfg.Model
			if model == "" {
				model = auto()
			}
			if model == "" {
				report(cfg, "degraded", "model")
			} else {
				report(cfg, "starting", "")
				exited, stop = launch(ctx, handler, cfg, model)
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

func launch(parent context.Context, handler ModelHandler, cfg Config, model string) (<-chan string, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	exited := make(chan string, 1)
	go func() { exited <- serve(ctx, handler, cfg, model) }()
	return exited, cancel
}

func stage(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	lock, _ := files.ReadFile("package-lock.json")
	installed, _ := os.ReadFile(filepath.Join(dir, ".installed"))
	dist := filepath.Join(dir, "node_modules", "@vectorize-io", "hindsight-coding-agents", "dist")
	source := filepath.Join(dist, "dsh.js")
	if _, err := os.Stat(source); err != nil || !bytes.Equal(installed, lock) {
		if err := installRuntime(ctx, dir, lock); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(dist, "jianmu-dsh.mjs"), []byte(agentLabels.Replace(string(data))))
}

var agentLabels = strings.NewReplacer(
	"**From Hindsight memory", "**jianmu",
	"credit any hit you use.", "credit any hit you use as 🧠 jianmu (<page>).",
	"Hindsight page", "jianmu page",
	"a Hindsight memory", "a jianmu memory",
	"Hindsight tools", "jianmu tools",
	"Hindsight runtime diagnostics", "jianmu runtime diagnostics",
	"Hindsight is still learning", "jianmu is still learning",
	"retrieved by Hindsight", "retrieved by jianmu",
	`/from hindsight memory/i`, `/from hindsight memory|🧠\s*\**jianmu\b/i`,
)

func installRuntime(ctx context.Context, dir string, lock []byte) error {
	if proc.Isolated() {
		return errors.New("Hindsight runtime installation disabled in the test sandbox")
	}
	for _, name := range []string{"package.json", "package-lock.json"} {
		content, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return err
		}
	}
	npm := proc.FindTool("npm")
	if npm == "" {
		return errors.New("npm required")
	}
	install, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := proc.CommandContext(install, npm, "ci", "--ignore-scripts", "--no-audit", "--no-fund")
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".installed"), lock, 0o600)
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

func serve(ctx context.Context, handler ModelHandler, cfg Config, model string) string {
	node := proc.FindTool("node")
	if node == "" {
		return "node"
	}
	uvx := proc.FindTool("uvx")
	if uvx == "" {
		return "uvx"
	}
	dir := appdir.Join(appdir.Cache(), "hindsight")
	home := appdir.Join(appdir.Config(), "hindsight")
	if os.MkdirAll(home, 0o700) != nil || stage(ctx, dir) != nil {
		return "runtime"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "gateway"
	}
	modelServer := &http.Server{Handler: handler(cfg.Model), ReadHeaderTimeout: 10 * time.Second}
	defer modelServer.Close()
	go modelServer.Serve(listener)
	bridge, _ := files.ReadFile("bridge.mjs")
	child, kill := context.WithCancel(context.WithoutCancel(ctx))
	defer kill()
	cmd := proc.CommandContext(child, node, "--input-type=module", "--eval", string(bridge))
	cmd.Dir, cmd.Env = dir, environment(home, uvx)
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
	params := map[string]string{"model": model, "url": "http://" + listener.Addr().String() + "/v1", "port": apiPort}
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
	client.console.ctx = consoleCtx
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

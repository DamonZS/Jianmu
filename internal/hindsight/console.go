package hindsight

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/DamonZS/Jianmu/internal/proc"
)

type ConsoleView struct {
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

type controlPlane struct {
	mu   sync.Mutex
	ctx  context.Context
	node string
	view ConsoleView
	done chan struct{}
}

func (client *Client) Console(start bool) ConsoleView {
	console := &client.console
	console.mu.Lock()
	defer console.mu.Unlock()
	if console.ctx.Err() != nil {
		return ConsoleView{State: "off"}
	}
	if start && console.view.State != "starting" && console.view.State != "ready" {
		console.view = ConsoleView{State: "starting"}
		console.done = make(chan struct{})
		go console.run(console.done)
	}
	return console.view
}

func (console *controlPlane) wait() {
	console.mu.Lock()
	done := console.done
	console.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (console *controlPlane) run(done chan struct{}) {
	problem := "install"
	defer func() {
		console.mu.Lock()
		console.view = ConsoleView{State: problem}
		close(done)
		console.mu.Unlock()
	}()
	install, cancel := context.WithTimeout(console.ctx, 3*time.Minute)
	dir, err := stageConsole(install)
	cancel()
	if err != nil {
		return
	}
	problem = "failed"
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	listener.Close()
	url := "http://localhost:" + port
	ctx, stop := context.WithCancel(console.ctx)
	defer stop()
	cmd := proc.CommandContext(ctx, console.node, "--dns-result-order=ipv4first", "server.js")
	cmd.Dir = dir
	for _, field := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(field), "HINDSIGHT_") {
			cmd.Env = append(cmd.Env, field)
		}
	}
	cmd.Env = append(cmd.Env, "HOSTNAME=localhost", "PORT="+port, "NEXT_TELEMETRY_DISABLED=1", "HINDSIGHT_CP_DATAPLANE_API_URL="+APIURL())
	if cmd.Start() != nil {
		return
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	startup, finish := context.WithTimeout(ctx, 30*time.Second)
	defer finish()
	for {
		select {
		case <-startup.Done():
			stop()
			<-exited
			return
		case <-exited:
			return
		case <-tick.C:
			if consoleReady(startup, url) {
				console.mu.Lock()
				console.view = ConsoleView{State: "ready", URL: url}
				console.mu.Unlock()
				<-exited
				return
			}
		}
	}
}

func consoleReady(ctx context.Context, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/health", nil)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var health struct {
		Dataplane struct{ Status, URL string }
	}
	return response.StatusCode == http.StatusOK && json.NewDecoder(response.Body).Decode(&health) == nil &&
		health.Dataplane.Status == "connected" && health.Dataplane.URL == APIURL()
}

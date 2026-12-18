//go:build !nogui

package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/settings"
	"github.com/DamonZS/Jianmu/internal/topo"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type topoDesktop struct {
	mu            sync.Mutex
	notice        string
	unread        bool
	refreshed     time.Time
	profile       topo.Profile
	profileAt     time.Time
	authURL       string
	cancel        context.CancelFunc
	imports       []string
	width, height int
}

func (desktop *topoDesktop) notify(text string) {
	desktop.mu.Lock()
	desktop.notice = text
	desktop.mu.Unlock()
}

func (h *host) topoStatus() topoStatus {
	account := topo.Current()
	desktop := &h.topoState
	desktop.mu.Lock()
	if account.ID != 0 && (desktop.profile.DeviceID != account.DeviceID || time.Since(desktop.profileAt) >= 10*time.Second) {
		desktop.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		profile, err := topo.Me(ctx)
		cancel()
		account = topo.Current()
		desktop.mu.Lock()
		if err == nil && account.DeviceID == profile.DeviceID {
			desktop.profile, desktop.profileAt = profile, time.Now()
		}
	}
	defer desktop.mu.Unlock()
	if account.ID != 0 && time.Since(desktop.refreshed) > 5*time.Minute {
		desktop.refreshed = time.Now()
		go desktop.refresh(false)
	}
	status := topoStatus{ID: account.ID, Name: account.Name, Unread: account.ID != 0 && desktop.unread, Notice: desktop.notice}
	if account.ID != 0 && desktop.profile.DeviceID == account.DeviceID && time.Since(desktop.profileAt) < time.Minute {
		status.Balance = desktop.profile.Balance
	}
	return status
}

func (desktop *topoDesktop) refresh(read bool) {
	account := topo.Current()
	if account.ID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, topoOrigin+"/api/status", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return
	}
	defer response.Body.Close()
	var status struct {
		Success bool `json:"success"`
		Data    struct {
			Enabled bool              `json:"announcements_enabled"`
			Items   []json.RawMessage `json:"announcements"`
		} `json:"data"`
	}
	if response.StatusCode != 200 || json.NewDecoder(response.Body).Decode(&status) != nil || !status.Success || topo.Current().ID != account.ID {
		return
	}
	stamp := ""
	if status.Data.Enabled && len(status.Data.Items) > 0 {
		content, _ := json.Marshal(status.Data.Items)
		sum := sha256.Sum256(content)
		stamp = hex.EncodeToString(sum[:])
	}
	path := filepath.Join(settings.Dir(), "topo-announcements-"+strconv.Itoa(account.ID))
	if read {
		_ = os.WriteFile(path, []byte(stamp), 0600)
	}
	seen, _ := os.ReadFile(path)
	desktop.mu.Lock()
	desktop.refreshed = time.Now()
	desktop.unread = stamp != "" && string(seen) != stamp
	desktop.mu.Unlock()
}

func (h *host) topoOpen(page string) error {
	switch page {
	case "login":
		return h.topoLogin("")
	case "external":
		return h.OpenURL(topoOrigin + "/jianmu/open?page=tokens")
	case "logout":
		desktop := &h.topoState
		desktop.mu.Lock()
		if desktop.cancel != nil {
			desktop.cancel()
		}
		desktop.imports = nil
		desktop.profile = topo.Profile{}
		desktop.unread = false
		desktop.refreshed = time.Time{}
		desktop.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err := topo.Logout(ctx)
		h.showTopo(topoOrigin + "/jianmu/signed-out")
		if err != nil {
			return errors.New("本机已退出，未能确认远端撤销，请在网站个人设置中检查设备")
		}
		return nil
	}
	account := topo.Current()
	if account.ID == 0 {
		return h.topoLogin("")
	}
	h.showTopo(topoOrigin + "/jianmu/open?embedded=1&page=" + page + "&device=" + url.QueryEscape(account.DeviceID))
	return nil
}

func (h *host) topoMessage(window application.Window, message string, origin *application.OriginInfo) {
	if window.Name() != "toporeduce" || origin == nil || !strings.HasPrefix(message, "toporeduce:") {
		return
	}
	if runtime.GOOS == "darwin" && !origin.IsMainFrame || origin.TopOrigin != "" && origin.TopOrigin != origin.Origin {
		return
	}
	source, err := url.Parse(origin.Origin)
	if err != nil || source.Scheme != "https" || source.Host != "api.toporeduce.cn" || source.User != nil {
		return
	}
	if message == "toporeduce:announcements-read" {
		go h.topoState.refresh(true)
	} else if id, ok := strings.CutPrefix(message, "toporeduce:import:"); ok && validTopoRequest(id) {
		go h.topoLinkAction("import", id)
	} else if page, ok := strings.CutPrefix(message, "toporeduce:open:"); ok && topoPage(page) {
		go h.topoLinkAction("open", page)
	}
}

func (h *host) topoLogin(task string) error {
	desktop := &h.topoState
	desktop.mu.Lock()
	if task != "" {
		desktop.imports = append(desktop.imports, task)
	}
	if desktop.cancel != nil {
		link := desktop.authURL
		desktop.mu.Unlock()
		if link != "" {
			h.showTopo(link + "&jm_embedded=1")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	desktop.cancel = cancel
	desktop.mu.Unlock()
	link, err := topo.Start(ctx)
	if err != nil {
		cancel()
		desktop.finishLogin()
		return err
	}
	desktop.mu.Lock()
	desktop.authURL = link
	desktop.mu.Unlock()
	h.showTopo(link + "&jm_embedded=1")
	go func() {
		defer cancel()
		_, err := topo.Poll(ctx)
		pending := desktop.finishLogin()
		if err != nil {
			desktop.notify("登录未完成，请重新授权")
			return
		}
		desktop.notify("已登录拓扑 API")
		_ = h.topoOpen("tokens")
		go desktop.refresh(false)
		for _, id := range pending {
			go h.topoClaim(id)
		}
	}()
	return nil
}

func (desktop *topoDesktop) finishLogin() []string {
	desktop.mu.Lock()
	defer desktop.mu.Unlock()
	pending := desktop.imports
	desktop.imports, desktop.cancel, desktop.authURL = nil, nil, ""
	return pending
}

func (h *host) showTopo(link string) {
	application.InvokeSync(func() {
		if window := h.topoWindow; window != nil {
			window.SetURL(link)
			showHere(window, true)
			return
		}
		desktop := &h.topoState
		width, height := desktop.width, desktop.height
		if width == 0 || height == 0 {
			width, height = 1280, 820
		}
		if availableW, availableH := screenRoom(h.main); availableW > 0 && availableH > 0 {
			width, height = min(width, availableW), min(height, availableH)
		}
		window := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: "toporeduce", Title: "拓扑 API", URL: link, Width: width, Height: height,
			MinWidth: 420, MinHeight: 420, Zoom: h.zoom(),
		})
		h.topoWindow = window
		window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
			application.InvokeAsync(func() {
				if h.topoWindow == window {
					h.topoWindow = nil
				}
			})
		})
		window.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
			application.InvokeAsync(func() {
				if h.topoWindow == window && !window.IsMaximised() {
					desktop.width, desktop.height = window.Size()
				}
			})
		})
		window.Center()
		showHere(window, true)
	})
}

func (h *host) topoLinkAction(action, value string) {
	if action == "open" {
		h.topoState.mu.Lock()
		link := h.topoState.authURL
		h.topoState.mu.Unlock()
		if value != "login" || link == "" {
			link = topoOrigin + "/jianmu/open?page=" + value
		}
		_ = h.OpenURL(link)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := topo.Ack(ctx, value); err != nil {
		h.topoState.notify("导入请求已失效或无法连接拓扑 API")
		return
	}
	if topo.Current().ID == 0 {
		if err := h.topoLogin(value); err != nil {
			h.topoState.notify("无法登录拓扑 API，请重试")
		}
		return
	}
	h.topoClaim(value)
}

func (h *host) topoClaim(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	grant, err := topo.Claim(ctx, id)
	if err != nil {
		h.topoState.notify(topo.ImportError(err))
		if errors.Is(err, topo.ErrImportKeyStore) {
			_ = topo.Complete(ctx, id, "failed")
		}
		return
	}
	_, err = provider.ImportTopo(ctx, grant)
	status := "complete"
	if err != nil {
		status = "failed"
		h.topoState.notify("导入失败，请检查令牌权限和可用模型")
	} else {
		h.topoState.notify("已导入拓扑 API · " + grant.Name)
		h.ShowMain("providers")
	}
	_ = topo.Complete(ctx, id, status)
}

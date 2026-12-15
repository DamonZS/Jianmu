package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/agent"
	"github.com/DamonZS/Jianmu/internal/provider"
	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestCursorDesktopRescan(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GROK_HOME", filepath.Join(home, ".grok"))
	t.Cleanup(agent.Rescan)
	root := filepath.Join(home, "Applications")
	if runtime.GOOS == "windows" {
		root = filepath.Join(home, "Programs")
	}
	install := func(dir, name string) string {
		t.Helper()
		path := filepath.Join(root, dir, "resources", "app", "product.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"applicationName":"cursor","nameShort":"`+name+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	handler := Handler(nil, nil)
	check := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/agents/rescan", nil))
		var result stateJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != 200 {
			t.Fatalf("rescan: %d, %v", rec.Code, err)
		}
		found := ""
		cliConnected := false
		for _, app := range result.Agents {
			if app.ID == "grok" {
				cliConnected = app.Name == "Grok Build CLI" && app.Wired
			}
			if app.ID != agent.CursorLocalID {
				continue
			}
			found += app.Name
			ordinary := app.Name == "Cursor" || app.Name == "Grok Build"
			if app.NeedsPrivateInference != ordinary {
				t.Fatalf("wrong installer state for %s", app.Name)
			}
			if ordinary && (app.Wired || app.Models != nil || app.Launch != "" || app.Fields == nil || len(app.Fields) != 0) {
				t.Fatal("ordinary editor was offered local routing")
			}
			if !ordinary && (!app.Menu || app.Launch == "" || len(app.Fields) == 0) {
				t.Fatal("Private Inference lost its controls")
			}
		}
		if found != want {
			t.Fatalf("desktop rows = %q, want %q", found, want)
		}
		if want == "Grok Build" && !cliConnected {
			t.Fatal("connected Grok Build CLI is not shown separately from the desktop editor")
		}
	}
	check("")
	regular := install("cursor", "Cursor")
	check("Cursor")
	if err := provider.Save(provider.Provider{ID: "relay", Chat: "http://127.0.0.1:1/v1", Key: "test", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	cli, err := agent.Find("grok")
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.Apply("model", "jianmu/relay/m1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(regular, []byte(`{"applicationName":"cursor","nameShort":"Cursor","displayBrand":"grok-build"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	check("Grok Build")
	private := install("private", "Cursor Private Inference")
	check("Cursor Private Inference")
	if err := os.Remove(regular); err != nil {
		t.Fatal(err)
	}
	check("Cursor Private Inference")
	if err := os.WriteFile(private, []byte(`{"applicationName":"cursor","nameShort":"Cursor Private Inference","displayBrand":"grok-build"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	check("Grok Build Private Inference")
}

func TestCursorInstaller(t *testing.T) {
	const base = "https://downloads.cursor.com/local-mode/build/"
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		platform, ok := strings.CutSuffix(r.URL.Path, "/cursor-local/0.0.0/manual-check/stable")
		file := map[string]string{
			"/win32-x64-user":   "win32/x64/user-setup/Cursor.exe",
			"/win32-arm64-user": "win32/arm64/user-setup/Cursor.exe",
			"/darwin":           "darwin/x64/Cursor.zip", "/darwin-arm64": "darwin/arm64/Cursor.zip",
			"/linux-x64": "linux/x64/Cursor.AppImage.zsync", "/linux-arm64": "linux/arm64/Cursor.AppImage.zsync",
		}[platform]
		if !ok || file == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"url":%q}`, base+file)
	}))
	defer feed.Close()
	previous := cursorUpdateURL
	cursorUpdateURL = feed.URL + "/"
	t.Cleanup(func() { cursorUpdateURL = previous })
	for _, test := range []struct{ system, arch, file string }{
		{"windows", "amd64", "win32/x64/user-setup/Cursor.exe"},
		{"darwin", "amd64", "darwin/x64/Cursor.dmg"},
		{"darwin", "arm64", "darwin/arm64/Cursor.dmg"},
		{"linux", "arm64", "linux/arm64/Cursor.AppImage"},
	} {
		got, err := cursorInstaller(t.Context(), test.system, test.arch)
		if err != nil || got != base+test.file {
			t.Fatalf("%s/%s: %q, %v", test.system, test.arch, got, err)
		}
	}
	for _, raw := range []string{"https://downloads.cursor.com/stable/setup.exe", "https://example.org/local-mode/setup.exe", base + "win32/x64/setup.zip"} {
		if _, err := cursorInstallerURL(raw, "windows"); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		handler := Handler(nil, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/agents/installer/cursor-local", nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), base) {
			t.Fatalf("installer: %d %s", rec.Code, rec.Body)
		}
	}
}

package hindsight

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/testenv"
)

func freshConsoleCache(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
}

func consoleArchive(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	files := map[string]string{
		"package/standalone/server.js":                      "server",
		"package/standalone/.next/static/app.js":            "static",
		"package/standalone/node_modules/next/package.json": `{"name":"next"}`,
	}
	for name, body := range extra {
		files[name] = body
	}
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func useConsoleServer(t *testing.T, body []byte, status int) *atomic.Int32 {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	oldBase, oldSum := consoleBase, consoleSum
	consoleBase = srv.URL
	sum := sha512.Sum512(body)
	consoleSum = base64.StdEncoding.EncodeToString(sum[:])
	t.Cleanup(func() {
		consoleBase, consoleSum = oldBase, oldSum
	})
	return &requests
}

func TestConsolePackageStagesVerifiedArchive(t *testing.T) {
	freshConsoleCache(t)
	body := consoleArchive(t, map[string]string{
		"package/standalone/../outside.txt": "no",
		"package/other/file.txt":            "no",
	})
	useConsoleServer(t, body, http.StatusOK)
	dir, err := stageConsole(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := appdir.Join(appdir.Join(appdir.Cache(), "hindsight-console"), consoleVersion)
	if dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	for _, name := range []string{"server.js", ".next/static/app.js", "node_modules/next/package.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "outside.txt")); err == nil {
		t.Fatal("archive escaped standalone")
	}
	if _, err := os.Stat(filepath.Join(appdir.Join(appdir.Cache(), "hindsight-console"), "outside.txt")); err == nil {
		t.Fatal("archive escaped cache parent")
	}
}

func TestConsolePackageCachedDoesNotFetch(t *testing.T) {
	freshConsoleCache(t)
	body := consoleArchive(t, nil)
	requests := useConsoleServer(t, body, http.StatusOK)
	if _, err := stageConsole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := stageConsole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestConsolePackageJianmuUI(t *testing.T) {
	freshConsoleCache(t)
	const labels = `{"curationActions":"整理","curationInvalidate":"失效","curationStateInvalidated":"已失效","curationRevert":"恢复","pill":"Wrapped {year}","sectionHindsight":"Hindsight 做了什么"}`
	const script = `"https://github.com/vectorize-io/hindsight",children:"GitHub",alt:"Hindsight",state:"invalidated",event:"hindsight:logo-spin"`
	const api = `const header="x-hindsight-session-required",label="Hindsight"`
	body := consoleArchive(t, map[string]string{
		"package/standalone/public/manifest.json":                      `{"name":"Hindsight Control Plane"}`,
		"package/standalone/public/logo.png":                           "original",
		"package/standalone/.next/static/chunks/page.js":               script,
		"package/standalone/.next/server/chunks/ssr/messages_zh-CN.js": labels,
		"package/standalone/.next/server/app/zh-CN/dashboard.rsc":      labels,
		"package/standalone/.next/server/app/zh-CN/dashboard.html":     strings.ReplaceAll(labels, `"`, `\"`),
		"package/standalone/.next/server/app/api/memories/route.js":    api,
	})
	requests := useConsoleServer(t, body, http.StatusOK)
	dir, err := stageConsole(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	if got := string(read(".next/static/chunks/page.js")); got != `"https://github.com/DamonZS/Jianmu",children:"Jianmu",alt:"Jianmu",state:"invalidated",event:"hindsight:logo-spin"` {
		t.Fatalf("navigation or state changed incorrectly: %s", got)
	}
	if got := string(read(".next/server/app/api/memories/route.js")); got != api {
		t.Fatalf("changed API handler: %s", got)
	}
	for _, name := range []string{".next/server/app/zh-CN/dashboard.rsc", ".next/server/app/zh-CN/dashboard.html", ".next/server/chunks/ssr/messages_zh-CN.js"} {
		text := strings.ReplaceAll(string(read(name)), `\"`, `"`)
		for _, want := range []string{`"curationActions":"记忆操作"`, `"curationInvalidate":"标记为失效"`, `"curationStateInvalidated":"已失效"`, `"curationRevert":"恢复"`, `"sectionHindsight":"Jianmu 做了什么"`, `Jianmu Wrapped {year}`} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %s: %s", name, want, text)
			}
		}
	}
	for name, width := range map[string]int{"logo.png": 529, "favicon.png": 139, "icon-512.png": 512, "apple-touch-icon.png": 180} {
		config, err := png.DecodeConfig(bytes.NewReader(read("public/" + name)))
		if err != nil || config.Width != width {
			t.Fatalf("%s: width %d, %v", name, config.Width, err)
		}
	}
	if got := string(read("public/manifest.json")); !strings.Contains(got, "Jianmu") {
		t.Fatalf("manifest: %s", got)
	}
	if _, err := stageConsole(t.Context()); err != nil || requests.Load() != 1 {
		t.Fatalf("branded cache: requests=%d, err=%v", requests.Load(), err)
	}
}

func TestConsoleUpdatesExistingUIOffline(t *testing.T) {
	freshConsoleCache(t)
	dir := filepath.Join(appdir.Cache(), "hindsight-console", consoleVersion)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := consoleArchive(t, map[string]string{
		"package/standalone/.next/server/route-cache/APP_PAGE/id/$/zh-CN/dashboard.html": `<title>Hindsight Control Plane</title>`,
	})
	if err := extractPackage(bytes.NewReader(body), dir, "package/standalone/"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(testenv.Marker, t.TempDir())
	if _, err := stageConsole(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(dir, ".next/server/route-cache/APP_PAGE/id/$/zh-CN/dashboard.html"))
	if err != nil || !strings.Contains(string(page), "Jianmu") {
		t.Fatalf("cached page: %s, %v", page, err)
	}
}

func TestConsolePackageRejectsBadHash(t *testing.T) {
	freshConsoleCache(t)
	body := consoleArchive(t, nil)
	useConsoleServer(t, body, http.StatusOK)
	old := consoleSum
	consoleSum = base64.StdEncoding.EncodeToString(make([]byte, 64))
	t.Cleanup(func() { consoleSum = old })
	if _, err := stageConsole(context.Background()); err == nil {
		t.Fatal("bad sha512 accepted")
	}
	if _, err := os.Stat(appdir.Join(appdir.Join(appdir.Cache(), "hindsight-console"), consoleVersion)); err == nil {
		t.Fatal("bad archive was published")
	}
}

func TestConsolePackageIsolatedDoesNotFetch(t *testing.T) {
	freshConsoleCache(t)
	requests := useConsoleServer(t, consoleArchive(t, nil), http.StatusOK)
	t.Setenv(testenv.Marker, t.TempDir())
	if _, err := stageConsole(context.Background()); err == nil {
		t.Fatal("isolated stage unexpectedly succeeded")
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

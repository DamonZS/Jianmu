package hindsight

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/testenv"
)

func TestModelResumeRepairAndProgress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HF_HUB_CACHE", filepath.Join(home, "hub"))
	defer status.Store(nil)
	cfg := Config{On: true, Model: "provider/fast"}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	<-wake
	model := localModel{"repo", "revision", []pinnedFile{
		{"1_Pooling/config.json", 2, fmt.Sprintf("%x", sha256.Sum256([]byte("{}")))},
		{"model.safetensors", 6, fmt.Sprintf("%x", sha256.Sum256([]byte("abcdef")))},
	}}
	dir := filepath.Join(home, "models", model.revision)
	if err := os.MkdirAll(filepath.Join(dir, "1_Pooling"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"1_Pooling/config.json": "{}", "model.safetensors": "broken", "model.safetensors.part": "abc"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var failures, requests atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		failures.Add(1)
		writer.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer first.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.URL.Path != "/repo/resolve/revision/model.safetensors" || request.Header.Get("Range") != "bytes=3-" {
			t.Errorf("unexpected download: %s %s", request.URL.Path, request.Header.Get("Range"))
		}
		view, err := Read()
		if err != nil || view.Stage != "models" || view.Percent == nil || *view.Percent != 25 || view.Config != cfg {
			t.Errorf("progress: %+v, %v", view, err)
		}
		writer.Header().Set("Content-Range", "bytes 3-5/6")
		writer.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(writer, "def")
	}))
	defer mirror.Close()
	for range 2 {
		got := cfg.prepareModels(t.Context(), home, home, []localModel{model}, []string{first.URL, mirror.URL})
		if !slices.Equal(got, []string{filepath.ToSlash(dir)}) || !model.files[1].matches(filepath.Join(dir, model.files[1].name)) {
			t.Fatalf("model not repaired: %v", got)
		}
	}
	if failures.Load() != 1 || requests.Load() != 1 {
		t.Fatalf("re-fetched a valid file: %d/%d", failures.Load(), requests.Load())
	}
	view, err := Read()
	if err != nil || view.Percent == nil || *view.Percent != 100 {
		t.Fatalf("completed download: %+v, %v", view, err)
	}
	report(cfg, "ready", "")
	view, _ = Read()
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "percent") || strings.Contains(string(raw), "stage") {
		t.Fatalf("progress leaked after startup: %s", raw)
	}
}

func TestModelRejectsBadMirrorAndReusesSnapshot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HF_HUB_CACHE", "")
	t.Setenv("HF_HOME", filepath.Join(home, "hf"))
	defer status.Store(nil)
	model := localModel{"org/model", "0123", []pinnedFile{{"config.json", 2, fmt.Sprintf("%x", sha256.Sum256([]byte("{}")))}}}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) { fmt.Fprint(writer, "!!") }))
	defer server.Close()
	cfg := Config{On: true}
	if got := cfg.prepareModels(t.Context(), home, home, []localModel{model}, []string{server.URL}); got != nil {
		t.Fatalf("bad checksum installed: %v", got)
	}
	for _, suffix := range []string{"", ".part"} {
		if _, err := os.Stat(filepath.Join(home, "models", "0123", "config.json"+suffix)); !os.IsNotExist(err) {
			t.Fatal("invalid data left for next attempt")
		}
	}
	snapshot := filepath.Join(home, "hf", "hub", "models--org--model", "snapshots", model.revision)
	if err := os.MkdirAll(snapshot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(testenv.Marker, home)
	if got := cfg.prepareModels(t.Context(), home, home, []localModel{model}, nil); !slices.Equal(got, []string{filepath.ToSlash(snapshot)}) {
		t.Fatalf("existing snapshot ignored: %v", got)
	}
}

func TestPortableArchiveOnlyExtractsTools(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "uv.whl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, name := range []string{"uv.data/scripts/uv", "uv.data/scripts/uvx", "package/extra", "node/node.exe"} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprint(entry, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extractTools(path, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"uv", "uvx", "node.exe"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !strings.HasSuffix(string(data), "/"+name) {
			t.Fatalf("missing portable executable: %q, %v", data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "package")); !os.IsNotExist(err) {
		t.Fatal("installed unrelated package files")
	}
}

func TestBootstrapIsolatedNoSystemTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv(testenv.Marker, home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home)
	defer status.Store(nil)
	if got := serve(context.Background(), nil, Config{On: true}, Models{Extract: "test/fast"}); got != "node" {
		t.Fatalf("empty PATH: %q", got)
	}
	if _, err := os.Stat(filepath.Join(appdir.Cache(), "hindsight", "tools")); !os.IsNotExist(err) {
		t.Fatal("downloaded a runtime in a test sandbox")
	}
}

func TestRuntimeRepairsOnlyBrokenPackage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	data := consoleArchive(t, map[string]string{"package/dist/index.js": "fixed"})
	digest := sha512.Sum512(data)
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		downloads.Add(1)
		if request.URL.Path != "/second.tgz" {
			t.Errorf("reinstalled intact package: %s", request.URL.Path)
		}
		writer.Write(data)
	}))
	defer server.Close()
	previous := runtimeEntries
	t.Cleanup(func() { runtimeEntries = previous })
	runtimeEntries = make(map[string][]pinnedFile)
	packages := make(map[string]any)
	for name, text := range map[string]string{"first": "fixed", "second": "wrong"} {
		target := filepath.Join(dir, name, "dist")
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "index.js"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		runtimeEntries[name] = []pinnedFile{{"dist/index.js", 5, fmt.Sprintf("%x", sha256.Sum256([]byte("fixed")))}}
		packages[name] = map[string]string{"resolved": server.URL + "/" + name + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(digest[:])}
	}
	lock, _ := json.Marshal(map[string]any{"packages": packages})
	for range 2 {
		if err := installRuntime(t.Context(), dir, lock); err != nil {
			t.Fatal(err)
		}
	}
	if downloads.Load() != 1 || !filesMatch(filepath.Join(dir, "second"), runtimeEntries["second"]) {
		t.Fatal("broken runtime was not repaired exactly once")
	}
}

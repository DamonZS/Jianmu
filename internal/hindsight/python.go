package hindsight

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/netproxy"
	"github.com/DamonZS/Jianmu/internal/proc"
)

func preparePython(ctx context.Context, dir, uvx string, env []string) []string {
	if proc.Isolated() {
		return nil
	}
	setup, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && pythonPackages(setup, dir, uvx, append(env, "UV_OFFLINE=1")) {
		return append(env, "UV_OFFLINE=1")
	}
	python := "3.12"
	if runtime.GOOS == "windows" {
		python = "cpython-3.11-windows-x86_64-none"
	}
	managed := append(env, "UV_PYTHON="+python, "UV_PYTHON_PREFERENCE=only-managed", "UV_NO_CONFIG=1", "UV_HTTP_RETRIES=1",
		"UV_CACHE_DIR="+filepath.Join(dir, "uv-cache"), "UV_PYTHON_INSTALL_DIR="+filepath.Join(dir, "python"))
	for _, index := range orderedSources("https://pypi.org/simple", "https://pypi.tuna.tsinghua.edu.cn/simple") {
		candidate := append(managed, "UV_DEFAULT_INDEX="+index)
		if strings.Contains(index, "tsinghua.edu.cn") {
			candidate = append(candidate, "UV_PYTHON_INSTALL_MIRROR=https://registry.npmmirror.com/-/binary/python-build-standalone")
		}
		if pythonPackages(setup, dir, uvx, append(candidate, "UV_OFFLINE=1")) ||
			pythonPackages(setup, dir, uvx, netproxy.EnvDownloads(candidate)) {
			return append(candidate, "UV_OFFLINE=1")
		}
	}
	return nil
}

func pythonPackages(ctx context.Context, dir, uvx string, env []string) bool {
	for _, name := range []string{"hindsight-embed", "hindsight-api"} {
		cmd := proc.CommandContext(ctx, uvx, "--from", name+"@1.4.1", "python", "-c",
			`import importlib.util, sys; sys.exit(importlib.util.find_spec(sys.argv[1]) is None)`, strings.ReplaceAll(name, "-", "_"))
		cmd.Dir, cmd.Env = dir, env
		if cmd.Run() != nil {
			return false
		}
	}
	return true
}

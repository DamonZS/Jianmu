package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCodexPluginArguments(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "market with spaces")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		in   CodexPluginChange
		want []string
	}{
		{CodexPluginChange{Action: "add-marketplace", Source: dir}, []string{"marketplace", "add", "--json", "--", dir}},
		{CodexPluginChange{Action: "add-marketplace", Source: "owner/repo"}, []string{"marketplace", "add", "--json", "--", "owner/repo"}},
		{CodexPluginChange{Action: "add-marketplace", Source: "https://git.example/owner/repo.git"}, []string{"marketplace", "add", "--json", "--", "https://git.example/owner/repo.git"}},
		{CodexPluginChange{Action: "add-marketplace", Source: "ssh://git@git.example:2222/owner/repo.git"}, []string{"marketplace", "add", "--json", "--", "ssh://git@git.example:2222/owner/repo.git"}},
		{CodexPluginChange{Action: "upgrade-marketplace", Marketplace: "market"}, []string{"marketplace", "upgrade", "--json", "--", "market"}},
		{CodexPluginChange{Action: "remove-marketplace", Marketplace: "market"}, []string{"marketplace", "remove", "--json", "--", "market"}},
		{CodexPluginChange{Action: "install-plugin", Marketplace: "market", Plugin: "sample"}, []string{"add", "--json", "--", "sample@market"}},
		{CodexPluginChange{Action: "remove-plugin", Marketplace: "market", Plugin: "sample"}, []string{"remove", "--json", "--", "sample@market"}},
	} {
		args, err := tt.in.args()
		if err != nil || !slices.Equal(args, tt.want) {
			t.Errorf("%+v: %v, %v; want %v", tt.in, args, err, tt.want)
		}
	}
	for _, source := range []string{"--enable", "./market", filepath.Join(dir, "not-there"), "ext::tool", "file:///repo", "owner/repo\n", "https://identity@git.example/owner/repo.git", "https://a:b@git.example/owner/repo.git", "https://git.example/owner/repo.git?query=value"} {

		if args, err := (CodexPluginChange{Action: "add-marketplace", Source: source}).args(); err == nil || len(args) != 0 {
			t.Errorf("source %q accepted: %v", source, args)
		}
	}
	for _, in := range []CodexPluginChange{
		{Action: "upgrade-marketplace"},
		{Action: "upgrade-marketplace", Marketplace: "--all"},
		{Action: "install-plugin", Marketplace: "market", Plugin: "x@y"},
		{Action: "remove-plugin", Marketplace: "market", Plugin: "../x"},
		{Action: "remove-marketplace", Marketplace: "market", Source: dir},
		{Action: "add-marketplace", Source: dir, Marketplace: "other"},
		{Action: "refresh-everything"},
	} {
		if args, err := in.args(); err == nil || len(args) != 0 {
			t.Errorf("%+v accepted: %v", in, args)
		}
	}
}

func TestCodexPluginRefusalDoesNotEchoDiagnostics(t *testing.T) {
	const privateDetail = "private CLI diagnostic"
	diagnostic := "Error: plugin `sample` is not available for install in marketplace `market`\nCaused by: " + privateDetail

	if text := codexPluginRefusal(diagnostic).Error(); !strings.Contains(text, "not available for install") || strings.Contains(text, privateDetail) {
		t.Fatalf("unsafe or unhelpful refusal: %q", text)
	}
}

// Run explicitly with a directory containing Codex CLI 0.172.0 on the host.
func TestCodexPluginsNative(t *testing.T) {
	binDir := os.Getenv("JIANMU_CODEX_PLUGIN_TEST_BIN_DIR")
	if !filepath.IsAbs(binDir) {
		t.Skip("set JIANMU_CODEX_PLUGIN_TEST_BIN_DIR to the absolute directory containing Codex CLI 0.172.0")
	}
	h := t.TempDir()
	codexHome := filepath.Join(h, "codex")
	for key, value := range map[string]string{
		"HOME": h, "USERPROFILE": h, "CODEX_HOME": codexHome,
		"PATH":       binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HTTP_PROXY": "http://127.0.0.1:1", "HTTPS_PROXY": "http://127.0.0.1:1", "ALL_PROXY": "http://127.0.0.1:1", "NO_PROXY": "",
		"GIT_ALLOW_PROTOCOL": "file", "OPENAI_API_KEY": "", "CODEX_API_KEY": "",
	} {
		t.Setenv(key, value)
	}
	if err := os.Mkdir(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h, "fixture market")
	for p, data := range map[string]string{
		".agents/plugins/marketplace.json":           `{"name":"offline-fixture","plugins":[{"name":"sample","source":{"source":"local","path":"./plugins/sample"},"policy":{"installation":"AVAILABLE","authentication":"ON_INSTALL"},"category":"Utility"},{"name":"withheld","source":{"source":"local","path":"./plugins/withheld"},"policy":{"installation":"NOT_AVAILABLE","authentication":"ON_INSTALL"},"category":"Utility"}]}`,
		"plugins/sample/.codex-plugin/plugin.json":   `{"name":"sample","version":"1.0.0"}`,
		"plugins/withheld/.codex-plugin/plugin.json": `{"name":"withheld","version":"1.0.0"}`,
	} {
		p = filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() CodexPluginsView {
		t.Helper()
		view, err := ReadCodexPlugins(t.Context())
		if err != nil || view.Home != codexHome || view.Marketplaces == nil || view.Plugins == nil {
			t.Fatalf("read Codex plugins: %+v, %v", view, err)
		}
		return view
	}
	change := func(in CodexPluginChange) {
		t.Helper()
		if err := ChangeCodexPlugins(t.Context(), in); err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	const market = "offline-fixture"
	if view := read(); len(view.Marketplaces) != 0 || len(view.Plugins) != 0 {
		t.Fatalf("fresh Codex home: %+v", view)
	}
	change(CodexPluginChange{Action: "add-marketplace", Source: dir})
	view := read()
	if len(view.Marketplaces) != 1 || view.Marketplaces[0].Name != market || filepath.Clean(view.Marketplaces[0].Root) != dir {
		t.Fatalf("marketplace list: %+v", view.Marketplaces)
	}
	for _, want := range []CodexPlugin{{Name: "sample", Marketplace: market}, {Name: "withheld", Marketplace: market, Unavailable: true}} {
		if !slices.Contains(view.Plugins, want) {
			t.Fatalf("missing %+v in %+v", want, view.Plugins)
		}
	}
	if err := ChangeCodexPlugins(t.Context(), CodexPluginChange{Action: "install-plugin", Marketplace: market, Plugin: "withheld"}); err == nil || !strings.Contains(err.Error(), "not available for install") {
		t.Fatalf("native plugin policy refusal: %v", err)
	}
	if err := ChangeCodexPlugins(t.Context(), CodexPluginChange{Action: "upgrade-marketplace", Marketplace: market}); err == nil || !strings.Contains(err.Error(), "not configured as a Git marketplace") {
		t.Fatalf("native refusal to refresh a local directory: %v", err)
	}
	change(CodexPluginChange{Action: "install-plugin", Marketplace: market, Plugin: "sample"})
	if view = read(); !slices.Contains(view.Plugins, CodexPlugin{Name: "sample", Marketplace: market, Installed: true}) || slices.Contains(view.Plugins, CodexPlugin{Name: "withheld", Marketplace: market, Installed: true}) {
		t.Fatalf("after installation: %+v", view.Plugins)
	}
	change(CodexPluginChange{Action: "remove-plugin", Marketplace: market, Plugin: "sample"})
	if view = read(); !slices.Contains(view.Plugins, CodexPlugin{Name: "sample", Marketplace: market}) {
		t.Fatalf("after uninstall: %+v", view.Plugins)
	}
	change(CodexPluginChange{Action: "remove-marketplace", Marketplace: market})
	if view = read(); len(view.Marketplaces) != 0 || len(view.Plugins) != 0 {
		t.Fatalf("after marketplace removal: %+v", view)
	}
}

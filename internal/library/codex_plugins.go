package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/DamonZS/Jianmu/internal/lazyre"
	"github.com/DamonZS/Jianmu/internal/proc"
)

type CodexPluginsView struct {
	Home         string             `json:"home"`
	Marketplaces []CodexMarketplace `json:"marketplaces"`
	Plugins      []CodexPlugin      `json:"plugins"`
}

type CodexMarketplace struct {
	Name   string `json:"name"`
	Source string `json:"source,omitempty"`
	Root   string `json:"root,omitempty"`
}

type CodexPlugin struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace"`
	Description string `json:"description,omitempty"`
	Installed   bool   `json:"installed"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

type CodexPluginChange struct {
	Action      string `json:"action"`
	Source      string `json:"source"`
	Marketplace string `json:"marketplace"`
	Plugin      string `json:"plugin"`
}

type codexPluginRow struct {
	Name            string `json:"name"`
	MarketplaceName string `json:"marketplaceName"`
	Description     string `json:"description"`
	InstallPolicy   string `json:"installPolicy"`
}

// ReadCodexPlugins asks the host CLI, leaving marketplace refresh to the user.
func ReadCodexPlugins(ctx context.Context) (CodexPluginsView, error) {
	view := CodexPluginsView{Home: codexDir(), Marketplaces: []CodexMarketplace{}, Plugins: []CodexPlugin{}}
	var markets struct {
		Marketplaces []struct {
			Name              string `json:"name"`
			Root              string `json:"root"`
			MarketplaceSource struct {
				Source string `json:"source"`
			} `json:"marketplaceSource"`
		} `json:"marketplaces"`
	}
	var plugins struct {
		Installed []codexPluginRow `json:"installed"`
		Available []codexPluginRow `json:"available"`
	}
	if err := runCodexPlugin(ctx, view.Home, &markets, "marketplace", "list", "--json"); err != nil {
		return view, err
	}
	if err := runCodexPlugin(ctx, view.Home, &plugins, "list", "--available", "--json"); err != nil {
		return view, err
	}
	if markets.Marketplaces == nil || plugins.Installed == nil || plugins.Available == nil {
		return view, errCodexPluginJSON
	}
	for _, m := range markets.Marketplaces {
		source := m.MarketplaceSource.Source
		if !codexMarketplaceSource(source) {
			source = ""
		}
		view.Marketplaces = append(view.Marketplaces, CodexMarketplace{Name: m.Name, Root: m.Root, Source: source})
	}
	for _, group := range []struct {
		rows      []codexPluginRow
		installed bool
	}{{plugins.Installed, true}, {plugins.Available, false}} {
		for _, p := range group.rows {
			view.Plugins = append(view.Plugins, CodexPlugin{
				Name: p.Name, Marketplace: p.MarketplaceName, Description: p.Description,
				Installed: group.installed, Unavailable: p.InstallPolicy == "NOT_AVAILABLE",
			})
		}
	}
	return view, nil
}

// ChangeCodexPlugins delegates exactly one selected action to Codex.
func ChangeCodexPlugins(ctx context.Context, in CodexPluginChange) error {
	args, err := in.args()
	if err != nil {
		return err
	}
	var result struct {
		Errors []json.RawMessage `json:"errors"`
	}
	if err := runCodexPlugin(ctx, codexDir(), &result, args...); err != nil {
		return err
	}
	if len(result.Errors) != 0 {
		return errors.New("Codex could not refresh the selected marketplace. Check the Codex CLI for details.")
	}
	return nil
}

var codexPluginName = lazyre.New(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var codexRepoName = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var codexGitSSH = lazyre.New(`^git@[A-Za-z0-9][A-Za-z0-9.-]*:[A-Za-z0-9_./-]+$`)

func (in CodexPluginChange) args() ([]string, error) {
	switch in.Action {
	case "add-marketplace":
		if in.Marketplace != "" || in.Plugin != "" || !codexMarketplaceSource(in.Source) {
			return nil, errors.New("give one marketplace source: an absolute directory, a Git URL without credentials, or owner/repo")
		}
		if filepath.IsAbs(in.Source) {
			if stat, err := os.Stat(in.Source); err != nil || !stat.IsDir() {
				return nil, errors.New("the marketplace source is not a readable directory")
			}
		}
		return []string{"marketplace", "add", "--json", "--", in.Source}, nil
	case "upgrade-marketplace", "remove-marketplace":
		if in.Source != "" || in.Plugin != "" || !codexPluginName.MatchString(in.Marketplace) {
			return nil, errors.New("name one marketplace")
		}
		op := strings.TrimSuffix(in.Action, "-marketplace")
		return []string{"marketplace", op, "--json", "--", in.Marketplace}, nil
	case "install-plugin", "remove-plugin":
		if in.Source != "" || !codexPluginName.MatchString(in.Marketplace) || !codexPluginName.MatchString(in.Plugin) {
			return nil, errors.New("name one plugin and its marketplace")
		}
		op := "add"
		if in.Action == "remove-plugin" {
			op = "remove"
		}
		return []string{op, "--json", "--", in.Plugin + "@" + in.Marketplace}, nil
	default:
		return nil, errors.New("unknown Codex plugin action")
	}
}

func codexMarketplaceSource(s string) bool {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	if filepath.IsAbs(s) || codexRepoName.MatchString(s) || codexGitSSH.MatchString(s) {
		return true
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.Path == "" || u.Path == "/" || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(s, "#\\") {
		return false
	}
	return u.Scheme == "https" && u.User == nil || u.Scheme == "ssh" && (u.User == nil || u.User.String() == "git")
}

var errCodexPluginJSON = errors.New("Codex returned an unexpected plugin response. Check your Codex CLI version.")

func runCodexPlugin(ctx context.Context, home string, result any, args ...string) error {
	bin := proc.FindTool("codex")
	if !filepath.IsAbs(bin) {
		return errors.New("Codex CLI was not found on this computer")
	}
	args = append([]string{"plugin"}, args...)
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(bin), ".exe") {
		// npm's .cmd interpolates arguments through cmd.exe. Run the same JS entry directly.
		dir := filepath.Dir(bin)
		entry := filepath.Join(dir, "node_modules", "@openai", "codex", "bin", "codex.js")
		node := proc.ToolIn("node", []string{dir})
		if node == "" {
			node = proc.FindTool("node")
		}
		if st, err := os.Stat(entry); err != nil || st.IsDir() || !filepath.IsAbs(node) || !strings.EqualFold(filepath.Ext(node), ".exe") {
			return errors.New("a shell-free Codex CLI was not found; install the native Codex CLI")
		}
		bin, args = node, append([]string{entry}, args...)
	}
	if !filepath.IsAbs(home) {
		return errors.New("could not determine the local Codex home")
	}
	work, err := os.MkdirTemp("", "jianmu-codex-plugins-")
	if err != nil {
		return errors.New("could not create a working directory for Codex")
	}
	defer os.RemoveAll(work)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := proc.CommandContext(ctx, bin, args...)
	cmd.Dir = work
	cmd.Env = append(cmd.Environ(), "CODEX_HOME="+home, "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("Codex plugin command was canceled or timed out")
		}
		return codexPluginRefusal(stderr.String())
	}
	if !bytes.HasPrefix(bytes.TrimSpace(out), []byte("{")) || json.Unmarshal(out, result) != nil {
		return errCodexPluginJSON
	}
	return nil
}

// Codex diagnostics may include paths, Git credentials or authentication output.
// Preserve known native refusal reasons without forwarding any of that output.
func codexPluginRefusal(stderr string) error {
	switch s := strings.ToLower(stderr); {
	case strings.Contains(s, "not available for install"):
		return errors.New("Codex refused to install this plugin: it is not available for install")
	case strings.Contains(s, "is not configured as a git marketplace"):
		return errors.New("Codex cannot refresh a marketplace that is not configured as a Git marketplace")
	case strings.Contains(s, "was not found in marketplace"):
		return errors.New("Codex could not find the selected plugin in that marketplace")
	case strings.Contains(s, "authentication") || strings.Contains(s, "sign in") || strings.Contains(s, "not logged in"):
		return errors.New("Codex refused the operation because authentication is required or failed")
	case strings.Contains(s, "disabled") || strings.Contains(s, "not allowed") || strings.Contains(s, "policy"):
		return errors.New("Codex refused the operation under its current plugin settings or policy")
	default:
		return errors.New("Codex plugin command failed. Check the Codex CLI for details.")
	}
}

package library

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/DamonZS/Jianmu/internal/gateway"
)

// pluginProjects is a sandbox with the acme-kit plugin in the library,
// given to no agent user-wide, and two projects.
func pluginProjects(t *testing.T) (h, a, b string) {
	t.Helper()
	h = sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{}))
	a, b = filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, d := range []string{a, b} {
		gitInit(t, d)
		ok(t)(AddProject(d))
	}
	return
}

func there(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("%s: %v", path, err)
	}
}

// A plugin given to a project (jinpwng on X) puts each of its parts where
// each agent reads a project's own, in that agent's shape, and nowhere
// else; taken out, all of it comes out again, the files jianmu made too.
func TestProjectPluginEachPartInTheProject(t *testing.T) {
	h, a, b := pluginProjects(t)
	res := ok(t)(ProjectPlugin(a, "acme-kit", []string{"claude", "codex", "pi"}))
	if len(res.Problems) > 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	for _, rel := range []string{".claude/skills/tdd", ".agents/skills/tdd", ".claude/agents/reviewer.md", ".codex/agents/reviewer.toml"} {
		there(t, filepath.Join(a, rel))
	}
	for _, rel := range []string{".mcp.json", ".codex/config.toml", ".pi/mcp.json"} {
		if got := read(t, filepath.Join(a, rel)); !strings.Contains(got, "acme-db") {
			t.Errorf("%s lacks the plugin's server:\n%s", rel, got)
		}
	}
	claude := read(t, filepath.Join(a, ".claude/settings.local.json"))
	for _, want := range []string{"echo done", "lint.sh", "compacting", `"Bash"`} {
		if !strings.Contains(claude, want) {
			t.Errorf(".claude/settings.local.json lacks %q:\n%s", want, claude)
		}
	}
	codex := read(t, filepath.Join(a, ".codex/hooks.json"))
	if !strings.Contains(codex, "echo done") || !strings.Contains(codex, "lint.sh") {
		t.Errorf(".codex/hooks.json lacks the plugin's hooks:\n%s", codex)
	}
	if strings.Contains(codex, "compacting") {
		t.Errorf("codex was given Claude Code's own event:\n%s", codex)
	}
	// nothing user-wide, nothing in the other project
	if got := read(t, filepath.Join(h, ".claude/settings.json")); strings.Contains(got, "echo done") {
		t.Errorf("the user-wide settings got the plugin's hooks:\n%s", got)
	}
	for _, p := range []string{filepath.Join(h, ".claude/skills/tdd"), filepath.Join(h, ".codex/hooks.json"), filepath.Join(h, ".claude/agents/reviewer.md")} {
		gone(t, p)
	}
	for _, rel := range []string{".claude", ".codex", ".agents", ".pi", ".mcp.json"} {
		gone(t, filepath.Join(b, rel))
	}
	// kept out of git
	g, _ := gitOf(a)
	ex := read(t, filepath.Join(g.Common, "info", "exclude"))
	for _, rel := range []string{".codex/hooks.json", ".mcp.json", ".claude/skills/tdd"} {
		if !strings.Contains(ex, "/"+rel+"\n") {
			t.Errorf("%s isn't in info/exclude:\n%s", rel, ex)
		}
	}
	v := View0(t)
	if len(v.Projects) != 2 || len(v.Projects[0].Plugins["acme-kit"])+len(v.Projects[1].Plugins["acme-kit"]) != 3 {
		t.Errorf("the page's projects: %+v", v.Projects)
	}

	res = ok(t)(ProjectPlugin(a, "acme-kit", nil))
	if len(res.Problems) > 0 {
		t.Fatalf("problems taking it out: %+v", res.Problems)
	}
	for _, rel := range []string{".claude", ".codex", ".agents", ".pi", ".mcp.json"} {
		gone(t, filepath.Join(a, rel))
	}
}

// Taking a plugin out of a project takes out only what jianmu wrote for
// it: the user's own entries and files in the same files stay, one of the
// plugin's the user edited since stays as they left it, and a skill the
// project has of its own stays though the plugin had it too.
func TestProjectPluginWithdrawLeavesTheUsers(t *testing.T) {
	_, a, _ := pluginProjects(t)
	write(t, filepath.Join(a, ".claude/settings.local.json"), `{
  // mine
  "permissions": {"allow": ["Bash(ls)"]},
  "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "echo mine"}]}]}
}
`)
	write(t, filepath.Join(a, ".mcp.json"), `{"mcpServers":{"mine":{"command":"mine"}}}`)
	ok(t)(ProjectSkill(a, "tdd", []string{"claude"}))
	ok(t)(ProjectPlugin(a, "acme-kit", []string{"claude", "codex"}))
	settings := filepath.Join(a, ".claude/settings.local.json")
	got := read(t, settings)
	if !strings.Contains(got, "echo mine") || !strings.Contains(got, "echo done") {
		t.Fatalf("settings.local.json:\n%s", got)
	}
	// the user edits one of the plugin's hooks, and its subagent
	write(t, settings, strings.Replace(got, `"echo done"`, `"echo done && say hi"`, 1))
	rev := filepath.Join(a, ".claude/agents/reviewer.md")
	write(t, rev, read(t, rev)+"\nAlso check the tests.\n")

	res := ok(t)(ProjectPlugin(a, "acme-kit", []string{}))
	if len(res.Problems) > 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	got = read(t, settings)
	for _, want := range []string{"// mine", "Bash(ls)", "echo mine", "echo done && say hi"} {
		if !strings.Contains(got, want) {
			t.Errorf("settings.local.json lost %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "lint.sh") || strings.Contains(got, "compacting") {
		t.Errorf("the plugin's other hooks stayed:\n%s", got)
	}
	if !strings.Contains(read(t, rev), "Also check the tests.") {
		t.Error("the edited subagent was taken away")
	}
	there(t, filepath.Join(a, ".claude/skills/tdd"))
	gone(t, filepath.Join(a, ".agents/skills/tdd"))
	gone(t, filepath.Join(a, ".codex/agents/reviewer.toml"))
	gone(t, filepath.Join(a, ".codex/hooks.json"))
	mcp := read(t, filepath.Join(a, ".mcp.json"))
	if !strings.Contains(mcp, `"mine"`) || strings.Contains(mcp, "acme-db") {
		t.Errorf(".mcp.json:\n%s", mcp)
	}
	// nothing left of jianmu's records of the hooks
	l := loadT(t)
	if p := l.project(a); p == nil || len(p.HookRecs) > 0 || len(p.Plugins) > 0 {
		t.Errorf("records left: %+v", p)
	}
}

// A plugin turned off gives a project nothing while it is off, and one
// removed from the library leaves every project it was in.
func TestProjectPluginFollowsTheLibrary(t *testing.T) {
	_, a, _ := pluginProjects(t)
	ok(t)(ProjectPlugin(a, "acme-kit", []string{"claude"}))
	there(t, filepath.Join(a, ".claude/settings.local.json"))
	ok(t)(PluginOn("acme-kit", false))
	for _, rel := range []string{".claude", ".mcp.json"} {
		gone(t, filepath.Join(a, rel))
	}
	ok(t)(PluginOn("acme-kit", true))
	there(t, filepath.Join(a, ".claude/skills/tdd"))
	there(t, filepath.Join(a, ".claude/settings.local.json"))
	ok(t)(RemovePlugin("acme-kit"))
	for _, rel := range []string{".claude", ".mcp.json"} {
		gone(t, filepath.Join(a, rel))
	}
	if p := loadT(t).project(a); p == nil || len(p.Plugins) > 0 {
		t.Errorf("the project still has it: %+v", p)
	}
}

// Codex reads a project's hooks only from its own .codex/hooks.json, and
// trusts each by where it is: an entry of the plugin's taken out from
// before one of the user's moves the user's trust with it.
func TestProjectPluginCodexTrustFollows(t *testing.T) {
	h, a, _ := pluginProjects(t)
	ok(t)(ProjectPlugin(a, "acme-kit", []string{"codex"}))
	hooks := filepath.Join(a, ".codex/hooks.json")
	got := read(t, hooks)
	// the user adds a Stop hook of their own after the plugin's, and
	// trusts it
	got = strings.Replace(got, `"command": "echo done"`, `"command": "echo done"}]},{"hooks":[{"type":"command","command":"echo mine"`, 1)
	if !strings.Contains(got, "echo mine") {
		t.Fatalf("couldn't add the user's hook:\n%s", read(t, hooks))
	}
	write(t, hooks, got)
	cfg := filepath.Join(h, ".codex/config.toml")
	write(t, cfg, "[hooks.state."+strconv.Quote(hooks+":stop:1:0")+"]\ntrusted_hash = \"sha256:x\"\n")
	ok(t)(ProjectPlugin(a, "acme-kit", nil))
	if got := read(t, hooks); !strings.Contains(got, "echo mine") || strings.Contains(got, "echo done") {
		t.Errorf("hooks.json:\n%s", got)
	}
	if got := read(t, cfg); !strings.Contains(got, strconv.Quote(hooks+":stop:0:0")) {
		t.Errorf("the user's trust didn't move with their hook:\n%s", got)
	}
}

func loadT(t *testing.T) *Library {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestProjectPluginPreservesInstructionsCommandsAndRules(t *testing.T) {
	_, dir, _ := pluginProjects(t)
	text := "Keep the project's own instructions."
	agents := []string{"claude", "codex"}
	ok(t)(ProjectInstructions(dir, ProjectInstr{Text: &text, Agents: &agents}))
	command := Command{Name: "check-project", Prompt: "Check this project.", Agents: []string{"claude"}}
	rule := Rule{Name: "project-style", Body: "Keep project style.", Agents: []string{"claude"}}
	ok(t)(SaveCommand("", command))
	ok(t)(SaveRule("", rule))
	before := loadT(t)
	plugin := *before.plugin("acme-kit")
	ok(t)(ProjectPlugin(dir, "acme-kit", agents))
	ok(t)(ProjectPlugin(dir, "acme-kit", nil))
	for _, rel := range []string{"CLAUDE.md", "AGENTS.md"} {
		if !strings.Contains(read(t, filepath.Join(dir, rel)), text) {
			t.Fatalf("lost project instructions: %s", rel)
		}
	}
	after := loadT(t)
	if after.command(command.Name) == nil || after.rule(rule.Name) == nil {
		t.Fatal("plugin withdrawal removed Commands or Rules")
	}
	if current := after.plugin(plugin.Name); current == nil || current.Source != plugin.Source || current.Version != plugin.Version {
		t.Fatalf("plugin identity changed: %+v", current)
	}
	if project := after.project(dir); len(project.Skills) != 0 || len(project.Servers) != 0 || len(project.Subagents) != 0 {
		t.Fatalf("plugin components leaked into the project's own sets: %+v", project)
	}
}

func TestProjectPluginFollowsWorktreesAndProjectRemoval(t *testing.T) {
	_, dir, _ := pluginProjects(t)
	ok(t)(ProjectPlugin(dir, "acme-kit", []string{"claude"}))
	worktree := filepath.Join(filepath.Dir(dir), "plugin-worktree")
	gitdir := filepath.Join(dir, ".git", "worktrees", "plugin-worktree")
	write(t, filepath.Join(worktree, ".git"), "gitdir: "+gitdir+"\n")
	write(t, filepath.Join(gitdir, "gitdir"), filepath.Join(worktree, ".git")+"\n")
	write(t, filepath.Join(gitdir, "commondir"), "../..\n")
	keepProjectTrees()
	for _, rel := range []string{".claude/skills/tdd", ".claude/agents/reviewer.md", ".claude/settings.local.json", ".mcp.json"} {
		there(t, filepath.Join(worktree, rel))
	}
	ok(t)(RemoveProject(dir, false))
	for _, folder := range []string{dir, worktree} {
		for _, rel := range []string{".claude", ".mcp.json"} {
			gone(t, filepath.Join(folder, rel))
		}
	}
}

func TestProjectPluginRouterKeepsProjectScope(t *testing.T) {
	home, dir, _ := pluginProjects(t)
	write(t, filepath.Join(home, ".claude.json"), "{}\n")
	ok(t)(SetMCPHub(true))
	ok(t)(ProjectPlugin(dir, "acme-kit", []string{"claude", "codex"}))
	library := loadT(t)
	for _, id := range []string{"claude", "codex"} {
		if servers := library.hubServers(id); len(servers) != 0 {
			t.Fatalf("project plugin leaked to global %s: %+v", id, servers)
		}
		servers := library.hubServers(id + gateway.HubProjectSep + projectKey(dir))
		if len(servers) != 1 || servers[0].Name != "acme-db" {
			t.Fatalf("project router lacks plugin server for %s: %+v", id, servers)
		}
	}
	if len(library.project(dir).Servers) != 0 {
		t.Fatal("router lookup changed the project's own servers")
	}
	ok(t)(ProjectPlugin(dir, "acme-kit", nil))
	library = loadT(t)
	if servers := library.hubServers("claude" + gateway.HubProjectSep + projectKey(dir)); len(servers) != 0 {
		t.Fatalf("withdrawn plugin is still routed: %+v", servers)
	}
}

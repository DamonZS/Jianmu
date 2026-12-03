package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/DamonZS/Jianmu/internal/agent"
)

// helpAsked is whether args ask for help rather than for the command to
// run: -h or --help anywhere, or help as the word after the command. It
// is looked at before run does anything, since a command that took
// --help for a value acted on it: `jianmu snow --help` set Snow's model
// to "--help", which took jianmu out of it (#1457), and `jianmu serve
// --help` started a gateway.
func helpAsked(args []string) bool {
	// what jianmu is started with by others (Claude Code's MCP helper, the
	// Agents page's dry run, a link, Windows' -Embedding) never carries
	// an exact -h, --help or help
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return len(args) > 1 && args[1] == "help"
}

// helpFor is what `jianmu <command> --help` prints: the command's own
// usage where it has one, its lines of jianmu's usage otherwise, an
// agent's forms and fields for an agent, and the whole usage for
// anything else.
func helpFor(args []string) string {
	cmd := args[0]
	switch cmd {
	case "-h", "--help", "help":
		return usage
	case "model":
		if len(args) > 1 && (args[1] == "spec" || args[1] == "specs") {
			return specUsage
		}
		return modelUsage
	case "group", "groups":
		if len(args) > 1 && (args[1] == "rule" || args[1] == "rules") {
			return ruleUsage
		}
		return groupUsage
	case "library", "lib":
		if len(args) > 1 && (args[1] == "project" || args[1] == "projects") {
			return "  " + libraryProjectUsage
		}
		return "  " + libraryUsage
	case "plugin", "plugins":
		return pluginUsage
	case "quota", "quotas":
		return quotaUsage
	case "statusline":
		return statuslineUsage
	case "status":
		return statusUsage
	case "mtls":
		return mtlsUsage
	case "https":
		return httpsUsage
	case "heap":
		return heapUsage
	case "cpu":
		return cpuUsage
	case "goroutines":
		return goroutinesUsage
	case "log", "logs":
		return logUsage
	case "sessions":
		if len(args) > 1 {
			switch args[1] {
			case "search":
				return sessionsSearchUsage
			case "show":
				return sessionsShowUsage
			}
		}
		return sessionsUsage
	case "search":
		return searchUsage
	case "artifacts", "artifact":
		return artifactsUsage
	case "tool", "tools":
		return toolUsage
	case "visible":
		return visibleUsage
	case "webdav", "dav":
		return webdavUsage
	case "s3":
		return s3Usage
	case "github":
		return githubUsage
	case "claude-code":
		return claudeCodeUsage
	case "settings":
		return settingsUsage
	case "list":
		cmd = "ls"
	case "account":
		cmd = "accounts"
	case "app", "gui":
		cmd = ""
	}
	if cmd != "" && !strings.HasPrefix(cmd, "-") {
		if lines := usageLines(cmd); lines != "" {
			return lines
		}
	}
	if a, err := agent.Find(cmd); err == nil && cmd != "" {
		return agentHelp(a)
	}
	return usage
}

// usageLines are the lines of jianmu's usage for `jianmu <cmd>`, with the
// lines that carry on from them.
func usageLines(cmd string) string {
	var b strings.Builder
	in := false
	for _, l := range strings.Split(usage, "\n") {
		if rest, ok := strings.CutPrefix(l, "  jianmu "); ok {
			in = rest == cmd || strings.HasPrefix(rest, cmd+" ")
		} else if !strings.HasPrefix(l, "          ") {
			in = false
		}
		if in {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// agentHelp is `jianmu <agent> --help`: the forms that set it, and its
// fields.
func agentHelp(a *agent.Agent) string {
	var b strings.Builder
	id := a.ID
	fmt.Fprintf(&b, "%s\n\n", a.Name)
	fmt.Fprintf(&b, "  jianmu %s                  show it\n", id)
	if len(a.Fields) == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "  jianmu %s <model>          set its model   (jianmu models %s lists them)\n", id, id)
	fmt.Fprintf(&b, "  jianmu %s <field>          show one field\n", id)
	fmt.Fprintf(&b, "  jianmu %s <field> <value>  set another field\n", id)
	fmt.Fprintf(&b, "  jianmu %s default          take jianmu out: back on what it had before\n", id)
	fmt.Fprintf(&b, "  jianmu %s <field> default  that field back to its own default\n", id)
	if a.Start != nil {
		bin := a.Start().Bin
		fmt.Fprintf(&b, "  jianmu %s run [args…]      start %s, on jianmu while its model is jianmu's (what your shell's %s runs)\n", id, bin, bin)
		fmt.Fprintf(&b, "  jianmu %s env              the variables and model it is started with\n", id)
	}
	if a.ID == "claude" {
		fmt.Fprintf(&b, "  jianmu %s run [args…]      start Claude Code through jianmu, a plain claude left as it is (what claude-jianmu runs)\n", id)
		fmt.Fprintf(&b, "  jianmu %s launcher [add|remove]   the claude-jianmu command\n", id)
	}
	if a.ID == "claude-desktop" {
		fmt.Fprintf(&b, "  jianmu %s launcher [add|remove]   Claude Jianmu.app (macOS): Desktop on jianmu in a folder of its own, your own Claude Desktop left signed in\n", id)
	}
	var keys []string
	for _, f := range a.Fields {
		keys = append(keys, f.Key)
	}
	fmt.Fprintf(&b, "\nfields: %s\n", strings.Join(keys, ", "))
	// Claude Code's tiers are named as its model's aliases are
	var both []string
	for _, f := range a.Fields {
		if slices.Contains(a.ModelAliases, f.Key) {
			both = append(both, f.Key)
		}
	}
	if n := len(both); n > 0 {
		names := both[0]
		if n > 1 {
			names = strings.Join(both[:n-1], ", ") + " and " + both[n-1]
		}
		fmt.Fprintf(&b, "  %s alone name the %s: jianmu %s %s sets its %s to %s\n", names, a.Fields[0].Label, id, both[0], a.Fields[0].Label, both[0])
		// they are the agent's own models, not jianmu's: setting one takes
		// jianmu out (#2000, read as a query of the tier)
		fmt.Fprintf(&b, "  they are %s's own models, not jianmu's: setting one takes jianmu out; jianmu %s alone shows each\n", a.Name, id)
	}
	return b.String()
}

// flagArg is an argument to `jianmu <agent> …` that is a flag, which no
// agent form takes: it is said to be one, rather than set as a model or a
// field's value. A negative number is a value.
func flagArg(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		if _, err := strconv.ParseFloat(a, 64); err == nil {
			continue
		}
		return a
	}
	return ""
}

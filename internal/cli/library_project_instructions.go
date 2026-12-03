package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/DamonZS/Jianmu/internal/library"
)

func projectInstrCmd(rest []string, usage func() error) error {
	if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
		return usage()
	}
	dir, err := projectDir(rest[0])
	if err != nil {
		return err
	}
	if len(rest) == 1 || len(rest) == 2 && rest[1] == "--json" {
		return showProjectInstr(dir, len(rest) == 2)
	}
	var change library.ProjectInstr
	switch rest[1] {
	case "text":
		var text string
		switch args := rest[2:]; {
		case len(args) == 1 && args[0] == "-":
			body, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			text = string(body)
		case len(args) == 2 && args[0] == "--file":
			body, err := os.ReadFile(args[1])
			if err != nil {
				return err
			}
			text = string(body)
		case len(args) > 0 && !strings.HasPrefix(args[0], "-"):
			text = strings.Join(args, " ")
		default:
			return usage()
		}
		change.Text = &text
		view, err := library.Read(nil)
		if err != nil {
			return err
		}
		if project := projectView(view, dir); project != nil && len(project.InstrAgents) == 0 && strings.TrimSpace(text) != "" {
			ids := defaultInstrAgents(view)
			if len(ids) == 0 {
				return fmt.Errorf("no agent here reads a project's instructions file jianmu knows of")
			}
			change.Agents = &ids
		}
	case "agents":
		if len(rest) != 3 {
			return usage()
		}
		ids, err := projectInstrAgents(rest[2])
		if err != nil {
			return err
		}
		change.Agents = &ids
	default:
		return usage()
	}
	result, err := library.ProjectInstructions(dir, change)
	if err != nil {
		return err
	}
	for _, problem := range result.Problems {
		if strings.HasPrefix(problem.What, "project:") {
			return fmt.Errorf("%s: %s", problem.Agent, problem.Error)
		}
	}
	return showProjectInstr(dir, false)
}

func showProjectInstr(dir string, asJSON bool) error {
	view, err := library.Read(nil)
	if err != nil {
		return err
	}
	project := projectView(view, dir)
	if project == nil {
		return fmt.Errorf("%s isn't a project", dir)
	}
	if asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(map[string]any{"dir": project.Dir, "text": project.Instr, "agents": project.InstrAgents, "files": project.InstrFiles})
	}
	if project.Instr == "" {
		fmt.Println(muted.Render("No instructions of its own · jianmu library project instructions " + quoteArg(dir) + " text <text…>"))
		return nil
	}
	if len(project.InstrAgents) == 0 {
		fmt.Println(muted.Render("for no agent · jianmu library project instructions " + quoteArg(dir) + " agents <a,b…>"))
	} else {
		fmt.Println(bold.Render(strings.Join(project.InstrAgents, ", ")), muted.Render(strings.Join(project.InstrFiles, " ")))
	}
	if why := project.Problems["instructions"]; why != "" {
		fmt.Println(amber.Render("!"), why)
	}
	fmt.Println(project.Instr)
	return nil
}

func projectInstrAgents(value string) ([]string, error) {
	out := []string{}
	for _, name := range agentList(value) {
		id := strings.ToLower(name)
		if library.ProjectInstrFile(id) == "" {
			if target, err := library.Takes(name, "skills"); err == nil {
				id = target
			}
		}
		if library.ProjectInstrFile(id) == "" {
			return nil, fmt.Errorf("jianmu knows of no file %s reads a project's instructions from", name)
		}
		out = addOnce(out, id)
	}
	return out, nil
}

func defaultInstrAgents(view *library.View) []string {
	var all, on []string
	for _, target := range view.Agents {
		if library.ProjectInstrFile(target.ID) != "" && !target.Gone && !target.Unseen && target.Asleep == "" {
			all = append(all, target.ID)
		}
	}
	if view.Instructions != nil {
		for _, target := range view.Instructions.Agents {
			if target.On && slices.Contains(all, target.Agent) {
				on = append(on, target.Agent)
			}
		}
	}
	if len(on) > 0 {
		return on
	}
	return all
}

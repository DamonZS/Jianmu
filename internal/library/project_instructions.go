package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/DamonZS/Jianmu/internal/edit"
)

var projectInstrNames = map[string][]string{
	"claude":   {"CLAUDE.md", ".claude/CLAUDE.md"},
	"codex":    {"AGENTS.md", "AGENTS.override.md"},
	"pi":       {"AGENTS.md", "AGENTS.override.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"},
	"opencode": {"AGENTS.md", "CLAUDE.md"},
	"gemini":   {"GEMINI.md"}, "qwen": {"QWEN.md"},
	"qoder": {"AGENTS.md"}, "qoder-cn": {"AGENTS.md"},
	"codebuddy": {"CODEBUDDY.md"}, "cursor": {"AGENTS.md"},
	"copilot": {"AGENTS.md"}, "kimi": {"AGENTS.md"},
	"droid": {"AGENTS.md"}, "crush": {"AGENTS.md"},
	"grok": {"AGENTS.md"}, "cline": {"AGENTS.md"},
	"commandcode": {"AGENTS.md"}, "goose": {"AGENTS.md"},
}

var projectInstrOrder = map[string][]string{
	"codex": {"AGENTS.override.md", "AGENTS.md"},
	"pi":    {"AGENTS.override.md", "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"},
}

func ProjectInstrFile(agentID string) string {
	if names := projectInstrNames[agentID]; len(names) > 0 {
		return names[0]
	}
	return ""
}

func projectInstrRel(dir, id, renamed string) string {
	if renamed != "" {
		return filepath.ToSlash(renamed)
	}
	names := projectInstrNames[id]
	if len(names) == 0 {
		return ""
	}
	order := projectInstrOrder[id]
	if order == nil {
		order = names
	}
	for _, name := range order {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err == nil && !info.IsDir() {
			return name
		}
	}
	return names[0]
}

func projectInstrRenames(agents []string) map[string]string {
	out := map[string]string{}
	if !slices.ContainsFunc(agents, func(id string) bool {
		return id == "gemini" || id == "qwen" || id == "qoder" || id == "qoder-cn"
	}) {
		return out
	}
	for _, target := range everyTarget() {
		id := target.Agent.ID
		if !slices.Contains(agents, id) || target.Instructions == "" {
			continue
		}
		settings := target.Agent.Path
		if id == "gemini" && target.MCP != nil {
			settings = target.MCP.Path
		}
		def := ProjectInstrFile(id)
		if name := contextFile(settings, def); name != def {
			out[id] = name
		}
	}
	return out
}

type InstrFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Made bool   `json:"made,omitempty"`
}

func (l *Library) syncProjectInstr(p *Project, fail func(string, error)) {
	text := strings.TrimSpace(strings.ReplaceAll(p.Instr, "\r\n", "\n"))
	wanted := map[string]bool{}
	if text != "" {
		renames := projectInstrRenames(p.InstrAgents)
		for _, id := range p.InstrAgents {
			if rel := projectInstrRel(p.Dir, id, renames[id]); rel != "" {
				wanted[rel] = true
			}
		}
	}
	records := map[string]InstrFile{}
	for _, file := range p.InstrFiles {
		records[file.Path] = file
	}
	var globals map[string]bool
	var kept []InstrFile
	for _, file := range p.InstrFiles {
		if wanted[file.Path] {
			continue
		}
		abs := filepath.Join(p.Dir, filepath.FromSlash(file.Path))
		if err := p.inside(abs); err != nil {
			fail("instructions", err)
			kept = append(kept, file)
			continue
		}
		raw, err := os.ReadFile(abs)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			fail("instructions", err)
			kept = append(kept, file)
			continue
		}
		body := string(raw)
		if _, _, _, ok := split(body); !ok {
			continue
		}
		if own(strings.ReplaceAll(body, "\r\n", "\n")) == "" && file.Made {
			err = os.Remove(abs)
		} else {
			err = edit.WriteAtomic(abs, []byte(withEnds(withBlock(body, ""), body)))
		}
		if err != nil {
			fail("instructions", err)
			kept = append(kept, file)
		}
	}
	for _, rel := range slices.Sorted(func(yield func(string) bool) {
		for path := range wanted {
			if !yield(path) {
				return
			}
		}
	}) {
		abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
		record, had := records[rel]
		if globals == nil {
			globals = l.globalInstrFiles()
		}
		if err := p.inside(abs); err != nil {
			fail("instructions", err)
			if had {
				kept = append(kept, record)
			}
			continue
		}
		if globals[realBelow(abs)] {
			fail("instructions", fmt.Errorf("%s is an agent's user-wide instructions file, which jianmu writes from the shared instructions: it's left as it is", rel))
			if had {
				kept = append(kept, record)
			}
			continue
		}
		raw, err := os.ReadFile(abs)
		made := record.Made
		switch {
		case errors.Is(err, os.ErrNotExist):
			made = true
		case err != nil:
			fail("instructions", err)
			if had {
				kept = append(kept, record)
			}
			continue
		}
		body := string(raw)
		_, have, _, ok := split(body)
		switch {
		case ok && have == text:
			kept = append(kept, InstrFile{Path: rel, Hash: hash(text), Made: made})
			continue
		case ok && had && hash(have) != record.Hash && hash(text) == record.Hash:
			kept = append(kept, record)
			continue
		}
		if raw == nil {
			if err := p.mkdirs(filepath.Dir(abs)); err != nil {
				fail("instructions", err)
				continue
			}
		}
		if err := edit.WriteAtomic(abs, []byte(withEnds(withBlock(body, text), body))); err != nil {
			fail("instructions", err)
			if had {
				kept = append(kept, record)
			}
			continue
		}
		kept = append(kept, InstrFile{Path: rel, Hash: hash(text), Made: made})
	}
	slices.SortFunc(kept, func(left, right InstrFile) int { return strings.Compare(left.Path, right.Path) })
	p.InstrFiles = kept
}

func withEnds(next, file string) string {
	if strings.Contains(file, "\r\n") {
		return strings.ReplaceAll(next, "\n", "\r\n")
	}
	return next
}

func (l *Library) globalInstrFiles() map[string]bool {
	out := map[string]bool{realBelow(l.sharedPath()): true}
	for _, target := range everyTarget() {
		if target.Instructions != "" {
			out[realBelow(target.Instructions)] = true
		}
	}
	return out
}

func (p *Project) inside(abs string) error {
	root, err := filepath.EvalSymlinks(p.Dir)
	if err != nil {
		return err
	}
	path, rest := filepath.Clean(abs), ""
	for {
		if _, err := os.Lstat(path); err == nil {
			break
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%s is a link to nothing: jianmu leaves it as it is", abs)
	}
	if real = filepath.Join(real, rest); !within(real, root) {
		return fmt.Errorf("%s leads out of the project, to %s: jianmu leaves it as it is", abs, real)
	}
	return nil
}

type ProjectInstr struct {
	Text   *string
	Agents *[]string
}

func ProjectInstructions(dir string, changeInstr ProjectInstr) (*Result, error) {
	return change(func(l *Library) error {
		project := l.project(dir)
		if project == nil {
			return fmt.Errorf("no project %s", dir)
		}
		if changeInstr.Agents != nil {
			var ids []string
			for _, id := range *changeInstr.Agents {
				if ProjectInstrFile(id) == "" {
					return fmt.Errorf("jianmu knows of no file %s reads a project's instructions from", id)
				}
				ids = set(ids, id, true)
			}
			project.InstrAgents = ids
		}
		if changeInstr.Text != nil {
			project.Instr = strings.TrimSpace(strings.ReplaceAll(*changeInstr.Text, "\r\n", "\n"))
		}
		return nil
	})
}

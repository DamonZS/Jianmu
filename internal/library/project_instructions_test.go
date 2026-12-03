package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectInstructionsPersistedSync(t *testing.T) {
	sandbox(t)
	dir := t.TempDir()
	mine := "# Project\r\n\r\nUser instructions.\r\n"
	write(t, filepath.Join(dir, "CLAUDE.md"), mine)
	ok(t)(AddProject(dir))
	ok(t)(change(func(l *Library) error {
		return json.Unmarshal([]byte(`{"instr":"Use pnpm.","instrAgents":["claude","codex","cursor"]}`), l.project(dir))
	}))
	for _, name := range []string{"CLAUDE.md", "AGENTS.md"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(data), "Use pnpm.") {
			t.Fatalf("project instructions not synchronized to %s: %q, %v", name, data, err)
		}
	}
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); !strings.HasPrefix(got, mine) || strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("user text or CRLF changed: %q", got)
	}
	ok(t)(RemoveProject(dir, false))
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); got != mine {
		t.Fatalf("user file after removal: %q", got)
	}
	gone(t, filepath.Join(dir, "AGENTS.md"))
}

func instrProject(t *testing.T) (string, string) {
	t.Helper()
	home := sandbox(t)
	dir := filepath.Join(t.TempDir(), "app")
	gitInit(t, dir)
	ok(t)(AddProject(dir))
	return home, dir
}

func setProjectInstr(t *testing.T, dir, text string, agents ...string) *Result {
	t.Helper()
	change := ProjectInstr{Text: &text}
	if agents != nil {
		change.Agents = &agents
	}
	return ok(t)(ProjectInstructions(dir, change))
}

func TestProjectInstructionsEditsAndPartialUpdates(t *testing.T) {
	_, dir := instrProject(t)
	setProjectInstr(t, dir, "One.", "codex", "cursor", "codex")
	path := filepath.Join(dir, "AGENTS.md")
	edited := "Mine.\n\n" + blockBegin + "\nEdited.\n" + blockEnd + "\n"
	write(t, path, edited)
	ok(t)(Sync())
	if got := read(t, path); got != edited {
		t.Fatalf("sync overwrote an edit: %q", got)
	}
	setProjectInstr(t, dir, "Two.")
	if got := read(t, path); !strings.HasPrefix(got, "Mine.\n") || !strings.Contains(got, "Two.") {
		t.Fatalf("text update: %q", got)
	}
	view, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	project := view.Projects[0]
	if len(project.InstrFiles) != 1 || len(project.InstrAgents) != 2 || project.Instr != "Two." {
		t.Fatalf("view: %+v", project)
	}
	ok(t)(ProjectInstructions(dir, ProjectInstr{Agents: &[]string{}}))
	if got := read(t, path); got != "Mine.\n" {
		t.Fatalf("disable removed user content: %q", got)
	}
	if _, err := ProjectInstructions(dir, ProjectInstr{Agents: &[]string{"codex", "unsupported"}}); err == nil {
		t.Fatal("accepted an unsupported agent")
	}
	view, err = Read(nil)
	if err != nil || len(view.Projects[0].InstrAgents) != 0 || view.Projects[0].Instr != "Two." {
		t.Fatalf("rejected update changed project: %+v, %v", view, err)
	}
	setProjectInstr(t, dir, "Three.", "codex")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if got := read(t, path); !strings.Contains(got, "Three.") {
		t.Fatalf("deleted instruction file not restored: %q", got)
	}
	setProjectInstr(t, dir, "")
	gone(t, path)
}

func TestProjectInstructionsPreferredFiles(t *testing.T) {
	home, dir := instrProject(t)
	write(t, filepath.Join(dir, "AGENTS.override.md"), "Override.\n")
	write(t, filepath.Join(dir, ".claude", "CLAUDE.md"), "Hidden.\n")
	write(t, filepath.Join(home, ".gemini", "settings.json"), `{"context":{"fileName":["CONTEXT.md","GEMINI.md"]}}`)
	setProjectInstr(t, dir, "Here.", "codex", "pi", "claude", "gemini")
	for _, name := range []string{"AGENTS.override.md", ".claude/CLAUDE.md", "CONTEXT.md"} {
		if got := read(t, filepath.Join(dir, name)); !strings.Contains(got, "Here.") {
			t.Fatalf("%s: %q", name, got)
		}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"} {
		gone(t, filepath.Join(dir, name))
	}
}

func TestProjectInstructionsFollowWorktrees(t *testing.T) {
	_, dir := instrProject(t)
	setProjectInstr(t, dir, "Here.", "claude")
	tree := filepath.Join(filepath.Dir(dir), "app-wt")
	metadata := filepath.Join(dir, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(tree, ".git"), "gitdir: "+metadata+"\n")
	write(t, filepath.Join(metadata, "gitdir"), filepath.Join(tree, ".git")+"\n")
	write(t, filepath.Join(metadata, "commondir"), "../..\n")
	write(t, filepath.Join(tree, "CLAUDE.md"), "Branch.\n")
	keepProjectTrees()
	if got := read(t, filepath.Join(tree, "CLAUDE.md")); !strings.Contains(got, "Here.") || !strings.HasPrefix(got, "Branch.\n") {
		t.Fatalf("worktree did not inherit instructions: %q", got)
	}
	ok(t)(RemoveProject(dir, false))
	if got := read(t, filepath.Join(tree, "CLAUDE.md")); got != "Branch.\n" {
		t.Fatalf("worktree cleanup: %q", got)
	}
	gone(t, filepath.Join(dir, "CLAUDE.md"))
}

func TestProjectInstructionsKeepFiles(t *testing.T) {
	_, dir := instrProject(t)
	setProjectInstr(t, dir, "Keep.", "claude")
	ok(t)(RemoveProject(dir, true))
	ok(t)(Sync())
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); !strings.Contains(got, "Keep.") {
		t.Fatalf("keep-files lost instructions: %q", got)
	}
}

func TestProjectInstructionsRejectOutsideLinks(t *testing.T) {
	for _, parent := range []bool{false, true} {
		t.Run(map[bool]string{false: "file", true: "parent"}[parent], func(t *testing.T) {
			_, dir := instrProject(t)
			outside := t.TempDir()
			target := filepath.Join(outside, "CLAUDE.md")
			write(t, target, "Outside.\n")
			link, dest := filepath.Join(dir, "CLAUDE.md"), target
			if parent {
				link, dest = filepath.Join(dir, ".claude"), outside
			}
			if err := os.Symlink(dest, link); err != nil {
				t.Skip("symlink unavailable:", err)
			}
			text, agents := "Secret.", []string{"claude"}
			result, err := ProjectInstructions(dir, ProjectInstr{Text: &text, Agents: &agents})
			if err != nil || len(result.Problems) == 0 || result.Problems[0].What != "project:instructions" {
				t.Fatalf("outside link not reported: %+v, %v", result, err)
			}
			if got := read(t, target); got != "Outside.\n" {
				t.Fatalf("outside file changed: %q", got)
			}
		})
	}
}

func TestProjectInstructionsCleanupRejectsRetargetedLink(t *testing.T) {
	_, dir := instrProject(t)
	setProjectInstr(t, dir, "Here.", "claude")
	path := filepath.Join(dir, "CLAUDE.md")
	outside := filepath.Join(t.TempDir(), "CLAUDE.md")
	body := read(t, path)
	write(t, outside, body)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Skip("symlink unavailable:", err)
	}
	result, err := ProjectInstructions(dir, ProjectInstr{Agents: &[]string{}})
	if err != nil || len(result.Problems) == 0 || read(t, outside) != body {
		t.Fatalf("cleanup followed retargeted link: %+v, %v", result, err)
	}
}

func TestProjectInstructionsPreserveIgnoreFiles(t *testing.T) {
	_, dir := instrProject(t)
	ignore := "node_modules/\r\n\r\n"
	exclude := "# User\r\ncache/\r\n\r\n"
	write(t, filepath.Join(dir, ".gitignore"), ignore)
	write(t, filepath.Join(dir, ".git", "info", "exclude"), exclude)
	write(t, filepath.Join(dir, "CLAUDE.md"), "User.\n")
	setProjectInstr(t, dir, "Here.", "claude", "codex")
	if got := read(t, filepath.Join(dir, ".gitignore")); got != ignore {
		t.Fatalf("user ignore changed: %q", got)
	}
	got := read(t, filepath.Join(dir, ".git", "info", "exclude"))
	if !strings.HasPrefix(got, exclude) || !strings.Contains(got, "/AGENTS.md\r\n") || strings.Contains(got, "/CLAUDE.md") {
		t.Fatalf("exclude changed user lines or hid user file: %q", got)
	}
	ok(t)(ProjectInstructions(dir, ProjectInstr{Agents: &[]string{}}))
	if got := read(t, filepath.Join(dir, ".git", "info", "exclude")); got != exclude {
		t.Fatalf("exclude not restored: %q", got)
	}
}

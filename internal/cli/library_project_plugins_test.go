package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/DamonZS/Jianmu/internal/library"
)

func TestLibraryProjectPluginCLI(t *testing.T) {
	dir := projectSandbox(t)
	if _, err := projectOut(t, "add", "."); err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	manifest := filepath.Join(source, ".claude-plugin")
	if err := os.MkdirAll(manifest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifest, "plugin.json"), []byte(`{"name":"project-kit","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(source, "skills", "project-check")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: project-check\ndescription: Check the project\n---\nRun checks.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := library.InstallPlugins(source, nil, []string{}); err != nil {
		t.Fatal(err)
	}
	out, err := projectOut(t, "plugin", ".", "project-kit", "claude,codex")
	var project library.ProjectView
	if err != nil || json.Unmarshal([]byte(out), &project) != nil || len(project.Plugins["project-kit"]) != 2 {
		t.Fatalf("install: %q, %v", out, err)
	}
	for _, rel := range []string{".claude/skills/project-check", ".agents/skills/project-check"} {
		if _, err := os.Stat(filepath.Join(dir, rel, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := projectOut(t, "plugin", ".", "project-kit", "none"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude/skills/project-check")); !os.IsNotExist(err) {
		t.Fatalf("plugin skill remains: %v", err)
	}
	for _, args := range [][]string{{"plugin", ".", "missing", "claude"}, {"plugin", ".", "project-kit", "unsupported"}, {"plugin", "."}} {
		if _, err := projectOut(t, args...); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
}

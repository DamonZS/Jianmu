package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryProjectInstructionsCLI(t *testing.T) {
	dir := projectSandbox(t)
	if _, err := projectOut(t, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := projectOut(t, "instructions", ".", "text", "Use", "pnpm."); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"CLAUDE.md", "AGENTS.md"} {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(body), "Use pnpm.") {
			t.Fatalf("%s: %q, %v", name, body, err)
		}
	}
	if _, err := projectOut(t, "instr", ".", "agents", "codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("Claude instructions were not removed: %v", err)
	}
	file := filepath.Join(t.TempDir(), "instructions.txt")
	if err := os.WriteFile(file, []byte("Line one.\r\nLine two.\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := projectOut(t, "instructions", ".", "text", "--file", file); err != nil {
		t.Fatal(err)
	}
	out, err := projectOut(t, "instructions", ".", "--json")
	var view struct {
		Text          string
		Agents, Files []string
	}
	if err != nil || json.Unmarshal([]byte(out), &view) != nil || view.Text != "Line one.\nLine two." || strings.Join(view.Agents, ",") != "codex" || strings.Join(view.Files, ",") != "AGENTS.md" {
		t.Fatalf("instructions JSON: %q, %v", out, err)
	}
	input, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	old := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = old })
	if _, err := projectOut(t, "instructions", ".", "text", "-"); err != nil {
		t.Fatal(err)
	}
	if _, err := projectOut(t, "instructions", ".", "text", "keep", "--json", "literal"); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(body), "keep --json literal") {
		t.Fatalf("text argument was parsed as a flag: %q, %v", body, err)
	}
	if _, err := projectOut(t, "instructions", ".", "agents", "unsupported"); err == nil {
		t.Fatal("accepted an unsupported agent")
	}
	if _, err := projectOut(t, "instructions", ".", "text", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("cleared instructions still on disk: %v", err)
	}
}

func TestLibraryProjectInstructionsCLIUsage(t *testing.T) {
	projectSandbox(t)
	if _, err := projectOut(t, "add", "."); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"instructions"}, {"instructions", ".", "unknown"},
		{"instructions", ".", "text"}, {"instructions", ".", "text", "--file"},
		{"instructions", ".", "agents"}, {"instructions", ".", "agents", "codex", "extra"},
	} {
		if _, err := projectOut(t, args...); err == nil {
			t.Errorf("accepted invalid args: %q", args)
		}
	}
}

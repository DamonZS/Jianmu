package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCursorEditorOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PATH", home)
	Rescan()
	t.Cleanup(Rescan)
	if CursorEditorOnly() || cursorLocalApp() != "" {
		t.Fatal("a desktop edition was detected with neither installed")
	}

	cli := "cursor-agent"
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	writeAt(t, filepath.Join(home, cli), "")
	writeAt(t, filepath.Join(home, ".cursor", "cli-config.json"), `{}`)
	Rescan()
	if CursorEditorOnly() {
		t.Fatal("Cursor CLI alone was detected as the editor")
	}

	editor := filepath.Join(home, "Programs", "Cursor", "resources", "app", "product.json")
	private := filepath.Join(home, "Programs", "Cursor PI", "resources", "app", "product.json")
	switch runtime.GOOS {
	case "darwin":
		editor = filepath.Join(home, "Applications", "Cursor.app", "Contents", "Resources", "app", "product.json")
		private = filepath.Join(home, "Applications", "Cursor PI.app", "Contents", "Resources", "app", "product.json")
	case "linux":
		editor = filepath.Join(home, "Cursor-3.34.23-x86_64.AppImage")
		private = filepath.Join(home, "Cursor_Private_Inference-3.34.23-x86_64.AppImage")
	}
	writeAt(t, editor, `{"nameShort":"Cursor","applicationName":"cursor"}`)
	if CursorEditorOnly() {
		t.Error("install changed the cached result before Rescan")
	}
	Rescan()
	if cursorLocalApp() != "" || !CursorEditorOnly() {
		t.Error("ordinary Cursor alone should be detected only as the editor")
	}
	writeAt(t, private, `{"nameShort":"Grok Build Private Inference","applicationName":"cursor"}`)
	if !CursorEditorOnly() || cursorLocalApp() != "" {
		t.Error("the two detectors did not share the cached scan")
	}
	Rescan()
	if CursorEditorOnly() || cursorLocalApp() == "" {
		t.Error("coexisting editions should only enable Private Inference")
	}
	if err := os.Remove(editor); err != nil {
		t.Fatal(err)
	}
	Rescan()
	if CursorEditorOnly() || cursorLocalApp() == "" {
		t.Error("Private Inference alone should not count as editor-only")
	}
}

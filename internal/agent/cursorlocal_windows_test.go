package agent

import (
	"context"
	"maps"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestCursorLocalWindowsInstaller(t *testing.T) {
	for name, want := range map[string]bool{
		"Cursor Private Inference (User)":     true,
		"Grok Build Private Inference (User)": true,
		"Cursor (User)":                       true,
		"Cursor":                              true,
		"Cursor (System)":                     true,
		"Cursor CLI":                          false,
		"Grok Build":                          false,
	} {
		if cursorLocalInstallName(name) != want {
			t.Errorf("unexpected detection for %q", name)
		}
	}
	if dirs := cursorLocalInstalls(); len(dirs) != 0 {
		t.Fatalf("isolated scan returned Windows installs: %q", dirs)
	}
	dir := filepath.Join(t.TempDir(), "user-picked", "cursor")
	writeAt(t, filepath.Join(dir, "resources", "app", "product.json"), `{"nameShort":"Cursor","applicationName":"cursor"}`)
	writeAt(t, filepath.Join(dir, "Cursor.exe"), "")
	if got := findCursorLocal([]string{t.TempDir()}, dir); got.app != "" || !got.editor {
		t.Fatalf("ordinary Cursor in a user-picked install directory: %+v", got)
	}
}

func TestCursorLocalWindowsRestore(t *testing.T) {
	syncHome(t)
	previous := cursorLocalUserEnv
	t.Cleanup(func() { cursorLocalUserEnv = previous })
	original := map[string]string{cursorLocalVars[0]: "http://localhost:9000/v1"}
	current := maps.Clone(original)
	cursorLocalUserEnv = func(env map[string]string) error {
		var err error
		current, err = cursorWindowsEnv(env, func(name string) (string, uint32, error) {
			value, found := current[name]
			if !found {
				return "", 0, registry.ErrNotExist
			}
			return value, registry.SZ, nil
		})
		return err
	}
	app := cursorLocal()
	if err := app.Connect(); err != nil {
		t.Fatal(err)
	}
	KeepCursorLocalEnv(context.Background())
	if current[cursorLocalVars[0]] == original[cursorLocalVars[0]] || current[cursorLocalVars[1]] == "" {
		t.Fatal("connection did not set both variables")
	}
	if err := app.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(current, original) {
		t.Fatal("disconnect did not restore the previous environment")
	}
}

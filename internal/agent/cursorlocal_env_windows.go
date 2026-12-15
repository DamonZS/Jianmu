package agent

import (
	"encoding/json"
	"testing"
	ptr "unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// setUserEnv sets the variables in the user's environment in the registry,
// and tells Explorer, so an app opened from the Start menu from now on has
// them; nil removes them.
func setUserEnv(env map[string]string) error {
	if testing.Testing() {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	restore := env == nil
	env, err = cursorWindowsEnv(env, k.GetStringValue)
	if err != nil {
		return err
	}
	for _, n := range cursorLocalVars {
		if v, ok := env[n]; ok {
			err = k.SetStringValue(n, v)
		} else if err = k.DeleteValue(n); err == registry.ErrNotExist {
			err = nil
		}
		if err != nil {
			return err
		}
	}
	if restore {
		forget(cursorWindowsBackup)
	}
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung = 0xffff, 0x001A, 0x0002
	what, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(ptr.Pointer(what)), smtoAbortIfHung, 5000, uintptr(ptr.Pointer(&res)))
	return nil
}

const cursorWindowsBackup = "cursor-local.env.was"

func cursorWindowsEnv(env map[string]string, read func(string) (string, uint32, error)) (map[string]string, error) {
	if cursorLocalWired() && env != nil {
		return env, nil
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	saved := stashLoad()
	if env == nil {
		if raw := saved[cursorWindowsBackup]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &env); err != nil {
				return nil, err
			}
		}
		return env, nil
	}
	before := map[string]string{}
	for _, name := range cursorLocalVars {
		value, _, err := read(name)
		if err == registry.ErrNotExist {
			continue
		}
		if err != nil {
			return nil, err
		}
		before[name] = value
	}
	raw, err := json.Marshal(before)
	if err != nil {
		return nil, err
	}
	saved[cursorWindowsBackup] = string(raw)
	return env, stashWrite(saved)
}

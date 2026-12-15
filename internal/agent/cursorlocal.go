package agent

// Cursor Private Inference is a build of Cursor whose agent runs on this
// machine (its cursor-local-agent-runtime extension) and asks a model
// endpoint of the user's rather than Cursor's backend (#299). It is
// installed as Cursor is — the same app name, bundle id and ~/.cursor —
// and tells itself apart only by its product.json ("nameShort": "Cursor
// Private Inference"). The endpoint it takes from a model's own settings,
// else its Open configuration dialog's (kept in the state.vscdb regular
// Cursor shares), else from its environment: CURSOR_LOCAL_AGENT_BASE_URL
// and CURSOR_LOCAL_AGENT_API_KEY. jianmu writes nothing of Cursor's — the
// Open configuration's base URL and key are regular Cursor's own override
// settings too, so writing them would move regular Cursor as well. It sets
// the two variables, which only this build reads, for the user instead
// (cursorLocalUserEnv: launchctl on the Mac, the registry's Environment on
// Windows, environment.d on Linux), so an app opened from the Dock or the
// Start menu has them, and the row is connected like any other agent's;
// the command that starts it with them (Agent.Launch) stays for a start
// from a shell. The gateway's /models tells it, for each model, the APIs
// it is served on (api_types) and its limits (capabilities), which it
// reads to pick Anthropic Messages, Responses or Chat and its context.

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/lazyre"
	"github.com/DamonZS/Jianmu/internal/proc"
	"github.com/DamonZS/Jianmu/internal/provider"
)

// CursorLocalID is the agent's id, which its key names (TokenFor).
const CursorLocalID = "cursor-local"

// cursorLocalName is product.json's nameShort for the build.
const cursorLocalName = "Cursor Private Inference"

const grokPrivateName = "Grok Build Private Inference"

// CursorEditorOnly reports whether the standard editor is installed without Private Inference.
func CursorEditorOnly() bool {
	apps := cursorLocalScan()
	return apps.editor && apps.app == ""
}

func CursorDesktopName() string {
	apps := cursorLocalScan()
	name := "Cursor"
	if apps.grok {
		name = "Grok Build"
	}
	if apps.app != "" {
		name += " Private Inference"
	}
	return name
}

// cursorLocalApp is where the build is installed: its program, to start,
// and "" when it isn't. A var so tests can point it elsewhere.
var cursorLocalApp = func() string { return cursorLocalScan().app }

func cursorLocalScan() cursorApps {
	cursorLocalSeen.Lock()
	defer cursorLocalSeen.Unlock()
	if time.Since(cursorLocalSeen.at) > 30*time.Second {
		cursorLocalSeen.apps, cursorLocalSeen.at = findCursorLocal(cursorLocalRoots(), cursorLocalInstalls()...), time.Now()
	}
	return cursorLocalSeen.apps
}

type cursorApps struct {
	app    string
	editor bool
	grok   bool
}

// cursorLocalSeen caches the desktop scan for half a minute.
var cursorLocalSeen struct {
	sync.Mutex
	apps cursorApps
	at   time.Time
}

// cursorLocalRoots are the folders apps are installed in on this system.
// On Linux the build comes as an AppImage (Cursor_Private_Inference-<v>-
// x86_64.AppImage), kept wherever it was downloaded, so the folders it is
// usually kept in are looked in too.
func cursorLocalRoots() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return macAppFolders(home)
	case "windows":
		// LOCALAPPDATA is the user's (a test's lies under its home);
		// ProgramFiles is the machine's, so it goes through SystemDirs
		var out []string
		for _, d := range append([]string{os.Getenv("LOCALAPPDATA")}, proc.SystemDirs(os.Getenv("ProgramFiles"))...) {
			if d != "" {
				out = append(out, filepath.Join(d, "Programs"), d)
			}
		}
		return out
	}
	return append(proc.SystemDirs("/opt", "/usr/share", "/usr/lib"), filepath.Join(home, ".local", "share"), filepath.Join(home, "Applications"),
		filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"), appdir.Downloads(), filepath.Join(home, "Downloads"), home)
}

// findCursorLocal checks the apps in roots, then the directories from the
// installer. Once Private Inference is found, the editor cannot be alone.
func findCursorLocal(roots []string, installs ...string) cursorApps {
	var apps cursorApps
	check := func(dir string) bool {
		found := cursorLocalAt(dir)
		if found.app != "" || found.editor {
			apps = found
		}
		return found.app != ""
	}
	for _, root := range roots {
		ents, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if check(filepath.Join(root, e.Name())) {
				return apps
			}
		}
	}
	for _, dir := range installs {
		if check(dir) {
			return apps
		}
	}
	return apps
}

// cursorLocalAt identifies the desktop edition by product.json or its AppImage name.
func cursorLocalAt(dir string) cursorApps {
	name := filepath.Base(dir)
	if cursorLocalAppImage(name) && isFile(dir) {
		return cursorApps{app: dir}
	}
	if cursorEditorAppImage.MatchString(name) && isFile(dir) {
		return cursorApps{editor: true}
	}
	mac := strings.HasSuffix(name, ".app")
	res := filepath.Join(dir, "resources", "app")
	if mac {
		res = filepath.Join(dir, "Contents", "Resources", "app")
	}
	p := cursorLocalProduct(res)
	short := strings.TrimSpace(p.NameShort)
	if strings.EqualFold(short, "Cursor") {
		return cursorApps{editor: true, grok: p.DisplayBrand == "grok-build"}
	}
	if !strings.EqualFold(short, cursorLocalName) && !strings.EqualFold(short, grokPrivateName) {
		return cursorApps{}
	}
	grok := p.DisplayBrand == "grok-build" || strings.EqualFold(short, grokPrivateName)
	if mac {
		exe := plistExecutable(filepath.Join(dir, "Contents", "Info.plist"))
		if exe == "" {
			exe = p.macExe()
		}
		return cursorApps{app: filepath.Join(dir, "Contents", "MacOS", exe), grok: grok}
	}
	exe := p.exe()
	if runtime.GOOS == "windows" {
		exe = p.NameShort + ".exe"
		if !isFile(filepath.Join(dir, exe)) {
			exe = p.exe() + ".exe"
		}
	}
	return cursorApps{app: filepath.Join(dir, exe), grok: grok}
}

var cursorEditorAppImage = lazyre.New(`(?i)^cursor-[0-9].*\.appimage$`)

// cursorLocalAppImage says a file's name is the build's AppImage as it is
// downloaded (Cursor_Private_Inference-3.24.9-x86_64.AppImage), which
// regular Cursor's (Cursor-3.24.9-x86_64.AppImage) isn't.
func cursorLocalAppImage(name string) bool {
	n := strings.ToLower(name)
	if !strings.HasSuffix(n, ".appimage") {
		return false
	}
	return strings.HasPrefix(strings.NewReplacer("_", "", "-", "", " ", "").Replace(n), "cursorprivateinference")
}

type cursorProduct struct {
	NameShort       string `json:"nameShort"`
	ApplicationName string `json:"applicationName"`
	DisplayBrand    string `json:"displayBrand"`
}

// exe is the program's name as product.json gives it: Cursor for cursor.
func (p cursorProduct) exe() string {
	n := p.ApplicationName
	if n == "" {
		return "Cursor"
	}
	if runtime.GOOS == "linux" {
		return n
	}
	return p.macExe()
}

// macExe is the program's name in a .app, which is a Mac's on any system.
func (p cursorProduct) macExe() string {
	n := p.ApplicationName
	if n == "" {
		return "Cursor"
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

func cursorLocalProduct(res string) cursorProduct {
	var p cursorProduct
	b, err := os.ReadFile(filepath.Join(res, "product.json"))
	if err != nil || json.Unmarshal(b, &p) != nil {
		return cursorProduct{}
	}
	return p
}

var plistExeRe = lazyre.New(`<key>CFBundleExecutable</key>\s*<string>([^<]+)</string>`)

// plistExecutable is CFBundleExecutable of an XML Info.plist, "" when it
// can't be read.
func plistExecutable(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if m := plistExeRe.FindSubmatch(b); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

// CursorLocalLaunch is the command that starts the build at app on the
// gateway at gw, in the shell of this system. Started so, from a shell,
// the app has the variables; opened from the Dock or Finder it has only
// the login shell's.
func CursorLocalLaunch(app, gw string) string {
	key, base := agentKeyAt(CursorLocalID, gw), gw+"/v1"
	if runtime.GOOS == "windows" {
		return `$env:CURSOR_LOCAL_AGENT_BASE_URL="` + base + `"; $env:CURSOR_LOCAL_AGENT_API_KEY="` + key + `"; & '` + strings.ReplaceAll(app, "'", "''") + `'`
	}
	return "CURSOR_LOCAL_AGENT_BASE_URL=" + base + " CURSOR_LOCAL_AGENT_API_KEY=" + key + " '" + strings.ReplaceAll(app, "'", `'\''`) + "'"
}

// cursorLocalVars are the variables the build reads its endpoint from.
var cursorLocalVars = []string{"CURSOR_LOCAL_AGENT_BASE_URL", "CURSOR_LOCAL_AGENT_API_KEY"}

// cursorLocalEnv is what they are set to for the gateway at gw.
func cursorLocalEnv(gw string) map[string]string {
	return map[string]string{cursorLocalVars[0]: gw + "/v1", cursorLocalVars[1]: agentKeyAt(CursorLocalID, gw)}
}

// cursorLocalMark is jianmu's own note that the variables are set for the
// user, which the row reads as connected: the Mac forgets launchctl's at a
// restart, and jianmu sets them again when it starts (KeepCursorLocalEnv).
func cursorLocalMark() string { return filepath.Join(appdir.Config(), "cursor-local.env") }

func cursorLocalWired() bool { return isFile(cursorLocalMark()) }

// cursorLocalUserEnv sets the variables for the user's apps started from
// now on (nil clears them). The system's own (cursorlocal_env_*.go), a var
// so tests set nothing outside their folder.
var cursorLocalUserEnv = setUserEnv

// cursorLocalOn sets the variables for the gateway, and notes it; off
// clears them.
func cursorLocalOn(on bool) error {
	if !on {
		if err := cursorLocalUserEnv(nil); err != nil {
			return err
		}
		if err := os.Remove(cursorLocalMark()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	env := cursorLocalEnv(gateway.URL())
	if err := cursorLocalUserEnv(env); err != nil {
		return err
	}
	var b strings.Builder
	for _, k := range cursorLocalVars {
		b.WriteString(k + "=" + env[k] + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(cursorLocalMark()), 0o700); err != nil {
		return err
	}
	return os.WriteFile(cursorLocalMark(), []byte(b.String()), 0o600)
}

// KeepCursorLocalEnv sets the variables again when the gateway is served,
// with its address now, while Cursor Private Inference is connected: the
// Mac's launchctl ones are gone after a restart, and the port may have
// changed. The app takes them when it is next opened.
func KeepCursorLocalEnv(context.Context) {
	if !cursorLocalWired() {
		return
	}
	if err := cursorLocalOn(true); err != nil {
		log.Printf("%s: setting CURSOR_LOCAL_AGENT_BASE_URL again: %v", cursorLocalName, err)
	}
}

func cursorLocal() *Agent {
	return &Agent{
		ID: CursorLocalID, Name: cursorLocalName, Icon: "cursor", Aliases: []string{"cursor-private-inference"}, NoNames: true,
		// its model picker lists the gateway's /models as its key is shown
		// them, which the row's Models button picks
		ListsModels: true,
		detect:      func() bool { return cursorLocalApp() != "" },
		Launch: func() string {
			if app := cursorLocalApp(); app != "" {
				return CursorLocalLaunch(app, gateway.URL())
			}
			return ""
		},
		Fields: []Field{{
			Key: "provider", Label: "provider",
			Get: func() string {
				if cursorLocalWired() {
					return jianmuID
				}
				return ""
			},
			Set: func(v string) error { return cursorLocalOn(v != "") },
			Options: func(map[string]string) []Option {
				return []Option{{Value: jianmuID, Label: "jianmu", Icon: "jianmu",
					Note: "CURSOR_LOCAL_AGENT_BASE_URL and _API_KEY set for your user, which only this build reads (quit it and open it again)"}}
			},
		}, {
			// how hard its models reason, which neither its environment nor,
			// for most models, its app can say (#1003): the gateway asks
			// its requests for it (provider.AgentEffort)
			Key: "effort", Label: "effort",
			Get: func() string { return provider.AgentEffort(CursorLocalID) },
			Set: func(v string) error { return provider.SetAgentEffort(CursorLocalID, v) },
			Options: func(map[string]string) []Option {
				if !cursorLocalWired() {
					return nil
				}
				return pickedEfforts(CursorLocalID)
			},
		}},
		Notice: func() string {
			return noticeCursorLocal.say("agent", CursorDesktopName(), "url", gateway.URL()+"/v1", "key", agentKey(CursorLocalID))
		},
	}
}

// pickedEfforts are the levels an agent's effort picked in jianmu
// (provider.AgentEffort: Cursor Private Inference, Antigravity, agy) is picked
// among: the default, its requests going as it asks, then every level a
// model its list shows has (low, medium and high for models that reason
// with levels unknown). None when no model it lists reasons.
func pickedEfforts(agent string) []Option {
	shown, _ := provider.CatalogFor(agent)
	has, reasons := map[string]bool{}, false
	for _, e := range shown {
		reasons = reasons || e.Reasoning
		for _, l := range e.Efforts {
			has[l] = true
		}
	}
	levels := slices.DeleteFunc(slices.Clone(provider.MemberEfforts), func(l string) bool { return !has[l] })
	if len(levels) == 0 && reasons {
		levels = []string{"low", "medium", "high"}
	}
	if len(levels) == 0 {
		return nil
	}
	return append([]Option{{Value: ""}}, static(levels...)...)
}

// what Cursor Private Inference says after a change (notice.go)
var noticeCursorLocal = newNotice("{agent} reads jianmu's gateway from CURSOR_LOCAL_AGENT_BASE_URL and CURSOR_LOCAL_AGENT_API_KEY, now set for your user: quit it (the app, not only its window) and open it again, as it keeps the model list it was first given until it quits. A base URL or API key set in its Open configuration or a model's settings comes first, so leave both empty (or set the base URL to {url} and the key to {key}).")

package hindsight

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync/atomic"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/edit"
	"github.com/DamonZS/Jianmu/internal/filelock"
)

type Config struct {
	On               bool   `json:"on"`
	Model            string `json:"model"`
	Fastest          bool   `json:"fastest,omitempty"`
	ExtractModel     string `json:"extractModel,omitempty"`
	ConsolidateModel string `json:"consolidateModel,omitempty"`
	ReflectModel     string `json:"reflectModel,omitempty"`
	LocalDecision    bool   `json:"localDecision,omitempty"`
}

type Models struct {
	Fastest     string `json:"auto"`
	Extract     string `json:"autoExtract"`
	Consolidate string `json:"autoConsolidate"`
	Reflect     string `json:"autoReflect"`
}

func (cfg Config) Models(automatic func() Models) Models {
	var defaults Models
	shared := cfg.Model
	if shared == "" && (cfg.ExtractModel == "" || cfg.ConsolidateModel == "" || cfg.ReflectModel == "") {
		defaults = automatic()
		if cfg.Fastest {
			shared = defaults.Fastest
		}
	}
	return Models{
		Extract:     cmp.Or(cfg.ExtractModel, shared, defaults.Extract),
		Consolidate: cmp.Or(cfg.ConsolidateModel, shared, defaults.Consolidate),
		Reflect:     cmp.Or(cfg.ReflectModel, shared, defaults.Reflect),
	}
}

type View struct {
	Config
	State         string `json:"state"`
	Problem       string `json:"problem,omitempty"`
	Stage         string `json:"stage,omitempty"`
	Percent       *int   `json:"percent,omitempty"`
	DecisionState string `json:"decisionState,omitempty"`
	progress      *downloadProgress
}

type downloadProgress struct {
	before, total int64
	current       atomic.Int64
}

func (cfg Config) preparing(stage string, progress *downloadProgress) {
	status.Store(&View{Config: cfg, State: "starting", Stage: stage, progress: progress})
}

var status atomic.Pointer[View]
var wake = make(chan struct{}, 1)

func Enabled() bool {
	current := status.Load()
	return current != nil && current.On
}

func path() string { return appdir.Join(appdir.Config(), "hindsight.json") }

func load() (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path())
	if errors.Is(err, os.ErrNotExist) {
		return Config{On: true}, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

func Read() (View, error) {
	cfg, err := load()
	if err != nil || !cfg.On {
		return View{Config: cfg, State: "off"}, err
	}
	current := status.Load()
	if current == nil {
		return View{Config: cfg, State: "degraded", Problem: "gateway"}, nil
	}
	if current.Config != cfg {
		return View{Config: cfg, State: "starting"}, nil
	}
	view := *current
	if client := Current(); cfg.LocalDecision && client != nil && client.cfg == cfg {
		view.DecisionState = client.decision.state()
	}
	if progress := view.progress; progress != nil {
		percent := int(min(100, (progress.before+progress.current.Load())*100/progress.total))
		view.Percent = &percent
	}
	return view, nil
}

func Save(cfg Config) error {
	for _, model := range []string{cfg.Model, cfg.ExtractModel, cfg.ConsolidateModel, cfg.ReflectModel} {
		if model == "" {
			continue
		}
		vendor, name, _ := strings.Cut(model, "/")
		if vendor == "" || name == "" || strings.ContainsAny(model, "\r\n\x00") {
			return errors.New("expected provider/model")
		}
	}
	unlock, held := filelock.Lock(path()+".lock", filelock.Wait)
	if !held {
		return errors.New("hindsight.json is held by another jianmu")
	}
	defer unlock()
	if _, err := load(); err != nil {
		return err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(path(), data); err != nil {
		return err
	}
	select {
	case wake <- struct{}{}:
	default:
	}
	return nil
}

func report(cfg Config, state, problem string) {
	next := &View{Config: cfg, State: state, Problem: problem}
	prev := status.Swap(next)
	if problem != "" && (prev == nil || *prev != *next) {
		log.Printf("Hindsight: %s unavailable; continuing with local memories", problem)
	}
}

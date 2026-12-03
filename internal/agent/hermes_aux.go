package agent

import (
	"encoding/json"
	"strings"

	"github.com/DamonZS/Jianmu/internal/edit"
)

const hermesAuxKey = "aux:"

var hermesAuxSlots = []struct{ key, label string }{
	{"vision", "Vision"},
	{"compression", "Compression"},
	{"approval", "Approval"},
	{"mcp", "MCP"},
	{"title_generation", "Title generation"},
	{"review", "Review"},
	{"memory_query_rewrite", "Memory query rewrite"},
	{"tts_audio_tags", "TTS audio tags"},
	{"voice_chat", "Voice chat"},
	{"triage_specifier", "Triage specifier"},
	{"kanban_decomposer", "Kanban decomposer"},
	{"profile_describer", "Profile describer"},
	{"curator", "Curator"},
	{"group_router", "Group router"},
	{"delegation", "Delegation"},
}

func hermesAuxBlock(task string) string {
	if task == "delegation" {
		return "delegation"
	}
	return "auxiliary." + task
}

var hermesAuxRoute = []string{"provider", "model", "base_url", "api_key", "api", "key_env", "api_key_env", "api_mode"}

func hermesAuxFields(at place, path string) []Field {
	out := make([]Field, 0, len(hermesAuxSlots))
	for _, slot := range hermesAuxSlots {
		out = append(out, hermesAuxField(at, path, slot.key, slot.label))
	}
	return out
}

func hermesAuxField(at place, path, task, label string) Field {
	block := hermesAuxBlock(task)
	key := "hermes:" + path + ":" + block
	route := func() map[string]string {
		values := edit.GetYAMLMap(path, block)
		out := map[string]string{}
		for _, name := range hermesAuxRoute {
			if value, ok := values[name]; ok {
				out[name] = value
			}
		}
		return out
	}
	return Field{
		Key: hermesAuxKey + task, Label: label, Quiet: true,
		Get: func() string {
			values := edit.GetYAMLMap(path, block)
			provider, model := strings.TrimSpace(values["provider"]), strings.TrimSpace(values["model"])
			if model != "" && hermesOurs(provider) {
				return jianmuID + "/" + model
			}
			if strings.EqualFold(model, "auto") {
				model = ""
			}
			if strings.EqualFold(provider, "auto") {
				provider = ""
			}
			if model != "" {
				return model
			}
			return provider
		},
		Set: func(value string) error {
			current := route()
			if ref, ok := strings.CutPrefix(value, jianmuID+"/"); ok && isJianmu(ref) {
				if !hermesOurs(current["provider"]) {
					before, _ := json.Marshal(current)
					stash(map[string]string{key: string(before)})
				}
				if err := hermesPut(at, path, true); err != nil {
					return err
				}
				var remove []string
				for _, name := range hermesAuxRoute[2:] {
					if _, ok := current[name]; ok {
						remove = append(remove, block+"."+name)
					}
				}
				if len(remove) > 0 {
					if err := edit.DelYAML(path, remove...); err != nil {
						return err
					}
				}
				return edit.SetYAML(path,
					edit.KV{Path: block + ".provider", Value: hermesRoute(path, ref)},
					edit.KV{Path: block + ".model", Value: ref},
				)
			}
			if hermesOurs(current["provider"]) {
				if err := hermesAuxBack(path, block, current, unstash(key)); err != nil {
					return err
				}
			}
			if value == "" {
				return nil
			}
			return edit.SetYAML(path, edit.KV{Path: block + ".model", Value: value})
		},
		Options: func(map[string]string) []Option {
			return withVia(nil, "hermes", jianmuID+"/")
		},
	}
}

func hermesAuxBack(path, block string, current map[string]string, was string) error {
	var remove []string
	for name := range current {
		remove = append(remove, block+"."+name)
	}
	if err := edit.DelYAML(path, remove...); err != nil {
		return err
	}
	var before map[string]string
	if json.Unmarshal([]byte(was), &before) != nil || len(before) == 0 {
		return nil
	}
	var values []edit.KV
	for _, name := range hermesAuxRoute {
		if value, ok := before[name]; ok {
			values = append(values, edit.KV{Path: block + "." + name, Value: value})
		}
	}
	return edit.SetYAML(path, values...)
}

func hermesAuxReroute(path string) error {
	var values []edit.KV
	for _, slot := range hermesAuxSlots {
		block := hermesAuxBlock(slot.key)
		current := edit.GetYAMLMap(path, block)
		provider, model := current["provider"], strings.TrimSpace(current["model"])
		if !hermesOurs(provider) || model == "" {
			continue
		}
		if to := hermesRoute(path, model); to != provider {
			values = append(values, edit.KV{Path: block + ".provider", Value: to})
		}
	}
	if len(values) == 0 {
		return nil
	}
	return edit.SetYAML(path, values...)
}

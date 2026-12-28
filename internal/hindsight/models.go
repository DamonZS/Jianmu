package hindsight

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/proc"
)

type localModel struct {
	repo, revision string
	files          []pinnedFile
}

var startupModels = []localModel{
	{"BAAI/bge-small-en-v1.5", "5c38ec7c405ec4b44b94cc5a9bb96e735b38267a", []pinnedFile{
		{"config_sentence_transformers.json", 124, "940d5f50db195fa6e5e6a4f122c095f77880de259d74b14a65779ed48bdd7c56"},
		{"config.json", 743, "094f8e891b932f2000c92cfc663bac4c62069f5d8af5b5278c4306aef3084750"},
		{"model.safetensors", 133466304, "3c9f31665447c8911517620762200d2245a2518d6e7208acc78cd9db317e21ad"},
		{"modules.json", 349, "84e40c8e006c9b1d6c122e02cba9b02458120b5fb0c87b746c41e0207cf642cf"},
		{"sentence_bert_config.json", 52, "84e39fda68ccbff05bfa723ae9c0e70e23e2ec373b76e0f8c6e71af72a693cbf"},
		{"special_tokens_map.json", 125, "b6d346be366a7d1d48332dbc9fdf3bf8960b5d879522b7799ddba59e76237ee3"},
		{"tokenizer_config.json", 366, "9261e7d79b44c8195c1cada2b453e55b00aeb81e907a6664974b4d7776172ab3"},
		{"tokenizer.json", 711396, "d241a60d5e8f04cc1b2b3e9ef7a4921b27bf526d9f6050ab90f9267a1f9e5c66"},
		{"vocab.txt", 231508, "07eced375cec144d27c900241f3e339478dec958f92fddbc551f295c992038a3"},
		{"1_Pooling/config.json", 190, "d1caf60c96f5fba2157c0c26b76d80818fad6cf0b8eb5e73ec372ff9818eba5c"},
	}},
	{"hindsight-ai/hs-rerank-1", "6bc7caf42bfcd5873ed76309cd0785cb1f550f51", []pinnedFile{
		{"config_sentence_transformers.json", 84, "8ae371aa07dc802a7d5f038544eb7d48d4bd6e75043c6242fd4d9a5336e2885d"},
		{"config.json", 1748, "e251098b9dd6498b2086bb1c21934a755cb41459001b80ffc19b9a6d9c030747"},
		{"model.safetensors", 227593826, "4a3b0d9a505dd9fe810bfa411e23a45c33d6c6d5801e1b680f390edea7db2782"},
		{"sentence_bert_config.json", 55, "23aa234ef6021d513cdf56947c07aaa6977000d85dcd1fd423f650b3382a39ca"},
		{"tokenizer_config.json", 524, "57a9e0f1129870478cb711c8a0b3734f04a1b8467d54ffe71563c2a1c7cd4589"},
		{"tokenizer.json", 34363188, "609d8f4c067cd3950f88594c5a802616cea245823836ef5848ee4fc40aab5b6f"},
	}},
}

func (file pinnedFile) matches(path string) bool {
	input, err := os.Open(path)
	if err != nil {
		return false
	}
	defer input.Close()
	checksum := sha256.New()
	size, err := io.Copy(checksum, io.LimitReader(input, file.size+1))
	return err == nil && size == file.size && hex.EncodeToString(checksum.Sum(nil)) == file.sha
}

func filesMatch(dir string, entries []pinnedFile) bool {
	for _, file := range entries {
		if !file.matches(filepath.Join(dir, file.name)) {
			return false
		}
	}
	return true
}

func (model localModel) snapshot(home string) string {
	hub := appdir.Getenv("HF_HUB_CACHE")
	if hub == "" {
		base := appdir.Getenv("HF_HOME")
		if base == "" {
			cache := appdir.Getenv("XDG_CACHE_HOME")
			if cache == "" {
				cache = filepath.Join(home, ".cache")
			}
			base = filepath.Join(cache, "huggingface")
		}
		hub = filepath.Join(base, "hub")
	}
	path := filepath.Join(hub, "models--"+strings.ReplaceAll(model.repo, "/", "--"), "snapshots", model.revision)
	if filesMatch(path, model.files) {
		return path
	}
	return ""
}

func (cfg Config) prepareModels(ctx context.Context, dir, home string, models []localModel, hosts []string) []string {
	var total, done int64
	for _, model := range models {
		for _, file := range model.files {
			total += file.size
		}
	}
	var paths []string
	for _, model := range models {
		path := model.snapshot(home)
		cached := path != ""
		if !cached {
			path = filepath.Join(dir, "models", model.revision)
		}
		for _, file := range model.files {
			if ctx.Err() != nil {
				return nil
			}
			target := filepath.Join(path, file.name)
			if !cached && !file.matches(target) {
				if proc.Isolated() || os.MkdirAll(filepath.Dir(target), 0o700) != nil {
					return nil
				}
				progress := &downloadProgress{before: done, total: total}
				cfg.preparing("models", progress)
				suffix := "/" + model.repo + "/resolve/" + model.revision + "/" + file.name
				if !file.download(ctx, target, hosts, suffix, progress) {
					return nil
				}
			}
			done += file.size
		}
		paths = append(paths, filepath.ToSlash(path))
	}
	return paths
}

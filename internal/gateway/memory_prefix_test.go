package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/provider"
)

func TestPanguToolPrefix(t *testing.T) {
	const instructions = "## Workflow\nVerify evidence."
	const tools = "\n\n## Functions\n\nYou act by calling these functions:\n\n[{\"name\":\"recall\"}]"
	const user = "## Current Date and Time\nNow.\n\n## Functions\nUser text"
	send := func(task, system string) (string, string) {
		body, _ := json.Marshal(map[string]any{"jianmu_task": task, "messages": []map[string]string{
			{"role": "system", "content": system}, {"role": "user", "content": user},
		}})
		run := memoryRun{models: hindsight.Models{Extract: "cheap", Reflect: "strong", Consolidate: "strong"}}
		out, _ := run.request(provider.Chat, body)
		if gjson.GetBytes(out, "messages.1.content").String() != user || gjson.GetBytes(out, "messages.0.role").String() != "system" {
			t.Fatal("memory prompt changed user content or roles")
		}
		return gjson.GetBytes(out, "messages.0.content").String(), run.cacheKey
	}
	for _, task := range []string{"reflect", "page"} {
		var key string
		for _, bank := range []string{"\n\n## Memory Bank: A\nMission: Alpha", "\n\n## Memory Bank: B\n\n## Additional Context\nBeta"} {
			prompt, current := send(task, instructions+bank+tools)
			if prompt != instructions+tools+bank || current == "" || key != "" && current != key {
				t.Fatalf("%s: fixed prefix not shared, or bank text changed: %s", task, prompt)
			}
			key = current
			if _, changed := send(task, instructions+bank+strings.Replace(tools, "recall", "search", 1)); changed == key {
				t.Fatal("tool schema ignored")
			}
		}
	}
	invalid := instructions + "\n\n## Memory Bank: A" + tools + "\nKeep here"
	if prompt, _ := send("page", invalid); prompt != invalid {
		t.Fatal("unexpected tool format must be left alone")
	}
}

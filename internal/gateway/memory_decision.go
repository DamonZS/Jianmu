package gateway

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

func memoryDecision(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Input     string                        `json:"input"`
		Questions []struct{ Name, Type string } `json:"questions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&request); err != nil || len(request.Questions) == 0 {
		http.Error(w, "invalid memory decision", http.StatusBadRequest)
		return
	}
	var choices map[string]string
	switch request.Questions[0].Name {
	case "impact":
		choices = map[string]string{"impact": pageImpact(request.Input)}
	case "relation":
		choices = observationChoices(request.Input)
	}
	answers := make([]map[string]string, 0, len(request.Questions))
	for _, question := range request.Questions {
		choice := choices[question.Name]
		if question.Type != "choice" || choice == "" {
			http.Error(w, "unsupported memory decision", http.StatusBadRequest)
			return
		}
		answers = append(answers, map[string]string{"name": question.Name, "type": "choice", "choice": choice})
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": answers})
}

func observationChoices(input string) map[string]string {
	state := gjson.Parse(input)
	fact := state.Get("new_fact")
	text := memorySentence(fact.Get("text").String())
	choices := map[string]string{"relation": "changes", "match": "o0"}
	state.Get("existing_observations").ForEach(func(key, observation gjson.Result) bool {
		id := key.String()
		choices["covers_"+id], choices["touches_"+id] = "no", "no"
		if text != "" && text == memorySentence(observation.Get("text").String()) &&
			fact.Get("occurred_start").String() == observation.Get("occurred_start").String() &&
			fact.Get("occurred_end").String() == observation.Get("occurred_end").String() {
			choices["relation"], choices["match"], choices["covers_"+id] = "restates", id, "yes"
		}
		return true
	})
	return choices
}

func memorySentence(text string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(text), "。"), ".")
}

func pageImpact(input string) string {
	_, data, _ := strings.Cut(input, "\n\nNew memory: ")
	text, page, found := strings.Cut(data, "\n\nThe page as it reads now:\n")
	if found && text != "" {
		for line := range strings.SplitSeq(page, "\n") {
			if strings.TrimPrefix(strings.TrimSpace(line), "- ") == text {
				return "no"
			}
		}
	}
	return "yes"
}

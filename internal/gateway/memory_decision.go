package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

func memorySystemOne(writer http.ResponseWriter, request *http.Request, decide func(context.Context, []byte) json.RawMessage) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, 2<<20))
	var input struct {
		Model     string
		State     json.RawMessage
		Questions map[string]struct{ Type string }
	}
	if err != nil || json.Unmarshal(body, &input) != nil || input.Model != "hs-decide-1-flash" || len(input.Questions) == 0 {
		http.Error(writer, "invalid memory decision", http.StatusBadRequest)
		return
	}
	if answer := decide(request.Context(), body); answer != nil {
		writeJSON(writer, http.StatusOK, answer)
		return
	}
	var choices map[string]string
	switch {
	case input.Questions["relation"].Type == "choice":
		choices = observationChoices(string(input.State))
	case input.Questions["impact"].Type == "choice":
		choices = map[string]string{"impact": pageImpact(gjson.ParseBytes(input.State).String())}
	}
	answers := make(map[string]map[string]string, len(input.Questions))
	for name, question := range input.Questions {
		if question.Type != "choice" || choices[name] == "" {
			http.Error(writer, "decision unavailable", http.StatusBadRequest)
			return
		}
		answers[name] = map[string]string{"choice": choices[name]}
	}
	writeJSON(writer, http.StatusOK, map[string]any{"answers": answers})
}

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

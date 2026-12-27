package gui

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/DamonZS/Jianmu/internal/gateway"
	"github.com/DamonZS/Jianmu/internal/hindsight"
	"github.com/DamonZS/Jianmu/internal/memory"
)

func localMemoryWindow(req *http.Request) bool {
	if req.Context().Value(windowSchemeKey{}) != nil {
		return true
	}
	host, _, _ := net.SplitHostPort(req.Host)
	return loopbackPeer(req.RemoteAddr) && (host == "localhost" || net.ParseIP(host).IsLoopback()) &&
		req.Header.Get("Forwarded") == "" && req.Header.Get("X-Forwarded-For") == ""
}

func memoryConsole(writer http.ResponseWriter, req *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	if !localMemoryWindow(req) {
		http.Error(writer, "local memory management only", http.StatusForbidden)
		return
	}
	var in struct {
		Start bool `json:"start"`
	}
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		fail(writer, err)
		return
	}
	client := hindsight.Current()
	if client == nil || !hindsight.Enabled() {
		writeJSON(writer, hindsight.ConsoleView{State: "unavailable"})
		return
	}
	out := struct {
		hindsight.ConsoleView
		Banks []consoleBank `json:"banks,omitempty"`
	}{ConsoleView: client.Console(in.Start)}
	if out.State == "ready" {
		out.Banks = consoleBanks(req.Context(), hindsight.APIURL())
	}
	writeJSON(writer, out)
}

type consoleBank struct {
	ID    string `json:"id"`
	Scope string `json:"scope,omitempty"`
	Name  string `json:"name,omitempty"`
	Count int    `json:"count"`
}

func ownMemoryBank(bank string) bool {
	if bank == "personal" {
		return true
	}
	key, project := strings.CutPrefix(bank, "project-")
	if !project || len(key) != 32 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil && key == strings.ToLower(key)
}

func consoleBanks(ctx context.Context, base string) []consoleBank {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/default/banks?q=jianmu%3A%3A&limit=1000", nil)
	if err != nil {
		return nil
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	var list struct {
		Banks []struct {
			ID    string `json:"bank_id"`
			Count int    `json:"fact_count"`
			Alias string `json:"display_alias"`
		} `json:"banks"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&list) != nil {
		return nil
	}
	_, projects, _ := memory.All()
	scopes := map[string]string{"personal": memory.Global}
	for key := range projects {
		scopes[gateway.ProjectBank(key)] = "project:" + key
	}
	var banks []consoleBank
	for _, bank := range list.Banks {
		id, ok := strings.CutPrefix(bank.ID, "jianmu::")
		if ok && ownMemoryBank(id) {
			banks = append(banks, consoleBank{ID: id, Scope: scopes[id], Name: bank.Alias, Count: bank.Count})
		}
	}
	return banks
}

type memoryCorrection struct {
	Bank  string `json:"bank"`
	ID    string `json:"id"`
	Text  string `json:"text"`
	State string `json:"state"`
}

func (in memoryCorrection) input() (hindsight.Input, error) {
	id, err := uuid.Parse(in.ID)
	if !ownMemoryBank(in.Bank) || err != nil {
		return hindsight.Input{}, errors.New("invalid Hindsight memory")
	}
	var change map[string]string
	switch {
	case in.State == "" && strings.TrimSpace(in.Text) != "":
		change = map[string]string{"text": strings.TrimSpace(in.Text)}
	case in.Text == "" && (in.State == "invalidated" || in.State == "valid"):
		change = map[string]string{"state": in.State}
	default:
		return hindsight.Input{}, errors.New("expected a correction or a memory state")
	}
	args, _ := json.Marshal(change)
	return hindsight.Input{Bank: in.Bank, Name: id.String(), Arguments: args}, nil
}

func memoryCurate(writer http.ResponseWriter, req *http.Request) {
	if !localMemoryWindow(req) {
		http.Error(writer, "local memory management only", http.StatusForbidden)
		return
	}
	var in memoryCorrection
	if err := json.NewDecoder(http.MaxBytesReader(writer, req.Body, 1<<20)).Decode(&in); err != nil {
		fail(writer, err)
		return
	}
	input, err := in.input()
	if err != nil {
		fail(writer, err)
		return
	}
	client := hindsight.Current()
	if client == nil || !hindsight.Enabled() {
		http.Error(writer, "Hindsight unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, err := client.Request(req.Context(), "curate", input); err != nil {
		http.Error(writer, "Hindsight could not update that memory", http.StatusBadGateway)
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

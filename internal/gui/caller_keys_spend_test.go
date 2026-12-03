package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DamonZS/Jianmu/internal/budget"
	"github.com/DamonZS/Jianmu/internal/usage"
)

func TestCallerKeysListSpendWithoutALimit(t *testing.T) {
	sandboxHome(t)
	budget.Forget()
	t.Cleanup(budget.Forget)
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	var result struct {
		Keys []struct {
			ID    string           `json:"id"`
			Used  *budget.Status   `json:"used"`
			Spend *budget.Spending `json:"spend"`
		} `json:"keys"`
	}
	request := func(method, path, body string) {
		t.Helper()
		reply := httptest.NewRecorder()
		mux.ServeHTTP(reply, httptest.NewRequest(method, path, strings.NewReader(body)))
		if reply.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, reply.Code, reply.Body)
		}
		result.Keys = nil
		if err := json.Unmarshal(reply.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	request("POST", "/api/caller-keys/add-key", `{"name":"Laptop"}`)
	id := result.Keys[0].ID
	budget.Append(usage.Record{Time: time.Now(), Provider: "relay", Model: "m", Input: 120, Output: 10, Status: 200, CallerKeyID: id})
	for _, action := range []string{"list", "rename"} {
		if action == "list" {
			request("GET", "/api/caller-keys", "")
		} else {
			request("POST", "/api/caller-keys/rename-key", `{"key":"`+id+`","name":"Main"}`)
		}
		key := result.Keys[0]
		if key.Used != nil || key.Spend == nil || key.Spend.Total.Calls != 1 || key.Spend.Total.Tokens != 130 {
			t.Fatalf("%s: used = %+v, spend = %+v", action, key.Used, key.Spend)
		}
	}
}

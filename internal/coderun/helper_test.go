package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMain(tests *testing.M) {
	if Helping() {
		os.Exit(Main())
	}
	os.Exit(tests.Run())
}

func TestRunTools(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	limits := Limits{Calls: 3, AtOnce: 2, Max: 1000, Heap: 64 << 20, Wait: 5 * time.Second}
	var calls atomic.Int32
	result := Run(context.Background(), executable, Script{Code: `
const values = await Promise.all([tools.docs__read({id: 1}), tools.docs__read({id: 2})]);
try { await tools.secret__read({}); } catch (error) { console.log(error.message); }
return values.map(value => value.id).join(",");`, Tools: []string{"docs__read"}}, limits,
		func(ctx context.Context, name string, args json.RawMessage) (any, error) {
			if name != "docs__read" {
				return nil, errors.New("not authorized")
			}
			calls.Add(1)
			return map[string]any{"structuredContent": json.RawMessage(args)}, nil
		})
	encoded, err := json.Marshal(result)
	if err != nil || calls.Load() != 2 || !strings.Contains(string(encoded), "not authorized") || !strings.Contains(string(encoded), "1,2") {
		t.Fatalf("calls=%d result=%s err=%v", calls.Load(), encoded, err)
	}
}

func TestRunLimits(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	limits := Limits{Calls: 2, AtOnce: 1, Max: 1000, Heap: 64 << 20, Wait: 5 * time.Second}
	var calls atomic.Int32
	result := Run(context.Background(), executable, Script{Code: `
for (let index = 0; index < 3; index++) await tools.docs__read({});`, Tools: []string{"docs__read"}}, limits,
		func(context.Context, string, json.RawMessage) (any, error) {
			calls.Add(1)
			return Result("ok", false), nil
		})
	encoded, _ := json.Marshal(result)
	if calls.Load() != 2 || !strings.Contains(string(encoded), "more than 2") {
		t.Fatalf("calls=%d result=%s", calls.Load(), encoded)
	}
	limits.Wait = 100 * time.Millisecond
	result = Run(context.Background(), executable, Script{Code: `while (true) {}`}, limits, nil)
	encoded, _ = json.Marshal(result)
	if !strings.Contains(string(encoded), "didn't finish") {
		t.Fatalf("loop: %s", encoded)
	}
}

func TestRunHasNoHostAPIs(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	limits := Limits{Calls: 2, AtOnce: 1, Max: 1000, Heap: 64 << 20, Wait: 5 * time.Second}
	result := Run(context.Background(), executable, Script{Code: `return [typeof require, typeof fetch, typeof process, typeof setTimeout].join(",");`}, limits, nil)
	encoded, _ := json.Marshal(result)
	if !strings.Contains(string(encoded), "undefined,undefined,undefined,undefined") {
		t.Fatalf("host APIs: %s", encoded)
	}
}

func TestRunSkillTimeout(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	result := Run(context.Background(), executable, Script{
		Code:   `return await skills.loop({})`,
		Skills: []Skill{{Name: "loop", Code: "export default async () => { while (true) {} }"}},
	}, Limits{Calls: 2, AtOnce: 1, Max: 1000, Heap: 64 << 20, Wait: 100 * time.Millisecond}, nil)
	encoded, _ := json.Marshal(result)
	if !strings.Contains(string(encoded), "didn't finish") {
		t.Fatalf("skill loop: %s", encoded)
	}
}

package sessions

import "testing"

func TestDevinModelEffort(t *testing.T) {
	for _, test := range []struct{ id, model, effort string }{
		{"swe-2-high", "swe-2", "high"},
		{"claude-haiku-5-5-low", "claude-haiku-5-5", "low"},
		{"claude-opus-5-5-high-fast", "claude-opus-5-5-fast", "high"},
		{"gpt-6-sol_HIGH_priority", "gpt-6-sol_priority", "high"},
		{"model-min", "model", "minimal"},
		{"model-none", "model", "none"},
		{"glm-5-2-1m", "glm-5-2-1m", ""},
		{"swe-1-6-fast", "swe-1-6-fast", ""},
	} {
		t.Run(test.id, func(t *testing.T) {
			model, effort := devinModelEffort(test.id)
			if model != test.model || effort != test.effort {
				t.Fatalf("got %q, %q; want %q, %q", model, effort, test.model, test.effort)
			}
		})
	}
}

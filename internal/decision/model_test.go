package decision

import (
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestIsDecisionModel(t *testing.T) {
	cases := []struct {
		name      string
		id        string
		modelName string
		want      bool
	}{
		{name: "jev id", id: "typesafe/jev-1.14", modelName: "JEV", want: true},
		{name: "case insensitive", id: "TYPESAFE/JEV-2", want: true},
		{name: "clef id", id: "clef-1", want: true},
		{name: "decision id", id: "vendor/decision-mini", want: true},
		{name: "decision name", id: "model-x", modelName: "Decision Expert", want: true},
		{name: "clef name", id: "model-y", modelName: "Clef Large", want: true},
		{name: "regular llm", id: "gpt-4o", modelName: "GPT-4o", want: false},
		{name: "regular claude", id: "claude-sonnet-4", modelName: "Claude Sonnet 4", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsDecisionModel(tc.id, tc.modelName); got != tc.want {
				t.Fatalf("IsDecisionModel(%q, %q) = %v, want %v", tc.id, tc.modelName, got, tc.want)
			}
		})
	}
}

func TestFilterLLMModels(t *testing.T) {
	models := []config.Model{
		{ID: "gpt-4o", Name: "GPT-4o"},
		{ID: "typesafe/jev-1.14", Name: "JEV"},
		{ID: "claude-sonnet-4", Name: "Claude Sonnet 4"},
		{ID: "vendor/decision-mini", Name: "Decision Mini"},
		{ID: "clef-1", Name: "Clef"},
	}
	got := FilterLLMModels(models)
	if len(got) != 2 || got[0].ID != "gpt-4o" || got[1].ID != "claude-sonnet-4" {
		t.Fatalf("FilterLLMModels = %+v, want gpt-4o and claude-sonnet-4 in order", got)
	}
	if empty := FilterLLMModels(nil); len(empty) != 0 {
		t.Fatalf("FilterLLMModels(nil) = %+v, want empty", empty)
	}
}

func TestFilterDecisionModels(t *testing.T) {
	models := []config.Model{
		{ID: "gpt-4o", Name: "GPT-4o"},
		{ID: "typesafe/jev-1.14", Name: "JEV"},
		{ID: "claude-sonnet-4", Name: "Claude Sonnet 4"},
		{ID: "vendor/decision-mini", Name: "Decision Mini"},
		{ID: "clef-1", Name: "Clef"},
	}
	got := FilterDecisionModels(models)
	if len(got) != 3 || got[0].ID != "typesafe/jev-1.14" || got[1].ID != "vendor/decision-mini" || got[2].ID != "clef-1" {
		t.Fatalf("FilterDecisionModels = %+v, want jev, decision-mini, clef-1 in order", got)
	}
	if empty := FilterDecisionModels(nil); len(empty) != 0 {
		t.Fatalf("FilterDecisionModels(nil) = %+v, want empty", empty)
	}
	if empty := FilterDecisionModels([]config.Model{}); len(empty) != 0 {
		t.Fatalf("FilterDecisionModels(empty) = %+v, want empty", empty)
	}
}

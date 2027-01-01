package agent

import (
	"context"
	"math"
	"testing"

	"github.com/peggco/pegg/internal/llm"
)

func assertCost(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("cost = %.9f, want %.9f", got, want)
	}
}

func costTestModel() llm.Model {
	return llm.Model{
		ID: "priced-model",
		Config: &llm.ModelConfig{
			InputCostPerToken:      0.000002,
			OutputCostPerToken:     0.00001,
			CacheReadCostPerToken:  0.0000005,
			CacheWriteCostPerToken: 0.0000025,
		},
	}
}

func TestRunComputesCostFromModelPrices(t *testing.T) {
	a, prov := newTestAgent(t, WithModel(costTestModel()))
	prov.responses = []mockResponse{{
		content: "ok",
		usage:   llm.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
	}}

	res, err := a.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	assertCost(t, res.Usage.Cost, 0.007)
}

func TestRunPrefersProviderReportedCost(t *testing.T) {
	a, prov := newTestAgent(t, WithModel(costTestModel()))
	prov.responses = []mockResponse{{
		content: "ok",
		usage:   llm.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, Cost: 0.42},
	}}

	res, err := a.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	assertCost(t, res.Usage.Cost, 0.42)
}

func TestRunStreamCumulativeUsageCostNotDoubleCounted(t *testing.T) {
	a, prov := newTestAgent(t, WithModel(costTestModel()))
	prov.streams = [][]llm.StreamChunk{{
		{Content: "a", Usage: &llm.Usage{PromptTokens: 1000, CompletionTokens: 100, TotalTokens: 1100}},
		{Content: "b", Usage: &llm.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500}},
		{FinishReason: llm.FinishReasonStop, IsDone: true},
	}}

	res, err := a.RunStream(context.Background(), "hi", func(StreamEvent) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	assertCost(t, res.Usage.Cost, 0.007)
}

func TestRunAccumulatesCostAcrossIterations(t *testing.T) {
	a, prov := newTestAgent(t, WithModel(costTestModel()), WithTool(echoTool()))
	prov.responses = []mockResponse{
		{
			calls: []llm.ToolCall{toolCall("c1", "echo", "{}")},
			usage: llm.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
		},
		{
			content: "done",
			usage:   llm.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
		},
	}

	res, err := a.Run(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	assertCost(t, res.Usage.Cost, 0.014)
}

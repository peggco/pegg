package llm

import (
	"math"
	"testing"
)

func TestCalculateUsageCost(t *testing.T) {
	cfg := &ModelConfig{
		InputCostPerToken:      0.000002,
		OutputCostPerToken:     0.00001,
		CacheReadCostPerToken:  0.0000005,
		CacheWriteCostPerToken: 0.0000025,
	}
	cases := []struct {
		name  string
		cfg   *ModelConfig
		usage Usage
		want  float64
	}{
		{
			name:  "plain input output",
			cfg:   cfg,
			usage: Usage{PromptTokens: 1000, CompletionTokens: 500},
			want:  0.007,
		},
		{
			name: "cached prompt tokens",
			cfg:  cfg,
			usage: Usage{
				PromptTokens:        1000,
				CompletionTokens:    500,
				PromptTokensDetails: &PromptTokensDetails{CachedTokens: 400},
			},
			want: 0.0064,
		},
		{
			name: "cached and cache write tokens",
			cfg:  cfg,
			usage: Usage{
				PromptTokens:     1000,
				CompletionTokens: 500,
				PromptTokensDetails: &PromptTokensDetails{
					CachedTokens:     100,
					CacheWriteTokens: 200,
				},
			},
			want: 0.00695,
		},
		{
			name:  "missing cache prices fall back to input price",
			cfg:   &ModelConfig{InputCostPerToken: 0.000002, OutputCostPerToken: 0.00001},
			usage: Usage{PromptTokens: 1000, CompletionTokens: 500, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 400}},
			want:  0.007,
		},
		{
			name:  "nil config",
			cfg:   nil,
			usage: Usage{PromptTokens: 1000, CompletionTokens: 500},
			want:  0,
		},
		{
			name:  "zero prices",
			cfg:   &ModelConfig{},
			usage: Usage{PromptTokens: 1000, CompletionTokens: 500},
			want:  0,
		},
		{
			name:  "clamps cached tokens to prompt",
			cfg:   cfg,
			usage: Usage{PromptTokens: 100, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 500, CacheWriteTokens: 500}},
			want:  100 * 0.0000005,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateUsageCost(tc.cfg, tc.usage)
			if math.Abs(got-tc.want) > 1e-12 {
				t.Fatalf("cost = %.12f, want %.12f", got, tc.want)
			}
		})
	}
}

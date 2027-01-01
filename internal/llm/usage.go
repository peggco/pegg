package llm

import (
	"fmt"
	"math"
	"strconv"
)

func (u *Usage) ContextPercent(maxInputTokens int) float64 {
	if u == nil || maxInputTokens <= 0 {
		return 0
	}
	return float64(u.TotalTokens) / float64(maxInputTokens) * 100
}

func FormatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return strconv.Itoa(n)
	}
}

func FormatContextUsage(u Usage, maxInputTokens int) string {
	pct := u.ContextPercent(maxInputTokens)
	if pct <= 0 {
		return FormatTokens(u.TotalTokens)
	}
	return fmt.Sprintf("%s (%d%%)", FormatTokens(u.TotalTokens), int(math.Round(pct)))
}

func CalculateUsageCost(c *ModelConfig, u Usage) float64 {
	if c == nil {
		return 0
	}
	inputCost := c.InputCostPerToken
	outputCost := c.OutputCostPerToken
	cacheReadCost := c.CacheReadCostPerToken
	cacheWriteCost := c.CacheWriteCostPerToken
	if inputCost <= 0 && outputCost <= 0 && cacheReadCost <= 0 && cacheWriteCost <= 0 {
		return 0
	}
	if cacheReadCost <= 0 {
		cacheReadCost = inputCost
	}
	if cacheWriteCost <= 0 {
		cacheWriteCost = inputCost
	}

	prompt := u.PromptTokens
	if prompt < 0 {
		prompt = 0
	}
	cached, cacheWrite := 0, 0
	if u.PromptTokensDetails != nil {
		cached = u.PromptTokensDetails.CachedTokens
		cacheWrite = u.PromptTokensDetails.CacheWriteTokens
	}
	if cached < 0 {
		cached = 0
	}
	if cacheWrite < 0 {
		cacheWrite = 0
	}
	if cached > prompt {
		cached = prompt
	}
	if cacheWrite > prompt-cached {
		cacheWrite = prompt - cached
	}
	uncached := prompt - cached - cacheWrite

	completion := u.CompletionTokens
	if completion < 0 {
		completion = 0
	}
	cost := float64(uncached)*inputCost +
		float64(cached)*cacheReadCost +
		float64(cacheWrite)*cacheWriteCost +
		float64(completion)*outputCost
	if cost < 0 {
		return 0
	}
	return cost
}

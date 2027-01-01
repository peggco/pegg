package command

type UsageCard struct {
	Provider       string       `json:"provider,omitempty"`
	Model          string       `json:"model,omitempty"`
	InputTokens    int          `json:"inputTokens"`
	OutputTokens   int          `json:"outputTokens"`
	TotalTokens    int          `json:"totalTokens"`
	Cost           float64      `json:"cost"`
	ContextUsed    int          `json:"contextUsed"`
	ContextWindow  int          `json:"contextWindow"`
	ContextPercent float64      `json:"contextPercent"`
	Limits         *UsageLimits `json:"limits,omitempty"`
}

type UsageLimits struct {
	Windows []UsageLimitWindow `json:"windows,omitempty"`
}

type UsageLimitWindow struct {
	Window  string  `json:"window"`
	Percent float64 `json:"percent"`
}

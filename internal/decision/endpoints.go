package decision

import "strings"

const (
	OpenRouterEndpoint  = "https://openrouter.ai/api/alpha/decisions"
	PeggForeverEndpoint = "https://forever.pegg.dev/v1/chat/decisions"
	TypesafeEndpoint    = "https://api.typesafe.ai/v1/systemone"
	OpencodeEndpoint    = "https://opencode.ai/inference/systemone/v1/systemone"
)

var fallbackEndpoints = map[string]string{
	"openrouter":   OpenRouterEndpoint,
	"pegg-forever": PeggForeverEndpoint,
	"typesafe":     TypesafeEndpoint,
	"opencode":     OpencodeEndpoint,
	"opencode-go":  OpencodeEndpoint,
}

func resolveEndpoint(c Candidate) (string, bool) {
	if c.Model.Config != nil {
		if baseURL := strings.TrimSpace(c.Model.Config.BaseURL); baseURL != "" {
			return baseURL, true
		}
	}
	if endpoint, ok := fallbackEndpoints[c.Provider]; ok && endpoint != "" {
		return endpoint, true
	}
	return "", false
}

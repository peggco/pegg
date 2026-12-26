package decision

import (
	"strings"

	"github.com/peggco/pegg/internal/core/config"
)

func IsDecisionModel(id, name string) bool {
	for _, field := range []string{id, name} {
		lower := strings.ToLower(field)
		if strings.Contains(lower, "jev") || strings.Contains(lower, "clef") || strings.Contains(lower, "decision") {
			return true
		}
	}
	return false
}

func FilterLLMModels(models []config.Model) []config.Model {
	if len(models) == 0 {
		return models
	}
	out := make([]config.Model, 0, len(models))
	for _, model := range models {
		if IsDecisionModel(model.ID, model.Name) {
			continue
		}
		out = append(out, model)
	}
	return out
}

func FilterDecisionModels(models []config.Model) []config.Model {
	if len(models) == 0 {
		return nil
	}
	out := make([]config.Model, 0, len(models))
	for _, model := range models {
		if IsDecisionModel(model.ID, model.Name) {
			out = append(out, model)
		}
	}
	return out
}

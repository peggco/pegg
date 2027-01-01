package cli

import (
	"fmt"

	"github.com/peggco/pegg/internal/core/cache"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
)

func (c *CLI) removeProvider(name string) error {
	var cacheCfg config.CacheConfig
	if err := config.Update(func(cfg *config.Config) error {
		if !removeProviderConfig(cfg, name) {
			return fmt.Errorf("provider %q not found", name)
		}
		cacheCfg = cfg.Cache
		return nil
	}); err != nil {
		return err
	}

	deleteProviderCache(cacheCfg, name)

	if c != nil && c.bus != nil {
		c.bus.Publish(event.TopicProviderRemoved, name)
	}
	if c != nil && c.log != nil {
		c.log.Finfo("provider %q removed", name)
	}
	return nil
}

func removeProviderConfig(cfg *config.Config, name string) bool {
	if cfg == nil {
		return false
	}

	found := false
	providers := make([]config.LLMConfig, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		if p.Provider == name {
			found = true
			continue
		}
		providers = append(providers, p)
	}
	if !found {
		return false
	}
	cfg.Providers = providers

	if cfg.STT != nil {
		kept := make([]config.STTProviderConfig, 0, len(cfg.STT.Providers))
		for _, entry := range cfg.STT.Providers {
			if entry.Provider == name {
				continue
			}
			kept = append(kept, entry)
		}
		cfg.STT.Providers = kept
		if cfg.STT.Provider == name {
			cfg.STT.Provider = ""
			cfg.STT.Model = ""
			cfg.STT.StreamingModel = ""
			cfg.STT.APIKey = ""
			cfg.STT.BaseURL = ""
			cfg.STT.StreamURL = ""
		}
	}

	if cfg.SmartRouter != nil && cfg.SmartRouter.Provider == name {
		cfg.SmartRouter.Provider = ""
		cfg.SmartRouter.Model = ""
	}

	for agent, def := range cfg.AgentDefaults {
		if def.Provider == name {
			delete(cfg.AgentDefaults, agent)
			continue
		}
		if def.FallbackProvider == name {
			def.FallbackProvider = ""
			def.FallbackModel = ""
			cfg.AgentDefaults[agent] = def
		}
	}

	if cfg.Compaction != nil && cfg.Compaction.SummarizerProvider == name {
		cfg.Compaction.SummarizerProvider = ""
		cfg.Compaction.SummarizerModel = ""
	}

	if cfg.Memory != nil {
		if cfg.Memory.Provider == name {
			cfg.Memory.Provider = ""
			cfg.Memory.Model = ""
		}
		if cfg.Memory.Observer != nil && cfg.Memory.Observer.Provider == name {
			cfg.Memory.Observer = nil
		}
		if cfg.Memory.Relevance != nil && cfg.Memory.Relevance.Provider == name {
			cfg.Memory.Relevance = nil
		}
	}

	if cfg.Permission != nil && cfg.Permission.JudgeProvider == name {
		cfg.Permission.JudgeProvider = ""
		cfg.Permission.JudgeModel = ""
	}

	return true
}

func deleteProviderCache(cfg config.CacheConfig, name string) {
	store, err := cache.CacheModule(cfg)
	if err != nil {
		return
	}
	defer store.Close()
	_ = store.Delete(name)
	_ = store.Delete("decision:" + name)
}

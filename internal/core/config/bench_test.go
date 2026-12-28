package config

import (
	"os"
	"testing"
)

func setBenchHome(b *testing.B) {
	b.Helper()
	home := b.TempDir()
	restoreEnv := func(key string) func() {
		old, had := os.LookupEnv(key)
		if err := os.Setenv(key, home); err != nil {
			b.Fatal(err)
		}
		return func() {
			if had {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		}
	}
	restoreHome := restoreEnv("HOME")
	restoreProfile := restoreEnv("USERPROFILE")
	b.Cleanup(func() {
		restoreHome()
		restoreProfile()
	})
}

func BenchmarkConfigDefault(b *testing.B) {
	for b.Loop() {
		if DefaultConfig().Cache.Driver == "" {
			b.Fatal("empty default config")
		}
	}
}

func BenchmarkConfigLoad(b *testing.B) {
	setBenchHome(b)
	cfg := DefaultConfig()
	cfg.Providers = []LLMConfig{{Provider: "bench", Driver: "openai", BaseURL: "https://example.invalid/v1"}}
	cfg.Compaction.Strategy = []string{"tool-clearing", "sliding-window"}
	if err := Save(cfg); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		loaded, err := Load()
		if err != nil {
			b.Fatal(err)
		}
		if loaded.Cache.Driver == "" {
			b.Fatal("empty loaded config")
		}
	}
}

func BenchmarkConfigSave(b *testing.B) {
	setBenchHome(b)
	cfg := DefaultConfig()
	cfg.Providers = []LLMConfig{{Provider: "bench", Driver: "openai", BaseURL: "https://example.invalid/v1"}}
	for b.Loop() {
		if err := Save(cfg); err != nil {
			b.Fatal(err)
		}
	}
}

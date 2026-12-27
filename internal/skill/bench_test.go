package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func preserveRegistry(b *testing.B) {
	b.Helper()
	reg.mu.RLock()
	saved := make(map[string]*Skill, len(reg.skills))
	for k, v := range reg.skills {
		saved[k] = v
	}
	reg.mu.RUnlock()
	b.Cleanup(func() {
		reg.mu.Lock()
		reg.skills = saved
		reg.mu.Unlock()
	})
}

func newBenchSkillDir(b *testing.B, count int) string {
	b.Helper()
	root := b.TempDir()
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("bench-skill-%02d", i)
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		content := fmt.Sprintf(`---
name: %s
description: Benchmark skill number %d for loading performance
allowed-tools: read write edit grep glob
when_to_use: When benchmarking skill parsing
---

# Skill %d

%s

Follow these steps carefully.
`, name, i, i, strings.Repeat("Detailed instruction line for benchmark coverage.\n", 20))
		if err := os.WriteFile(filepath.Join(dir, SkillFileName), []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	return root
}

func BenchmarkSkillParseFile(b *testing.B) {
	root := newBenchSkillDir(b, 1)
	path := filepath.Join(root, "bench-skill-00", SkillFileName)

	for b.Loop() {
		if _, err := ParseFile(path, "bench"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSkillLoadDir(b *testing.B) {
	preserveRegistry(b)
	root := newBenchSkillDir(b, 20)

	for b.Loop() {
		if err := LoadDir(root, "bench"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSkillList(b *testing.B) {
	preserveRegistry(b)
	resetRegistry()
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("bench-list-%02d", i)
		if err := Register(&Skill{Name: name, Description: "benchmark skill"}); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if len(List()) == 0 {
			b.Fatal("no skills")
		}
	}
}

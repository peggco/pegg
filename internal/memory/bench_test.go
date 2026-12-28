package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newBenchMemoryStore(b *testing.B, blocks int) *Store {
	b.Helper()
	root := b.TempDir()
	s := &Store{projectRoot: root, globalDir: b.TempDir()}
	if err := s.EnsureDirs(); err != nil {
		b.Fatal(err)
	}

	var index strings.Builder
	var session strings.Builder
	for i := 0; i < blocks; i++ {
		id := fmt.Sprintf("obs-%04d", i)
		date := "2024-01-02"
		title := fmt.Sprintf("Benchmark observation %d", i)
		keywords := "benchmark observation payload"
		if i%10 == 0 {
			keywords += " needle"
		}
		fmt.Fprintf(&index, "%s%s%s%s%s%s%s%s%s%s%s\n",
			id, indexSeparator, date, indexSeparator, "bugfix", indexSeparator,
			title, indexSeparator, keywords, indexSeparator, date+".md")
		fmt.Fprintf(&session, "## %s [bugfix] %s — %s\n", id, title, date)
		if i%10 == 0 {
			session.WriteString("narrative: found needle during benchmark run\n")
		} else {
			session.WriteString("narrative: regular observation payload without target term\n")
		}
		session.WriteString("\n")
	}
	if err := os.WriteFile(s.path(indexFile), []byte(index.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.sessionsRoot(), "2024-01-02.md"), []byte(session.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkMemorySearchFiles(b *testing.B) {
	s := newBenchMemoryStore(b, 200)
	for b.Loop() {
		if hits := s.SearchFiles("needle", 5); len(hits) == 0 {
			b.Fatal("expected hits")
		}
	}
}

func BenchmarkMemoryReadIndex(b *testing.B) {
	s := newBenchMemoryStore(b, 200)
	for b.Loop() {
		if entries, err := s.ReadIndex(); err != nil || len(entries) != 200 {
			b.Fatalf("entries=%d err=%v", len(entries), err)
		}
	}
}

func BenchmarkMemoryAppendEntries(b *testing.B) {
	s := newBenchMemoryStore(b, 50)
	indexPath := s.path(indexFile)
	sessionPath := filepath.Join(s.sessionsRoot(), timeNow().Format("2006-01-02")+".md")
	initialIndex, err := os.ReadFile(indexPath)
	if err != nil {
		b.Fatal(err)
	}
	initialSession, err := os.ReadFile(sessionPath)
	if err != nil && !os.IsNotExist(err) {
		b.Fatal(err)
	}
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if err := os.WriteFile(indexPath, initialIndex, 0o644); err != nil {
			b.Fatal(err)
		}
		if initialSession == nil {
			_ = os.Remove(sessionPath)
		} else if err := os.WriteFile(sessionPath, initialSession, 0o644); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()

		rows := []IndexEntry{{
			ID:       fmt.Sprintf("obs-new-%d", i),
			Date:     "2024-01-02",
			Type:     "bugfix",
			Title:    "appended benchmark entry",
			Keywords: "benchmark append",
			File:     "2024-01-02.md",
		}}
		blocks := []string{fmt.Sprintf("## obs-new-%d [bugfix] appended benchmark entry — 2024-01-02\nnarrative: benchmark append", i)}
		if _, err := s.AppendEntries(blocks, rows); err != nil {
			b.Fatal(err)
		}
	}
}

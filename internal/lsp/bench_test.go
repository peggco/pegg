package lsp

import (
	"testing"

	"github.com/peggco/pegg/internal/vfs"
)

func newBenchManager(b *testing.B) *Manager {
	b.Helper()
	fs, err := vfs.New(b.TempDir(), vfs.Options{})
	if err != nil {
		b.Fatal(err)
	}
	m := NewManager(fs, nil)
	b.Cleanup(func() { _ = m.Close() })
	return m
}

func BenchmarkManagerReadDiagnosticsNoServers(b *testing.B) {
	m := newBenchManager(b)
	for b.Loop() {
		if diags := m.readDiagnostics("src/a.go"); len(diags) != 0 {
			b.Fatal("unexpected diagnostics")
		}
	}
}

func BenchmarkManagerTouchNoServers(b *testing.B) {
	m := newBenchManager(b)
	for b.Loop() {
		m.touch("src/a.go")
	}
}

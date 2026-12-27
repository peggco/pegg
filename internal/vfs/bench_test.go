package vfs

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type benchWorkspace struct {
	root  string
	files []string
}

func newBenchWorkspace(b *testing.B, files, lines int) benchWorkspace {
	b.Helper()
	root := b.TempDir()

	writeFile := func(rel string, data []byte) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			b.Fatal(err)
		}
	}

	writeFile(".gitignore", []byte("node_modules/\ndist/\n*.tmp\n"))
	writeFile("README.md", benchContent(0, 80, "readme"))
	writeFile("go.mod", []byte("module example.com/bench\n\ngo 1.22\n"))

	relFiles := make([]string, 0, files)
	for i := 0; i < files; i++ {
		dir := fmt.Sprintf("pkg/group%d/module%d", i%4, i%3)
		ext := "go"
		if i%7 == 0 {
			ext = "md"
		}
		rel := fmt.Sprintf("%s/file%d.%s", dir, i, ext)
		writeFile(rel, benchContent(i, lines, ext))
		relFiles = append(relFiles, rel)
	}

	if err := os.MkdirAll(filepath.Join(root, "node_modules", "dep"), 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		writeFile(fmt.Sprintf("node_modules/dep/file%d.js", i), benchContent(i, lines, "js"))
	}

	return benchWorkspace{root: root, files: relFiles}
}

func benchContent(seed, lines int, kind string) []byte {
	var sb strings.Builder
	sb.Grow(lines * 60)
	for i := 0; i < lines; i++ {
		if i%25 == seed%25 {
			sb.WriteString("needle target line for benchmark matching ")
		}
		sb.WriteString(kind)
		sb.WriteString(" line ")
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString(" payload ")
		sb.WriteString(strings.Repeat("x", 24))
		sb.WriteString("\n")
	}
	return []byte(sb.String())
}

func newBenchVFS(b *testing.B, root string, withSnapshots bool) *VFS {
	b.Helper()
	opts := Options{}
	if withSnapshots {
		opts.SnapshotPath = filepath.Join(b.TempDir(), "snapshots.json")
	}
	fs, err := New(root, opts)
	if err != nil {
		b.Fatal(err)
	}
	return fs
}

func BenchmarkVFSResolve(b *testing.B) {
	ws := newBenchWorkspace(b, 12, 20)
	fs := newBenchVFS(b, ws.root, false)
	path := ws.files[0]

	for b.Loop() {
		if _, err := fs.Resolve(path); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSStat(b *testing.B) {
	ws := newBenchWorkspace(b, 12, 20)
	fs := newBenchVFS(b, ws.root, false)
	path := ws.files[0]

	for b.Loop() {
		if _, err := fs.StatCtx(b.Context(), path); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSReadRange(b *testing.B) {
	for _, tc := range []struct {
		name  string
		lines int
	}{
		{name: "small_2KB", lines: 20},
		{name: "medium_8KB", lines: 80},
		{name: "large_128KB", lines: 1200},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ws := newBenchWorkspace(b, 4, tc.lines)
			fs := newBenchVFS(b, ws.root, false)
			path := ws.files[0]

			for b.Loop() {
				if _, err := fs.ReadRangeCtx(b.Context(), path, 1, 50); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVFSReadRangeSnapshot(b *testing.B) {
	b.Run("repeated_same_file", func(b *testing.B) {
		ws := newBenchWorkspace(b, 4, 80)
		fs := newBenchVFS(b, ws.root, true)
		path := ws.files[0]
		if _, err := fs.ReadRange(path, 1, 50); err != nil {
			b.Fatal(err)
		}

		for b.Loop() {
			if _, err := fs.ReadRangeCtx(b.Context(), path, 1, 50); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("distinct_files", func(b *testing.B) {
		ws := newBenchWorkspace(b, 32, 80)
		fs := newBenchVFS(b, ws.root, true)
		idx := 0

		for b.Loop() {
			if _, err := fs.ReadRangeCtx(b.Context(), ws.files[idx%len(ws.files)], 1, 50); err != nil {
				b.Fatal(err)
			}
			idx++
		}
	})
}

func BenchmarkVFSWrite(b *testing.B) {
	ws := newBenchWorkspace(b, 4, 20)
	fs := newBenchVFS(b, ws.root, true)
	path := "pkg/generated/out.txt"
	data := benchContent(1, 60, "write")

	for b.Loop() {
		if _, err := fs.WriteCtx(b.Context(), path, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSEdit(b *testing.B) {
	ws := newBenchWorkspace(b, 4, 60)
	fs := newBenchVFS(b, ws.root, true)
	path := ws.files[0]
	if _, err := fs.Read(path); err != nil {
		b.Fatal(err)
	}

	idx := 0
	for b.Loop() {
		oldString, newString := " line 0 payload", " line 0 EDITED!"
		if idx%2 == 1 {
			oldString, newString = " line 0 EDITED!", " line 0 payload"
		}
		if _, err := fs.EditCtx(b.Context(), path, oldString, newString, false); err != nil {
			b.Fatal(err)
		}
		idx++
	}
}

func BenchmarkVFSList(b *testing.B) {
	ws := newBenchWorkspace(b, 40, 20)
	fs := newBenchVFS(b, ws.root, false)

	for b.Loop() {
		if _, err := fs.ListCtx(b.Context(), "."); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSListRecursive(b *testing.B) {
	ws := newBenchWorkspace(b, 40, 20)
	fs := newBenchVFS(b, ws.root, false)

	for b.Loop() {
		if _, err := fs.ListRecursiveCtx(b.Context(), "."); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSGlob(b *testing.B) {
	ws := newBenchWorkspace(b, 40, 20)
	fs := newBenchVFS(b, ws.root, false)

	for b.Loop() {
		if _, err := fs.GlobCtx(b.Context(), "**/*.go", "."); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVFSGrep(b *testing.B) {
	ws := newBenchWorkspace(b, 40, 80)
	fs := newBenchVFS(b, ws.root, false)

	b.Run("content", func(b *testing.B) {
		for b.Loop() {
			if _, err := fs.GrepCtx(b.Context(), "needle", ".", []string{"*.go"}, GrepModeContent, 100); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("count", func(b *testing.B) {
		for b.Loop() {
			if _, err := fs.GrepCtx(b.Context(), "needle", ".", []string{"*.go"}, GrepModeCount, 100); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkVFSIgnored(b *testing.B) {
	ws := newBenchWorkspace(b, 8, 10)
	fs := newBenchVFS(b, ws.root, false)
	paths := []string{
		ws.files[0],
		"node_modules/dep/file0.js",
		"pkg/group0/module0/file0.go",
	}

	for i := 0; b.Loop(); i++ {
		path := paths[i%len(paths)]
		got := fs.ignorer.Ignored(path, false)
		want := path == "node_modules/dep/file0.js"
		if got != want {
			b.Fatalf("Ignored(%q) = %v, want %v", path, got, want)
		}
	}
}

func BenchmarkVFSCanonical(b *testing.B) {
	ws := newBenchWorkspace(b, 4, 10)
	path := filepath.Join(ws.root, filepath.FromSlash(ws.files[0]))

	for b.Loop() {
		if canonical(path) == "" {
			b.Fatal("empty canonical path")
		}
	}
}

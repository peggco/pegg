package file

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peggco/pegg/internal/agent/tool"
	"github.com/peggco/pegg/internal/vfs"
)

type benchEnv struct {
	root  string
	fs    *vfs.VFS
	files []string
}

func newBenchEnv(b *testing.B, files, lines int) benchEnv {
	b.Helper()
	root := b.TempDir()
	write := func(rel string, data []byte) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			b.Fatal(err)
		}
	}

	write(".gitignore", []byte("node_modules/\n*.tmp\n"))
	relFiles := make([]string, 0, files)
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("pkg/group%d/file%d.go", i%3, i)
		var sb strings.Builder
		for line := 0; line < lines; line++ {
			sb.WriteString("package bench\nline ")
			sb.WriteString(fmt.Sprintf("%d", line))
			if line%20 == i%20 {
				sb.WriteString(" needle")
			}
			sb.WriteString(" " + strings.Repeat("x", 32) + "\n")
		}
		write(rel, []byte(sb.String()))
		relFiles = append(relFiles, rel)
	}
	write("node_modules/dep/index.js", []byte("module.exports = 1;\n"))

	fs, err := vfs.New(root, vfs.Options{})
	if err != nil {
		b.Fatal(err)
	}
	return benchEnv{root: root, fs: fs, files: relFiles}
}

func benchExecute(b *testing.B, tl tool.Tool, args func(int) string) {
	b.Helper()
	for i := 0; b.Loop(); i++ {
		if _, err := tl.Execute(b.Context(), args(i)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkToolRead(b *testing.B) {
	env := newBenchEnv(b, 12, 80)
	read := readTool(env.fs)
	filePath := env.files[0]

	b.Run("full", func(b *testing.B) {
		benchExecute(b, read, func(int) string {
			return fmt.Sprintf(`{"filePath":%q}`, filePath)
		})
	})

	b.Run("range", func(b *testing.B) {
		benchExecute(b, read, func(int) string {
			return fmt.Sprintf(`{"filePath":%q,"offset":10,"limit":20}`, filePath)
		})
	})

	b.Run("directory", func(b *testing.B) {
		benchExecute(b, read, func(int) string {
			return `{"filePath":"."}`
		})
	})
}

func BenchmarkToolWrite(b *testing.B) {
	env := newBenchEnv(b, 4, 20)
	write := writeTool(env.fs)
	content := strings.Repeat("written line\n", 60)
	args := fmt.Sprintf(`{"filePath":"out/result.txt","content":%q}`, content)

	benchExecute(b, write, func(int) string { return args })
}

func BenchmarkToolEdit(b *testing.B) {
	env := newBenchEnv(b, 4, 80)
	filePath := env.files[0]
	if _, err := env.fs.Read(filePath); err != nil {
		b.Fatal(err)
	}
	edit := editTool(env.fs)

	benchExecute(b, edit, func(i int) string {
		oldString, newString := "line 0 ", "line 0X"
		if i%2 == 1 {
			oldString, newString = "line 0X", "line 0 "
		}
		return fmt.Sprintf(`{"filePath":%q,"oldString":%q,"newString":%q}`, filePath, oldString, newString)
	})
}

func BenchmarkToolList(b *testing.B) {
	env := newBenchEnv(b, 24, 10)
	list := listTool(env.fs)

	benchExecute(b, list, func(int) string { return `{}` })
}

func BenchmarkToolGlob(b *testing.B) {
	env := newBenchEnv(b, 24, 10)
	glob := globTool(env.fs)

	benchExecute(b, glob, func(int) string { return `{"pattern":"**/*.go"}` })
}

func BenchmarkToolGrep(b *testing.B) {
	env := newBenchEnv(b, 24, 60)
	grep := grepTool(env.fs)

	b.Run("content", func(b *testing.B) {
		benchExecute(b, grep, func(int) string { return `{"pattern":"needle","include":"*.go"}` })
	})

	b.Run("files_with_matches", func(b *testing.B) {
		benchExecute(b, grep, func(int) string {
			return `{"pattern":"needle","include":"*.go","mode":"files_with_matches"}`
		})
	})
}

package clipboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const commandTimeout = 3 * time.Second

type clipboardCommand struct {
	name string
	args []string
}

var (
	lookPath = exec.LookPath
	runCmd   = func(ctx context.Context, path string, args []string, stdin string) error {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Stdin = strings.NewReader(stdin)
		return cmd.Run()
	}
)

func WriteText(text string) error {
	return writeText(runtime.GOOS, os.Getenv("WAYLAND_DISPLAY") != "", text)
}

func writeText(goos string, wayland bool, text string) error {
	candidates := candidatesFor(goos, wayland)
	var lastErr error
	for _, candidate := range candidates {
		path, err := lookPath(candidate.name)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		err = runCmd(ctx, path, candidate.args, text)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return fmt.Errorf("clipboard unavailable: %w", lastErr)
	}
	return errors.New("clipboard unavailable: " + unavailableHint(goos))
}

func candidatesFor(goos string, wayland bool) []clipboardCommand {
	switch goos {
	case "darwin":
		return []clipboardCommand{{name: "pbcopy"}}
	case "windows":
		return []clipboardCommand{{name: "clip"}}
	default:
		var out []clipboardCommand
		if wayland {
			out = append(out, clipboardCommand{name: "wl-copy"})
		}
		out = append(out,
			clipboardCommand{name: "xclip", args: []string{"-selection", "clipboard"}},
			clipboardCommand{name: "xsel", args: []string{"--clipboard", "--input"}},
		)
		if !wayland {
			out = append(out, clipboardCommand{name: "wl-copy"})
		}
		return out
	}
}

func unavailableHint(goos string) string {
	switch goos {
	case "darwin":
		return "pbcopy not found"
	case "windows":
		return "clip not found"
	default:
		return "install wl-clipboard (wl-copy), xclip, or xsel"
	}
}

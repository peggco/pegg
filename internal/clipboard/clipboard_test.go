package clipboard

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type invocation struct {
	path  string
	args  []string
	stdin string
}

func stubClipboard(t *testing.T, available map[string]string, fail map[string]bool) *[]invocation {
	t.Helper()
	origLook, origRun := lookPath, runCmd
	t.Cleanup(func() {
		lookPath = origLook
		runCmd = origRun
	})
	var calls []invocation
	lookPath = func(file string) (string, error) {
		if path, ok := available[file]; ok {
			return path, nil
		}
		return "", errors.New("not found")
	}
	runCmd = func(ctx context.Context, path string, args []string, stdin string) error {
		calls = append(calls, invocation{path: path, args: append([]string(nil), args...), stdin: stdin})
		if fail[path] {
			return errors.New("failed")
		}
		return nil
	}
	return &calls
}

func TestWriteTextPlatformCommands(t *testing.T) {
	cases := []struct {
		name     string
		goos     string
		wayland  bool
		bins     map[string]string
		wantPath string
		wantArgs []string
	}{
		{
			name:     "darwin pbcopy",
			goos:     "darwin",
			bins:     map[string]string{"pbcopy": "/usr/bin/pbcopy"},
			wantPath: "/usr/bin/pbcopy",
		},
		{
			name:     "windows clip",
			goos:     "windows",
			bins:     map[string]string{"clip": "C:\\clip.exe"},
			wantPath: "C:\\clip.exe",
		},
		{
			name:     "wayland prefers wl-copy",
			goos:     "linux",
			wayland:  true,
			bins:     map[string]string{"wl-copy": "/usr/bin/wl-copy", "xclip": "/usr/bin/xclip"},
			wantPath: "/usr/bin/wl-copy",
		},
		{
			name:     "x11 prefers xclip",
			goos:     "linux",
			bins:     map[string]string{"xclip": "/usr/bin/xclip", "xsel": "/usr/bin/xsel"},
			wantPath: "/usr/bin/xclip",
			wantArgs: []string{"-selection", "clipboard"},
		},
		{
			name:     "x11 falls back to xsel",
			goos:     "linux",
			bins:     map[string]string{"xsel": "/usr/bin/xsel"},
			wantPath: "/usr/bin/xsel",
			wantArgs: []string{"--clipboard", "--input"},
		},
		{
			name:     "x11 falls back to wl-copy",
			goos:     "linux",
			bins:     map[string]string{"wl-copy": "/usr/bin/wl-copy"},
			wantPath: "/usr/bin/wl-copy",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := stubClipboard(t, tc.bins, nil)
			if err := writeText(tc.goos, tc.wayland, "hello"); err != nil {
				t.Fatalf("writeText: %v", err)
			}
			if len(*calls) != 1 {
				t.Fatalf("calls = %#v, want 1", *calls)
			}
			if (*calls)[0].path != tc.wantPath {
				t.Fatalf("path = %q, want %q", (*calls)[0].path, tc.wantPath)
			}
			if (*calls)[0].stdin != "hello" {
				t.Fatalf("stdin = %q", (*calls)[0].stdin)
			}
			if len(tc.wantArgs) > 0 {
				if strings.Join((*calls)[0].args, " ") != strings.Join(tc.wantArgs, " ") {
					t.Fatalf("args = %#v, want %#v", (*calls)[0].args, tc.wantArgs)
				}
			}
		})
	}
}

func TestWriteTextFallsBackOnCommandFailure(t *testing.T) {
	calls := stubClipboard(t,
		map[string]string{"wl-copy": "/usr/bin/wl-copy", "xclip": "/usr/bin/xclip"},
		map[string]bool{"/usr/bin/wl-copy": true},
	)
	if err := writeText("linux", true, "text"); err != nil {
		t.Fatalf("writeText: %v", err)
	}
	if len(*calls) != 2 || (*calls)[0].path != "/usr/bin/wl-copy" || (*calls)[1].path != "/usr/bin/xclip" {
		t.Fatalf("calls = %#v", *calls)
	}
}

func TestWriteTextUnavailable(t *testing.T) {
	stubClipboard(t, nil, nil)
	for _, tc := range []struct {
		goos string
		want string
	}{
		{"linux", "install wl-clipboard"},
		{"darwin", "pbcopy not found"},
		{"windows", "clip not found"},
	} {
		err := writeText(tc.goos, false, "text")
		if err == nil || !strings.Contains(err.Error(), "clipboard unavailable") || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("err(%s) = %v", tc.goos, err)
		}
	}
}

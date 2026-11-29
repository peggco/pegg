//go:build darwin

package credentials

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"os/user"
	"regexp"
	"strings"
	"time"
)

// securityPath is the macOS keychain CLI. Shelling out to it keeps this package
// cgo-free and mirrors how Claude Code itself stores the item.
const securityPath = "/usr/bin/security"

// securityNotFound is the exit code /usr/bin/security uses when no matching
// keychain item exists.
const securityNotFound = 44

// securityTimeout bounds a single security invocation. It is generous because
// reading a locked keychain can show an unlock prompt first.
const securityTimeout = 60 * time.Second

// securityKeychain talks to the macOS login keychain through /usr/bin/security.
type securityKeychain struct {
	service string
	// run executes security with the given arguments and returns its standard
	// output. Tests replace it so they never touch a real keychain.
	run func(args ...string) ([]byte, error)
}

func newClaudeKeychain() claudeKeychain {
	return &securityKeychain{service: claudeKeychainService, run: runSecurity}
}

func (k *securityKeychain) Load() ([]byte, error) {
	out, err := k.run("find-generic-password", "-s", k.service, "-w")
	if err != nil {
		if exitCode(err) == securityNotFound {
			return nil, ErrNotLoggedIn
		}
		return nil, fmt.Errorf("credentials: read claude keychain item: %w", err)
	}
	data := bytes.TrimRight(out, "\r\n")
	if len(data) == 0 {
		return nil, ErrNotLoggedIn
	}
	return data, nil
}

func (k *securityKeychain) Save(data []byte) error {
	// -U updates the existing item in place, so its creation date and access
	// control list survive. -a is mandatory, so reuse the account the item
	// already carries and fall back to the current user.
	if _, err := k.run("add-generic-password", "-U", "-a", k.account(), "-s", k.service, "-w", string(data)); err != nil {
		return fmt.Errorf("credentials: write claude keychain item: %w", err)
	}
	return nil
}

var securityAccountRE = regexp.MustCompile(`"acct"<blob>="([^"]*)"`)

// account returns the account name of the existing keychain item, falling back
// to the current username when the item or the attribute is unreadable.
func (k *securityKeychain) account() string {
	out, err := k.run("find-generic-password", "-s", k.service)
	if err == nil {
		if m := securityAccountRE.FindSubmatch(out); m != nil && len(m[1]) > 0 {
			return string(m[1])
		}
	}
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	return "pegg"
}

// runSecurity invokes /usr/bin/security and returns its standard output.
// Secrets stay out of files and logs: stdout is returned to the caller and only
// stderr is folded into errors. Writing passes the blob in argv, which on macOS
// is readable only by the same user or root - the same boundary that already
// guards the keychain item itself.
func runSecurity(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), securityTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, securityPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return nil, err
		}
		return nil, &securityError{err: err, msg: msg}
	}
	return stdout.Bytes(), nil
}

// securityError keeps the original exit error available to errors.As while
// adding the message security printed on stderr.
type securityError struct {
	err error
	msg string
}

func (e *securityError) Error() string { return e.msg }
func (e *securityError) Unwrap() error { return e.err }

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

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

const securityPath = "/usr/bin/security"

const securityNotFound = 44

const securityTimeout = 60 * time.Second

type securityKeychain struct {
	service string
	run     func(args ...string) ([]byte, error)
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
	if _, err := k.run("add-generic-password", "-U", "-a", k.account(), "-s", k.service, "-w", string(data)); err != nil {
		return fmt.Errorf("credentials: write claude keychain item: %w", err)
	}
	return nil
}

var securityAccountRE = regexp.MustCompile(`"acct"<blob>="([^"]*)"`)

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

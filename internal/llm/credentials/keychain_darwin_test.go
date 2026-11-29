//go:build darwin

package credentials

import (
	"errors"
	"os/exec"
	"reflect"
	"testing"
)

// stubSecurity replays canned responses for /usr/bin/security so the real
// keychain is never touched.
type stubSecurity struct {
	calls   [][]string
	find    []byte
	findErr error
	attrs   []byte
	addErr  error
}

func (s *stubSecurity) run(args ...string) ([]byte, error) {
	s.calls = append(s.calls, args)
	switch {
	case args[0] == "find-generic-password" && args[len(args)-1] == "-w":
		return s.find, s.findErr
	case args[0] == "find-generic-password":
		return s.attrs, nil
	default:
		return nil, s.addErr
	}
}

func newStubKeychain(s *stubSecurity) *securityKeychain {
	return &securityKeychain{service: claudeKeychainService, run: s.run}
}

func TestSecurityKeychainLoad(t *testing.T) {
	s := &stubSecurity{find: []byte("{\"claudeAiOauth\":{\"accessToken\":\"tok\"}}\n")}
	data, err := newStubKeychain(s).Load()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"claudeAiOauth":{"accessToken":"tok"}}` {
		t.Fatalf("data = %q", data)
	}
	want := []string{"find-generic-password", "-s", claudeKeychainService, "-w"}
	if !reflect.DeepEqual(s.calls[0], want) {
		t.Fatalf("args = %v, want %v", s.calls[0], want)
	}
}

func TestSecurityKeychainLoadMissingItem(t *testing.T) {
	s := &stubSecurity{findErr: exitErr(securityNotFound)}
	if _, err := newStubKeychain(s).Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}
}

func TestSecurityKeychainLoadEmptyItem(t *testing.T) {
	s := &stubSecurity{find: []byte("\n")}
	if _, err := newStubKeychain(s).Load(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}
}

func TestSecurityKeychainLoadOtherFailure(t *testing.T) {
	s := &stubSecurity{findErr: exitErr(1)}
	_, err := newStubKeychain(s).Load()
	if err == nil || errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want a read failure", err)
	}
}

func TestSecurityKeychainSaveReusesAccount(t *testing.T) {
	s := &stubSecurity{attrs: []byte(`    "acct"<blob>="someone@example.com"` + "\n" + `    "svce"<blob>="Claude Code-credentials"`)}
	if err := newStubKeychain(s).Save([]byte(`{"claudeAiOauth":{"accessToken":"tok-new"}}`)); err != nil {
		t.Fatal(err)
	}
	add := s.calls[len(s.calls)-1]
	want := []string{
		"add-generic-password", "-U",
		"-a", "someone@example.com",
		"-s", claudeKeychainService,
		"-w", `{"claudeAiOauth":{"accessToken":"tok-new"}}`,
	}
	if !reflect.DeepEqual(add, want) {
		t.Fatalf("args = %v, want %v", add, want)
	}
}

func TestSecurityKeychainSaveFallsBackToCurrentUser(t *testing.T) {
	s := &stubSecurity{attrs: []byte(`    "acct"<blob>=<NULL>`)}
	if err := newStubKeychain(s).Save([]byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	add := s.calls[len(s.calls)-1]
	if len(add) < 4 || add[2] != "-a" || add[3] == "" {
		t.Fatalf("args = %v, want a non-empty account", add)
	}
}

func TestSecurityKeychainSaveFailure(t *testing.T) {
	s := &stubSecurity{attrs: []byte(`    "acct"<blob>="x"`), addErr: exitErr(1)}
	if err := newStubKeychain(s).Save([]byte(`{}`)); err == nil {
		t.Fatal("want an error")
	}
}

func TestNewClaudeKeychainIsAvailableOnDarwin(t *testing.T) {
	if newClaudeKeychain() == nil {
		t.Fatal("darwin should expose a keychain")
	}
}

// exitErr builds an *exec.ExitError carrying the given exit code by running a
// command that is guaranteed to fail with it.
func exitErr(code int) error {
	err := exec.Command("/bin/sh", "-c", "exit "+itoa(int64(code))).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		panic("expected an exit error")
	}
	return exit
}

func TestNewClaudeUsesKeychainByDefaultOnDarwin(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if c := NewClaude(); c.keychain == nil {
		t.Fatal("macOS should fall back to the login keychain")
	}
}

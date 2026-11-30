package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeClaudeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeAccessTokenValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok-valid","refreshToken":"rt","expiresAt":`+itoa(exp)+`,"subscriptionType":"max","unknown":"keep"}}`)

	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true }))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-valid" {
		t.Fatalf("token = %q, want tok-valid", token)
	}
	if called {
		t.Fatal("refresh endpoint should not be called for a valid token")
	}
}

func TestClaudeRefresh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.json")
	expired := time.Now().Add(-time.Hour).UnixMilli()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok-old","refreshToken":"rt-old","expiresAt":`+itoa(expired)+`,"subscriptionType":"max","rateLimitTier":"x","unknown":{"a":1}}}`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content-type = %q", got)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["grant_type"] != "refresh_token" || body["refresh_token"] != "rt-old" {
			t.Errorf("refresh body = %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt-new","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-new" {
		t.Fatalf("token = %q, want tok-new", token)
	}

	data, _ := os.ReadFile(path)
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"unknown"`) || !strings.Contains(string(data), `"rateLimitTier"`) {
		t.Fatalf("unknown fields were dropped: %s", data)
	}
	var oauth map[string]json.RawMessage
	_ = json.Unmarshal(root["claudeAiOauth"], &oauth)
	if got := rawString(oauth, "accessToken"); got != "tok-new" {
		t.Fatalf("persisted accessToken = %q, want tok-new", got)
	}
	if got := rawString(oauth, "refreshToken"); got != "rt-new" {
		t.Fatalf("persisted refreshToken = %q, want rt-new", got)
	}
	n, ok := rawInt(oauth, "expiresAt")
	if !ok || n < 1e11 {
		t.Fatalf("persisted expiresAt = %d (ok=%v), want millisecond value", n, ok)
	}
}

func TestClaudeRefreshPreservesSecondsUnit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.json")
	expiredSec := time.Now().Add(-time.Hour).Unix()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok-old","refreshToken":"rt","expiresAt":`+itoa(expiredSec)+`}}`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt2","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL}
	if _, err := c.AccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var root map[string]json.RawMessage
	_ = json.Unmarshal(data, &root)
	var oauth map[string]json.RawMessage
	_ = json.Unmarshal(root["claudeAiOauth"], &oauth)
	n, _ := rawInt(oauth, "expiresAt")
	if n >= 1e11 {
		t.Fatalf("expiresAt = %d, want a seconds value (< 1e11)", n)
	}
}

func TestClaudeNotLoggedIn(t *testing.T) {
	c := &Claude{path: filepath.Join(t.TempDir(), "missing.json"), tokenURL: "http://unused"}
	if _, err := c.AccessToken(context.Background()); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}
}

func TestClaudeStatus(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok","refreshToken":"rt","expiresAt":`+itoa(exp)+`,"subscriptionType":"pro","email":"u@example.com"}}`)

	st := (&Claude{path: path}).Status()
	if !st.LoggedIn || st.Plan != "pro" || st.Account != "u@example.com" {
		t.Fatalf("status = %+v", st)
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}

// fakeKeychain stands in for the macOS login keychain so tests never touch a
// real one.
type fakeKeychain struct {
	data     []byte
	missing  bool
	loadErr  error
	saveErr  error
	loads    int
	saves    int
	lastSave []byte
}

func (k *fakeKeychain) Load() ([]byte, error) {
	k.loads++
	if k.loadErr != nil {
		return nil, k.loadErr
	}
	if k.missing {
		return nil, ErrNotLoggedIn
	}
	return k.data, nil
}

func (k *fakeKeychain) Save(data []byte) error {
	k.saves++
	if k.saveErr != nil {
		return k.saveErr
	}
	k.lastSave = append([]byte(nil), data...)
	k.data = append([]byte(nil), data...)
	return nil
}

func TestClaudeAccessTokenFromKeychainWhenFileMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-kc","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}

	c := &Claude{path: path, tokenURL: "http://unused", keychain: kc}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-kc" {
		t.Fatalf("token = %q, want tok-kc", token)
	}
	if kc.loads == 0 {
		t.Fatal("keychain was never read")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("credentials file should not be created, stat err = %v", err)
	}
}

func TestClaudeAccessTokenPrefersFileOverKeychain(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok-file","refreshToken":"rt","expiresAt":`+itoa(exp)+`}}`)
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-kc","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}

	c := &Claude{path: path, tokenURL: "http://unused", keychain: kc}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-file" {
		t.Fatalf("token = %q, want tok-file", token)
	}
	if kc.loads != 0 {
		t.Fatalf("keychain was read %d times, want 0", kc.loads)
	}
}

func TestClaudeFallsBackToKeychainWhenFileHasNoOAuth(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	writeClaudeFile(t, path, `{"otherProvider":{"accessToken":"nope"}}`)
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-kc","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}

	c := &Claude{path: path, tokenURL: "http://unused", keychain: kc}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-kc" {
		t.Fatalf("token = %q, want tok-kc", token)
	}
}

func TestClaudeRefreshWritesBackToKeychain(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	expired := time.Now().Add(-time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-old","refreshToken":"rt-old","expiresAt":` + itoa(expired) + `,"subscriptionType":"max","unknown":{"a":1}}}`)}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["refresh_token"] != "rt-old" {
			t.Errorf("refresh body = %v", body)
		}
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt-new","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL, keychain: kc}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-new" {
		t.Fatalf("token = %q, want tok-new", token)
	}
	if kc.saves != 1 {
		t.Fatalf("keychain saves = %d, want 1", kc.saves)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("refreshed token must not be written to disk, stat err = %v", err)
	}

	var root map[string]json.RawMessage
	if err := json.Unmarshal(kc.lastSave, &root); err != nil {
		t.Fatal(err)
	}
	var oauth map[string]json.RawMessage
	_ = json.Unmarshal(root["claudeAiOauth"], &oauth)
	if got := rawString(oauth, "accessToken"); got != "tok-new" {
		t.Fatalf("stored accessToken = %q, want tok-new", got)
	}
	if got := rawString(oauth, "refreshToken"); got != "rt-new" {
		t.Fatalf("stored refreshToken = %q, want rt-new", got)
	}
	if !strings.Contains(string(kc.lastSave), `"unknown"`) || !strings.Contains(string(kc.lastSave), `"subscriptionType"`) {
		t.Fatalf("unknown fields were dropped: %s", kc.lastSave)
	}
	n, ok := rawInt(oauth, "expiresAt")
	if !ok || n < 1e11 {
		t.Fatalf("stored expiresAt = %d (ok=%v), want millisecond value", n, ok)
	}
}

func TestClaudeExplicitRefreshWritesBackToKeychain(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt-new","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL, keychain: kc}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if kc.saves != 1 {
		t.Fatalf("keychain saves = %d, want 1", kc.saves)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("refreshed token must not be written to disk, stat err = %v", err)
	}
}

func TestClaudeFileRefreshDoesNotTouchKeychain(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	expired := time.Now().Add(-time.Hour).UnixMilli()
	writeClaudeFile(t, path, `{"claudeAiOauth":{"accessToken":"tok-old","refreshToken":"rt-old","expiresAt":`+itoa(expired)+`}}`)
	kc := &fakeKeychain{missing: true}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt-new","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL, keychain: kc}
	if _, err := c.AccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if kc.saves != 0 {
		t.Fatalf("keychain saves = %d, want 0", kc.saves)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "tok-new") {
		t.Fatalf("file was not updated: %s", data)
	}
}

func TestClaudeKeychainNotLoggedIn(t *testing.T) {
	c := &Claude{
		path:     filepath.Join(t.TempDir(), "missing.json"),
		tokenURL: "http://unused",
		keychain: &fakeKeychain{missing: true},
	}
	if _, err := c.AccessToken(context.Background()); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}
}

func TestClaudeKeychainErrorSurfacesWhenFileMissing(t *testing.T) {
	boom := errors.New("keychain locked")
	c := &Claude{
		path:     filepath.Join(t.TempDir(), "missing.json"),
		tokenURL: "http://unused",
		keychain: &fakeKeychain{loadErr: boom},
	}
	if _, err := c.AccessToken(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestClaudeStatusFromKeychain(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok","refreshToken":"rt","expiresAt":` + itoa(exp) + `,"subscriptionType":"pro","email":"u@example.com"}}`)}

	st := (&Claude{path: path, keychain: kc}).Status()
	if !st.LoggedIn || st.Plan != "pro" || st.Account != "u@example.com" {
		t.Fatalf("status = %+v", st)
	}
}

func TestClaudeNoKeychainKeepsFileBehavior(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	c := &Claude{path: path, tokenURL: "http://unused"}
	if _, err := c.AccessToken(context.Background()); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}
}

func TestNewClaudeSkipsKeychainForExplicitConfigDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if c := NewClaude(); c.keychain != nil {
		t.Fatal("CLAUDE_CONFIG_DIR should pin credentials to the named file")
	}
}

func TestClaudeKeychainErrorSurfacesWhenFileHasNoOAuth(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	writeClaudeFile(t, path, `{"otherProvider":{"accessToken":"nope"}}`)
	boom := errors.New("keychain locked")
	c := &Claude{
		path:     path,
		tokenURL: "http://unused",
		keychain: &fakeKeychain{loadErr: boom},
	}
	if _, err := c.AccessToken(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestClaudeCachesKeychainRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-kc","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}
	c := &Claude{path: path, tokenURL: "http://unused", keychain: kc}
	for i := 0; i < 3; i++ {
		if _, err := c.AccessToken(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if kc.loads != 1 {
		t.Fatalf("keychain loads = %d, want 1", kc.loads)
	}
}

func TestClaudeRefreshUpdatesKeychainCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	expired := time.Now().Add(-time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-old","refreshToken":"rt-old","expiresAt":` + itoa(expired) + `}}`)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"tok-new","refresh_token":"rt-new","expires_in":3600}`))
	}))
	defer srv.Close()

	c := &Claude{path: path, tokenURL: srv.URL, keychain: kc}
	if _, err := c.AccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	token, err := c.AccessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-new" {
		t.Fatalf("token = %q, want tok-new", token)
	}
	if kc.loads != 1 {
		t.Fatalf("keychain loads = %d, want 1", kc.loads)
	}
	if kc.saves != 1 {
		t.Fatalf("keychain saves = %d, want 1", kc.saves)
	}
}

func TestClaudeKeychainCacheExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".credentials.json")
	exp := time.Now().Add(time.Hour).UnixMilli()
	kc := &fakeKeychain{data: []byte(`{"claudeAiOauth":{"accessToken":"tok-kc","refreshToken":"rt","expiresAt":` + itoa(exp) + `}}`)}
	c := &Claude{path: path, tokenURL: "http://unused", keychain: kc}
	if _, err := c.AccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.cacheMu.Lock()
	c.cachedKeychainAt = time.Now().Add(-2 * keychainCacheTTL)
	c.cacheMu.Unlock()
	if _, err := c.AccessToken(context.Background()); err != nil {
		t.Fatal(err)
	}
	if kc.loads != 2 {
		t.Fatalf("keychain loads = %d, want 2", kc.loads)
	}
}

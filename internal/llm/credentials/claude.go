package credentials

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	claudeTokenURL = "https://console.anthropic.com/v1/oauth/token"
	claudeClientID = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"

	refreshSkew      = 60 * time.Second
	keychainCacheTTL = time.Minute
)

// claudeSource records where a set of credentials was read from, so a refreshed
// token is written back to the same place.
type claudeSource int

const (
	claudeSourceFile claudeSource = iota
	claudeSourceKeychain
)

type Claude struct {
	path     string
	tokenURL string
	// keychain is the macOS login keychain item Claude Code uses there; nil on
	// platforms that have none.
	keychain         claudeKeychain
	mu               sync.Mutex
	cacheMu          sync.Mutex
	cachedKeychain   []byte
	cachedKeychainAt time.Time
}

func NewClaude() *Claude {
	c := &Claude{path: claudeCredentialsPath(), tokenURL: claudeTokenURL}
	// An explicit CLAUDE_CONFIG_DIR names the credentials file to use, so honour
	// it exactly. Otherwise fall back to the macOS login keychain, which is
	// where Claude Code keeps its credentials on that platform.
	if strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")) == "" {
		c.keychain = newClaudeKeychain()
	}
	return c
}

func claudeCredentialsPath() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, ".credentials.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".credentials.json"
	}
	return filepath.Join(home, ".claude", ".credentials.json")
}

func (c *Claude) AccessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var token string
	err := c.withLock(func() error {
		root, oauth, source, err := c.load()
		if err != nil {
			return err
		}
		access := rawString(oauth, "accessToken")
		refresh := rawString(oauth, "refreshToken")
		if access == "" && refresh == "" {
			return ErrNotLoggedIn
		}

		exp, unitMs := parseExpiry(oauth)
		if refresh != "" && (exp.IsZero() || time.Now().Add(refreshSkew).After(exp)) {
			tokens, err := refreshClaude(ctx, c.tokenURL, refresh)
			if err != nil {
				return err
			}
			access = tokens.AccessToken
			oauth["accessToken"] = jsonString(tokens.AccessToken)
			if tokens.RefreshToken != "" {
				oauth["refreshToken"] = jsonString(tokens.RefreshToken)
			}
			oauth["expiresAt"] = jsonInt(expiryValue(tokens.ExpiresIn, unitMs))
			root["claudeAiOauth"] = marshalRaw(oauth)
			if err := c.save(root, source); err != nil {
				return err
			}
		}
		if access == "" {
			return ErrNotLoggedIn
		}
		token = access
		return nil
	})
	return token, err
}

func (c *Claude) Refresh(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.withLock(func() error {
		root, oauth, source, err := c.load()
		if err != nil {
			return err
		}
		refresh := rawString(oauth, "refreshToken")
		if refresh == "" {
			return ErrNotLoggedIn
		}
		_, unitMs := parseExpiry(oauth)
		tokens, err := refreshClaude(ctx, c.tokenURL, refresh)
		if err != nil {
			return err
		}
		oauth["accessToken"] = jsonString(tokens.AccessToken)
		if tokens.RefreshToken != "" {
			oauth["refreshToken"] = jsonString(tokens.RefreshToken)
		}
		oauth["expiresAt"] = jsonInt(expiryValue(tokens.ExpiresIn, unitMs))
		root["claudeAiOauth"] = marshalRaw(oauth)
		return c.save(root, source)
	})
}

func (c *Claude) Status() Status {
	_, oauth, _, err := c.load()
	if err != nil {
		return Status{Provider: "claude"}
	}
	exp, _ := parseExpiry(oauth)
	return Status{
		Provider:  "claude",
		Account:   rawString(oauth, "email"),
		Plan:      rawString(oauth, "subscriptionType"),
		ExpiresAt: exp,
		LoggedIn:  rawString(oauth, "accessToken") != "" || rawString(oauth, "refreshToken") != "",
	}
}

// withLock serializes reads and refreshes across processes. The lock file sits
// next to the credentials file on every platform, including the macOS keychain
// path, so concurrent refreshes cannot overwrite each other either way.
func (c *Claude) withLock(fn func() error) error {
	lock := c.path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		return fmt.Errorf("credentials: create claude config dir: %w", err)
	}
	return lockFile(lock, fn)
}

// load reads the credentials from .credentials.json, falling back to the macOS
// login keychain when the file is missing or carries no usable OAuth block.
// The returned source says where they came from.
func (c *Claude) load() (map[string]json.RawMessage, map[string]json.RawMessage, claudeSource, error) {
	root, oauth, fileErr := c.loadFile()
	if fileErr == nil && hasClaudeOAuth(oauth) {
		return root, oauth, claudeSourceFile, nil
	}
	if c.keychain != nil {
		kcRoot, kcOAuth, kcErr := c.loadKeychain()
		if kcErr == nil && hasClaudeOAuth(kcOAuth) {
			return kcRoot, kcOAuth, claudeSourceKeychain, nil
		}
		if kcErr != nil && !errors.Is(kcErr, ErrNotLoggedIn) {
			return nil, nil, claudeSourceKeychain, kcErr
		}
	}
	if fileErr != nil {
		return nil, nil, claudeSourceFile, fileErr
	}
	return root, oauth, claudeSourceFile, nil
}

func (c *Claude) loadFile() (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	data, err := os.ReadFile(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, ErrNotLoggedIn
		}
		return nil, nil, fmt.Errorf("credentials: read claude credentials: %w", err)
	}
	return parseClaudeCredentials(data)
}

func (c *Claude) loadKeychain() (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	data, ok := c.cachedKeychainBlob()
	if !ok {
		loaded, err := c.keychain.Load()
		if err != nil {
			return nil, nil, err
		}
		data = loaded
		c.storeKeychainBlob(data)
	}
	return parseClaudeCredentials(data)
}

func (c *Claude) cachedKeychainBlob() ([]byte, bool) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if c.cachedKeychain == nil || time.Since(c.cachedKeychainAt) > keychainCacheTTL {
		return nil, false
	}
	return c.cachedKeychain, true
}

func (c *Claude) storeKeychainBlob(data []byte) {
	c.cacheMu.Lock()
	c.cachedKeychain = append([]byte(nil), data...)
	c.cachedKeychainAt = time.Now()
	c.cacheMu.Unlock()
}

func parseClaudeCredentials(data []byte) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, fmt.Errorf("credentials: parse claude credentials: %w", err)
	}
	oauth := map[string]json.RawMessage{}
	if raw, ok := root["claudeAiOauth"]; ok {
		if err := json.Unmarshal(raw, &oauth); err != nil {
			return nil, nil, fmt.Errorf("credentials: parse claude oauth block: %w", err)
		}
	}
	return root, oauth, nil
}

func hasClaudeOAuth(oauth map[string]json.RawMessage) bool {
	return rawString(oauth, "accessToken") != "" || rawString(oauth, "refreshToken") != ""
}

// save writes the credentials back to wherever they were read from, so a token
// refreshed out of the keychain is never spilled to disk in plain text.
func (c *Claude) save(root map[string]json.RawMessage, source claudeSource) error {
	if source == claudeSourceKeychain {
		if c.keychain == nil {
			return fmt.Errorf("credentials: no claude keychain available")
		}
		data, err := json.Marshal(root)
		if err != nil {
			return fmt.Errorf("credentials: marshal claude credentials: %w", err)
		}
		if err := c.keychain.Save(data); err != nil {
			return err
		}
		c.storeKeychainBlob(data)
		return nil
	}
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("credentials: marshal claude credentials: %w", err)
	}
	return writeJSONAtomic(c.path, data)
}

type claudeTokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
}

func refreshClaude(ctx context.Context, tokenURL, refreshToken string) (claudeTokens, error) {
	body, _ := json.Marshal(map[string]any{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
		"client_id":     claudeClientID,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(body))
	if err != nil {
		return claudeTokens{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return claudeTokens{}, fmt.Errorf("credentials: refresh claude token: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return claudeTokens{}, fmt.Errorf("credentials: refresh claude token: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return claudeTokens{}, fmt.Errorf("credentials: parse refresh response: %w", err)
	}
	if parsed.AccessToken == "" {
		return claudeTokens{}, fmt.Errorf("credentials: refresh response missing access_token")
	}
	if parsed.ExpiresIn <= 0 {
		parsed.ExpiresIn = 3600
	}
	return claudeTokens{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		ExpiresIn:    parsed.ExpiresIn,
	}, nil
}

func rawString(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func rawInt(m map[string]json.RawMessage, key string) (int64, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		if v, err := n.Int64(); err == nil {
			return v, true
		}
		if f, err := n.Float64(); err == nil {
			return int64(f), true
		}
	}
	return 0, false
}

func parseExpiry(oauth map[string]json.RawMessage) (time.Time, bool) {
	n, ok := rawInt(oauth, "expiresAt")
	if !ok || n == 0 {
		return time.Time{}, true
	}
	if n >= 1e11 {
		return time.UnixMilli(n), true
	}
	return time.Unix(n, 0), false
}

func expiryValue(expiresInSec int64, unitMs bool) int64 {
	t := time.Now().Add(time.Duration(expiresInSec) * time.Second)
	if unitMs {
		return t.UnixMilli()
	}
	return t.Unix()
}

func jsonString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

func jsonInt(n int64) json.RawMessage {
	return json.RawMessage(strconv.FormatInt(n, 10))
}

func marshalRaw(m map[string]json.RawMessage) json.RawMessage {
	b, _ := json.Marshal(m)
	return b
}

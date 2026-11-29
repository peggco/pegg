//go:build !darwin

package credentials

// newClaudeKeychain reports that this platform has no Claude Code keychain, so
// credentials are read from and written to .credentials.json only.
func newClaudeKeychain() claudeKeychain { return nil }

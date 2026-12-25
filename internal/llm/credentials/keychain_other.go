//go:build !darwin

package credentials

func newClaudeKeychain() claudeKeychain { return nil }

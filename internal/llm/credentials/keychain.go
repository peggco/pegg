package credentials

// claudeKeychainService is the service name Claude Code uses for the keychain
// item that holds its OAuth credentials on macOS.
const claudeKeychainService = "Claude Code-credentials"

// claudeKeychain reads and writes the credential blob that Claude Code stores
// in the macOS login keychain. The payload is the same JSON document that
// Claude Code writes to .credentials.json on other platforms.
//
// newClaudeKeychain returns nil on platforms that have no such keychain, and
// callers must treat a nil keychain as "file only".
type claudeKeychain interface {
	// Load returns the stored JSON blob, or ErrNotLoggedIn when no item exists.
	Load() ([]byte, error)
	// Save replaces the stored JSON blob, keeping the existing item in place.
	Save(data []byte) error
}

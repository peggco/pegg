package credentials

const claudeKeychainService = "Claude Code-credentials"

type claudeKeychain interface {
	Load() ([]byte, error)
	Save(data []byte) error
}

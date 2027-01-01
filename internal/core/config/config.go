package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	json "github.com/goccy/go-json"
)

type LLMConfig struct {
	Provider        string            `json:"provider"`
	Driver          string            `json:"driver"`
	APIKey          string            `json:"api_key,omitempty"`
	BaseURL         string            `json:"base_url,omitempty"`
	Timeout         int               `json:"timeout,omitempty"`
	MaxRetries      int               `json:"max_retries,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	SystemFirstOnly *bool             `json:"system_first_only,omitempty"`
	Models          []Model           `json:"models,omitempty"`
}

func (c LLMConfig) SystemFirstOnlyValue() bool {
	return c.SystemFirstOnly != nil && *c.SystemFirstOnly
}

type AgentModelDefault struct {
	Provider         string `json:"provider,omitempty"`
	Model            string `json:"model,omitempty"`
	FallbackProvider string `json:"fallback_provider,omitempty"`
	FallbackModel    string `json:"fallback_model,omitempty"`
}

type ModelRef struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

const DefaultLoggerLevel = "info"

const (
	ChatHistoryDetailed = "detailed"
	ChatHistoryCompact  = "compact"
)

func NormalizeChatHistoryMode(mode string) string {
	if mode == ChatHistoryDetailed {
		return ChatHistoryDetailed
	}
	return ChatHistoryCompact
}

type LoggerConfig struct {
	Driver      string `json:"driver"`
	Level       string `json:"level,omitempty"`
	MaxLogCount int    `json:"max_log_count"`
}

type CacheConfig struct {
	Driver string `json:"driver"`
}

type NotificationConfig struct {
	Drivers []string `json:"drivers"`
	Enabled bool     `json:"enabled"`
}

type SessionConfig struct {
	Driver string `json:"driver"`
}

type MCPServerConfig struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type LanguageServerConfig struct {
	Command      string            `json:"command,omitempty"`
	Args         []string          `json:"args,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	FileTypes    []string          `json:"filetypes,omitempty"`
	RootMarkers  []string          `json:"rootMarkers,omitempty"`
	Download     string            `json:"download,omitempty"`
	Install      string            `json:"install,omitempty"`
	Version      string            `json:"version,omitempty"`
	Enabled      *bool             `json:"enabled,omitempty"`
	IdleMessages int               `json:"idleMessages,omitempty"`
}

const DefaultIdleMessages = 5

func (c LanguageServerConfig) IdleMessagesValue() int {
	if c.IdleMessages <= 0 {
		return DefaultIdleMessages
	}
	return c.IdleMessages
}

type ServerConfig struct {
	Host            string            `json:"host,omitempty"`
	Port            int               `json:"port,omitempty"`
	RequiredHeaders map[string]string `json:"required_headers,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	CORSOrigins     []string          `json:"cors_origins,omitempty"`
}

type PermissionConfig struct {
	Default        string            `json:"default"`
	JudgeProvider  string            `json:"judge_provider,omitempty"`
	JudgeModel     string            `json:"judge_model,omitempty"`
	JudgeThreshold *float64          `json:"judge_threshold,omitempty"`
	Rules          map[string]string `json:"rules,omitempty"`
}

const DefaultJudgeThreshold = 0.6

func (p *PermissionConfig) JudgeThresholdValue() float64 {
	if p == nil || p.JudgeThreshold == nil {
		return DefaultJudgeThreshold
	}
	return *p.JudgeThreshold
}

type PluginConfig struct {
	Enabled bool                       `json:"enabled,omitempty"`
	Exclude []string                   `json:"exclude,omitempty"`
	Options map[string]json.RawMessage `json:"options,omitempty"`
}

type ConnectConfig struct {
	Enabled             bool     `json:"enabled"`
	Token               string   `json:"token,omitempty"`
	AutoApprove         bool     `json:"auto_approve,omitempty"`
	MaxConcurrency      int      `json:"max_concurrency,omitempty"`
	AllowedMethods      []string `json:"allowed_methods,omitempty"`
	DeviceName          string   `json:"device_name,omitempty"`
	ResponseTimeoutSecs int      `json:"response_timeout_secs,omitempty"`
}

const ConnectRelayURL = "wss://connect.pegg.dev"

const DefaultConnectConcurrency = 4

const DefaultConnectResponseTimeoutSecs = 180

type STTModel struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Streaming bool   `json:"streaming,omitempty"`
}

type STTProviderConfig struct {
	Provider  string     `json:"provider"`
	Driver    string     `json:"driver"`
	APIKey    string     `json:"api_key,omitempty"`
	BaseURL   string     `json:"base_url,omitempty"`
	StreamURL string     `json:"stream_url,omitempty"`
	Models    []STTModel `json:"models,omitempty"`
}

type STTConfig struct {
	Providers       []STTProviderConfig `json:"providers,omitempty"`
	Provider        string              `json:"provider,omitempty"`
	Model           string              `json:"model,omitempty"`
	StreamingModel  string              `json:"streaming_model,omitempty"`
	RecordCommand   string              `json:"record_command,omitempty"`
	MaxDurationSecs int                 `json:"max_duration_secs,omitempty"`

	APIKey    string `json:"api_key,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	StreamURL string `json:"stream_url,omitempty"`
}

const DefaultSTTMaxDurationSecs = 120

func (s *STTConfig) MaxDurationValue() int {
	if s == nil || s.MaxDurationSecs <= 0 {
		return DefaultSTTMaxDurationSecs
	}
	return s.MaxDurationSecs
}

func (s *STTConfig) ProviderConfig(name string) (STTProviderConfig, bool) {
	if s == nil {
		return STTProviderConfig{}, false
	}
	for _, p := range s.Providers {
		if p.Provider == name {
			if p.APIKey == "" && s.APIKey != "" {
				p.APIKey = s.APIKey
			}
			if p.BaseURL == "" && s.BaseURL != "" {
				p.BaseURL = s.BaseURL
			}
			if p.StreamURL == "" && s.StreamURL != "" {
				p.StreamURL = s.StreamURL
			}
			return p, true
		}
	}
	if name != "" && name == s.Provider && s.APIKey != "" {
		return STTProviderConfig{Provider: name, APIKey: s.APIKey, BaseURL: s.BaseURL, StreamURL: s.StreamURL}, true
	}
	return STTProviderConfig{}, false
}

func (s *STTConfig) UpsertProvider(entry STTProviderConfig) {
	if s == nil || entry.Provider == "" {
		return
	}
	for i := range s.Providers {
		if s.Providers[i].Provider == entry.Provider {
			s.Providers[i] = entry
			return
		}
	}
	s.Providers = append(s.Providers, entry)
}

func (s *STTConfig) HasModel() bool {
	return s != nil && s.Provider != "" && s.Model != ""
}

type CompactionConfig struct {
	Enabled            bool     `json:"enabled"`
	Strategy           []string `json:"strategy"`
	Threshold          float64  `json:"threshold"`
	MaxMessages        int      `json:"max_messages"`
	MaxToolOutputChars int      `json:"max_tool_output_chars"`
	SummarizerProvider string   `json:"summarizer_provider,omitempty"`
	SummarizerModel    string   `json:"summarizer_model,omitempty"`
}

type StallConfig struct {
	Enabled     *bool `json:"enabled,omitempty"`
	TimeoutSecs int   `json:"timeout_secs,omitempty"`
	MaxRetries  int   `json:"max_retries"`
}

const DefaultStallTimeoutSecs = 30

func boolPtr(v bool) *bool { return &v }

func (s *StallConfig) EnabledValue() bool {
	if s == nil || s.Enabled == nil {
		return true
	}
	return *s.Enabled
}

func (s *StallConfig) TimeoutValue() time.Duration {
	if s == nil || s.TimeoutSecs <= 0 {
		return DefaultStallTimeoutSecs * time.Second
	}
	return time.Duration(s.TimeoutSecs) * time.Second
}

type RouterAgentConfig struct {
	Default    []string            `json:"default,omitempty"`
	Difficulty map[string][]string `json:"difficulty,omitempty"`
	Images     []string            `json:"images,omitempty"`
}

type SmartRouterConfig struct {
	Enabled  bool                         `json:"enabled"`
	Provider string                       `json:"provider,omitempty"`
	Model    string                       `json:"model,omitempty"`
	Agents   map[string]RouterAgentConfig `json:"agents,omitempty"`
}

type SchedulerConfig struct {
	Enabled      bool   `json:"enabled"`
	StoreDir     string `json:"store_dir,omitempty"`
	HistoryLimit int    `json:"history_limit,omitempty"`
}

const DefaultSchedulerHistoryLimit = 50

func (s *SchedulerConfig) HistoryLimitValue() int {
	if s == nil || s.HistoryLimit <= 0 {
		return DefaultSchedulerHistoryLimit
	}
	return s.HistoryLimit
}

type MemoryConfig struct {
	Enabled       bool      `json:"enabled"`
	Provider      string    `json:"provider,omitempty"`
	Model         string    `json:"model,omitempty"`
	Observer      *ModelRef `json:"observer,omitempty"`
	Relevance     *ModelRef `json:"relevance,omitempty"`
	Gate          string    `json:"gate,omitempty"`
	Threshold     *float64  `json:"threshold,omitempty"`
	ContextBudget int       `json:"context_budget,omitempty"`
	MaxResults    int       `json:"max_results,omitempty"`
	Consolidate   *bool     `json:"consolidate,omitempty"`
	SkipTools     []string  `json:"skip_tools,omitempty"`
}

const (
	DefaultMemoryThreshold  = 0.6
	DefaultMemoryBudget     = 8000
	DefaultMemoryMaxResults = 5

	GateAuto     = "auto"
	GateDecision = "decision"
	GateLLM      = "llm"
	GateScore    = "score"
	GateOff      = "off"
)

var gateModes = []string{GateAuto, GateDecision, GateLLM, GateScore, GateOff}

func (m *MemoryConfig) ThresholdValue() float64 {
	if m == nil || m.Threshold == nil {
		return DefaultMemoryThreshold
	}
	return *m.Threshold
}

func (m *MemoryConfig) BudgetValue() int {
	if m == nil || m.ContextBudget <= 0 {
		return DefaultMemoryBudget
	}
	return m.ContextBudget
}

func (m *MemoryConfig) MaxResultsValue() int {
	if m == nil || m.MaxResults <= 0 {
		return DefaultMemoryMaxResults
	}
	return m.MaxResults
}

func (m *MemoryConfig) ConsolidateValue() bool {
	if m == nil || m.Consolidate == nil {
		return true
	}
	return *m.Consolidate
}

func (m *MemoryConfig) GateValue() string {
	if m == nil || m.Gate == "" {
		return GateAuto
	}
	for _, mode := range gateModes {
		if m.Gate == mode {
			return mode
		}
	}
	return GateAuto
}

func GateModes() []string { return gateModes }

type OnboardingConfig struct {
	ProviderSetupDismissed bool `json:"provider_setup_dismissed,omitempty"`
}

type Config struct {
	Providers       []LLMConfig                     `json:"providers"`
	Onboarding      *OnboardingConfig               `json:"onboarding,omitempty"`
	Logger          LoggerConfig                    `json:"logger"`
	Cache           CacheConfig                     `json:"cache"`
	Session         SessionConfig                   `json:"session"`
	Notification    NotificationConfig              `json:"notification"`
	Server          ServerConfig                    `json:"server,omitempty"`
	Theme           string                          `json:"theme,omitempty"`
	Language        string                          `json:"language,omitempty"`
	ChatHistoryMode string                          `json:"chat_history_mode,omitempty"`
	Permission      *PermissionConfig               `json:"permission,omitempty"`
	Compaction      *CompactionConfig               `json:"compaction,omitempty"`
	Stall           *StallConfig                    `json:"stall,omitempty"`
	AgentDefaults   map[string]AgentModelDefault    `json:"agent_defaults,omitempty"`
	SmartRouter     *SmartRouterConfig              `json:"smart_router,omitempty"`
	Memory          *MemoryConfig                   `json:"memory,omitempty"`
	Scheduler       *SchedulerConfig                `json:"scheduler,omitempty"`
	Plugins         PluginConfig                    `json:"plugins,omitempty"`
	Hooks           *HooksConfig                    `json:"hooks,omitempty"`
	ChangeJournal   *ChangeJournalConfig            `json:"changejournal,omitempty"`
	Connect         *ConnectConfig                  `json:"connect,omitempty"`
	STT             *STTConfig                      `json:"stt,omitempty"`
	MCPServers      map[string]MCPServerConfig      `json:"mcp_servers,omitempty"`
	LanguageServers map[string]LanguageServerConfig `json:"language_servers,omitempty"`
}

func (c *Config) LLMProvider(name string) (LLMConfig, bool) {
	if c == nil {
		return LLMConfig{}, false
	}
	for _, entry := range c.Providers {
		if entry.Provider == name {
			return entry, true
		}
	}
	return LLMConfig{}, false
}

type HooksConfig struct {
	Enabled        *bool    `json:"enabled,omitempty"`
	Disabled       []string `json:"disabled,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

func (h *HooksConfig) Active() bool {
	if h == nil {
		return true
	}
	return h.Enabled == nil || *h.Enabled
}

const (
	DefaultChangeJournalMaxFileSize = 1 << 20
	DefaultChangeJournalBudget      = 64 << 20
	DefaultChangeJournalRetention   = 30
)

type ChangeJournalConfig struct {
	Enabled       *bool `json:"enabled,omitempty"`
	MaxFileSize   int64 `json:"max_file_size,omitempty"`
	Budget        int64 `json:"budget,omitempty"`
	RetentionDays int   `json:"retention_days,omitempty"`
}

func (c *ChangeJournalConfig) Active() bool {
	if c == nil {
		return true
	}
	return c.Enabled == nil || *c.Enabled
}

func normalizeChangeJournal(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.ChangeJournal == nil {
		cfg.ChangeJournal = &ChangeJournalConfig{}
	}
	if cfg.ChangeJournal.MaxFileSize <= 0 {
		cfg.ChangeJournal.MaxFileSize = DefaultChangeJournalMaxFileSize
	}
	if cfg.ChangeJournal.Budget <= 0 {
		cfg.ChangeJournal.Budget = DefaultChangeJournalBudget
	}
	if cfg.ChangeJournal.RetentionDays <= 0 {
		cfg.ChangeJournal.RetentionDays = DefaultChangeJournalRetention
	}
}

func normalizeHooks(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.Hooks == nil {
		cfg.Hooks = &HooksConfig{}
	}
	if cfg.Hooks.TimeoutSeconds <= 0 {
		cfg.Hooks.TimeoutSeconds = 5
	}
	if cfg.Hooks.TimeoutSeconds > 60 {
		cfg.Hooks.TimeoutSeconds = 60
	}
}

func DefaultConfig() *Config {
	return &Config{
		Providers:  []LLMConfig{},
		Onboarding: &OnboardingConfig{},
		Logger: LoggerConfig{
			Driver:      "sqlite",
			Level:       DefaultLoggerLevel,
			MaxLogCount: 1000,
		},
		Cache: CacheConfig{
			Driver: "sqlite",
		},
		Session: SessionConfig{
			Driver: "sqlite",
		},
		Notification: NotificationConfig{
			Drivers: []string{"os"},
			Enabled: true,
		},
		Server: ServerConfig{
			Host: "127.0.0.1",
			Port: 8080,
		},
		Theme:           "dark",
		Language:        "en",
		ChatHistoryMode: ChatHistoryCompact,
		Permission: &PermissionConfig{
			Default: "semi-ask",
			Rules: map[string]string{
				"read":            "semi-ask",
				"write":           "semi-ask",
				"edit":            "semi-ask",
				"delete":          "semi-ask",
				"list":            "semi-ask",
				"glob":            "semi-ask",
				"grep":            "semi-ask",
				"bash":            "semi-judge",
				"todo":            "allow",
				"todoread":        "allow",
				"todowrite":       "allow",
				"webfetch":        "allow",
				"websearch":       "allow",
				"searchskill":     "allow",
				"loadskill":       "allow",
				"task":            "allow",
				"taskstatus":      "allow",
				"askuserquestion": "allow",
				"enterplanmode":   "ask",
				"exitplanmode":    "ask",
				"schedule":        "semi-ask",
			},
		},
		Plugins: PluginConfig{
			Enabled: true,
		},
		Hooks: &HooksConfig{
			TimeoutSeconds: 5,
		},
		ChangeJournal: &ChangeJournalConfig{
			MaxFileSize:   DefaultChangeJournalMaxFileSize,
			Budget:        DefaultChangeJournalBudget,
			RetentionDays: DefaultChangeJournalRetention,
		},
		Connect: &ConnectConfig{
			Enabled:        false,
			MaxConcurrency: DefaultConnectConcurrency,
		},
		STT: &STTConfig{
			MaxDurationSecs: DefaultSTTMaxDurationSecs,
		},
		Compaction: &CompactionConfig{
			Enabled:            true,
			Strategy:           []string{"tool-clearing", "sliding-window"},
			Threshold:          80,
			MaxMessages:        50,
			MaxToolOutputChars: 4000,
		},
		Stall: &StallConfig{
			Enabled:     boolPtr(true),
			TimeoutSecs: DefaultStallTimeoutSecs,
			MaxRetries:  0,
		},
		SmartRouter: &SmartRouterConfig{
			Enabled: false,
			Agents:  make(map[string]RouterAgentConfig),
		},
		Memory: &MemoryConfig{
			Enabled:       true,
			ContextBudget: DefaultMemoryBudget,
			MaxResults:    DefaultMemoryMaxResults,
		},
		Scheduler: &SchedulerConfig{
			Enabled:      true,
			HistoryLimit: DefaultSchedulerHistoryLimit,
		},
		MCPServers:      make(map[string]MCPServerConfig),
		LanguageServers: make(map[string]LanguageServerConfig),
	}
}

func HasConfiguredProvider(cfg *Config) bool {
	if cfg == nil {
		return false
	}
	for _, provider := range cfg.Providers {
		if providerConfigured(provider) {
			return true
		}
	}
	return false
}

func NeedsProviderSetup(cfg *Config) bool {
	if cfg != nil && cfg.Onboarding != nil && cfg.Onboarding.ProviderSetupDismissed {
		return false
	}
	return !HasConfiguredProvider(cfg)
}

func DismissProviderSetup() error {
	return Update(func(cfg *Config) error {
		if cfg.Onboarding == nil {
			cfg.Onboarding = &OnboardingConfig{}
		}
		cfg.Onboarding.ProviderSetupDismissed = true
		return nil
	})
}

const (
	placeholderProvider = "opencode-zen"
	peggForeverProvider = "pegg-forever"
)

func providerConfigured(provider LLMConfig) bool {
	if provider.Provider == peggForeverProvider && strings.TrimSpace(provider.APIKey) == "" {
		return false
	}
	if isPlaceholderProvider(provider) {
		return false
	}
	return provider.APIKey != "" ||
		provider.BaseURL != "" ||
		len(provider.Headers) > 0 ||
		len(provider.Models) > 0
}

func isPlaceholderProvider(provider LLMConfig) bool {
	return provider.Provider == placeholderProvider &&
		provider.APIKey == "" &&
		provider.BaseURL == "" &&
		len(provider.Headers) == 0 &&
		len(provider.Models) == 0
}

func GetConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	return filepath.Join(home, GlobalConfigDirName), nil
}

func GetConfigPath(paths ...string) (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", err
	}
	allPaths := append([]string{configDir}, paths...)
	return filepath.Join(allPaths...), nil
}

func Load() (*Config, error) {
	config := DefaultConfig()

	configPath, err := GetConfigPath(GlobalConfigFileName)
	if err != nil {
		return config, nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return config, nil
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	if err := json.Unmarshal(data, config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	normalizeSTTDrivers(config)
	normalizeHooks(config)
	normalizeChangeJournal(config)

	return config, nil
}

func normalizeSTTDrivers(cfg *Config) {
	if cfg == nil || cfg.STT == nil {
		return
	}
	for i := range cfg.STT.Providers {
		entry := &cfg.STT.Providers[i]
		if entry.Driver != "" {
			continue
		}
		if entry.Provider == "pegg-team" || strings.HasPrefix(entry.Provider, "pegg-team ") {
			entry.Driver = "openai"
		}
	}
}

func Save(config *Config) error {
	configPath, err := GetConfigPath(GlobalConfigFileName)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	tmp := configPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	if err := os.Rename(tmp, configPath); err != nil {
		if removeErr := os.Remove(configPath); removeErr != nil && !os.IsNotExist(removeErr) {
			_ = os.Remove(tmp)
			return fmt.Errorf("failed to replace config file: %w", err)
		}
		if renameErr := os.Rename(tmp, configPath); renameErr != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("failed to write config file: %w", renameErr)
		}
	}
	_ = os.Chmod(configPath, 0600)

	return nil
}

func Update(fn func(*Config) error) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	if err := fn(cfg); err != nil {
		return err
	}
	return Save(cfg)
}

func SaveIfNotExists(config *Config) error {
	configPath, err := GetConfigPath(GlobalConfigFileName)
	if err != nil {
		return err
	}

	if _, err := os.Stat(configPath); err == nil {
		return nil
	}

	return Save(config)
}

func GetProvider(name string) (LLMConfig, bool) {
	cfg, err := Load()
	if err != nil {
		return LLMConfig{}, false
	}
	for _, p := range cfg.Providers {
		if p.Provider == name {
			return p, true
		}
	}
	return LLMConfig{}, false
}

func UpsertProvider(provider LLMConfig) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	for i := range cfg.Providers {
		if cfg.Providers[i].Provider == provider.Provider {
			cfg.Providers[i] = provider
			return Save(cfg)
		}
	}

	cfg.Providers = append(cfg.Providers, provider)
	return Save(cfg)
}

func RemoveProvider(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	found := false
	providers := cfg.Providers[:0]
	for _, p := range cfg.Providers {
		if p.Provider == name {
			found = true
			continue
		}
		providers = append(providers, p)
	}
	if !found {
		return fmt.Errorf("provider %q not found", name)
	}

	cfg.Providers = providers
	return Save(cfg)
}

func UpsertMCPServer(name string, server MCPServerConfig) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	if cfg.MCPServers == nil {
		cfg.MCPServers = make(map[string]MCPServerConfig)
	}
	cfg.MCPServers[name] = server
	return Save(cfg)
}

func RemoveMCPServer(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	if _, ok := cfg.MCPServers[name]; !ok {
		return fmt.Errorf("mcp server %q not found", name)
	}

	delete(cfg.MCPServers, name)
	return Save(cfg)
}

func UpsertLanguageServer(name string, server LanguageServerConfig) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	if cfg.LanguageServers == nil {
		cfg.LanguageServers = make(map[string]LanguageServerConfig)
	}
	cfg.LanguageServers[name] = server
	return Save(cfg)
}

func RemoveLanguageServer(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}

	if _, ok := cfg.LanguageServers[name]; !ok {
		return fmt.Errorf("language server %q not found", name)
	}

	delete(cfg.LanguageServers, name)
	return Save(cfg)
}

func SaveTheme(theme string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	cfg.Theme = theme
	return Save(cfg)
}

func SaveLanguage(language string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	cfg.Language = language
	return Save(cfg)
}

func SaveChatHistoryMode(mode string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	cfg.ChatHistoryMode = NormalizeChatHistoryMode(mode)
	return Save(cfg)
}

func UpsertPermission(cfg *PermissionConfig) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.Permission = cfg
	return Save(c)
}

func UpsertCompaction(cfg *CompactionConfig) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.Compaction = cfg
	return Save(c)
}

func UpsertMemory(cfg *MemoryConfig) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.Memory = cfg
	return Save(c)
}

func UpsertConnect(cfg *ConnectConfig) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.Connect = cfg
	return Save(c)
}

func UpsertSTT(cfg *STTConfig) error {
	c, err := Load()
	if err != nil {
		return err
	}
	c.STT = cfg
	return Save(c)
}

func TogglePlugin(name string) (bool, error) {
	cfg, err := Load()
	if err != nil {
		return false, err
	}

	exclude := cfg.Plugins.Exclude
	found := false
	for i, n := range exclude {
		if n == name {
			exclude = append(exclude[:i], exclude[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		exclude = append(exclude, name)
	}
	cfg.Plugins.Exclude = exclude

	if err := Save(cfg); err != nil {
		return false, err
	}

	return !found, nil
}

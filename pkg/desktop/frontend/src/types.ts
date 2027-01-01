export type SessionMode = "auto" | "plan" | "build";

export interface ContentBlock {
  type: string;
  text?: string;
  data?: string;
  mimeType?: string;
  uri?: string;
  name?: string;
  resource?: { uri: string; mimeType?: string; text?: string; blob?: string };
}

export interface ToolCallLocation {
  path: string;
  line?: number;
}

export interface Diff {
  path: string;
  oldText?: string;
  newText: string;
}

export interface ToolCallContent {
  type: string;
  diff?: Diff;
  content?: ContentBlock;
}

export interface PlanEntry {
  content: string;
  priority?: string;
  status?: string;
}

export interface AttachmentInfo {
  name: string;
  mediaType?: string;
  type?: string;
  size?: number;
  path?: string;
}

export interface QueueItem {
  id: string;
  text: string;
  attachments?: AttachmentInfo[];
  createdAt?: string;
}

export interface QueueAttachment {
  name: string;
  mediaType?: string;
  type?: string;
  size?: number;
  path?: string;
  data?: string;
  text?: string;
}

export interface SlashCommand {
  name: string;
  description?: string;
  _meta?: Record<string, unknown>;
}

export interface UsageLimitWindow {
  window: string;
  percent: number;
}

export interface UsageLimits {
  windows?: UsageLimitWindow[];
}

export interface UsageCardData {
  provider?: string;
  model?: string;
  inputTokens: number;
  outputTokens: number;
  totalTokens: number;
  cost: number;
  contextUsed: number;
  contextWindow: number;
  contextPercent: number;
  limits?: UsageLimits;
}

export interface SessionConfigSelectOption {
  value: string;
  name: string;
  description?: string;
}

export interface SessionConfigOption {
  id: string;
  name: string;
  description?: string;
  category?: string;
  type: string;
  currentValue: unknown;
  options?: SessionConfigSelectOption[];
}

export interface SessionModeState {
  currentModeId: string;
  availableModes: { id: string; name: string; description?: string }[];
}

export interface SessionUpdate {
  sessionUpdate: string;
  _meta?: Record<string, unknown>;
  messageId?: string;
  content?: ContentBlock | ToolCallContent[];
  toolCallId?: string;
  name?: string;
  title?: string;
  kind?: string;
  status?: string;
  locations?: ToolCallLocation[];
  rawInput?: unknown;
  rawOutput?: unknown;
  entries?: PlanEntry[];
  availableCommands?: SlashCommand[];
  currentModeId?: string;
  configOptions?: SessionConfigOption[];
  updatedAt?: string;
  used?: number;
  size?: number;
  cost?: { amount: number; currency: string };
  severity?: "info" | "warning" | "error";
  description?: string;
  compactionId?: string;
  summary?: ContentBlock[];
  error?: string;
  revert?: RevertState;
  queue?: QueueItem[];
}

export interface RevertChange {
  path: string;
  op: string;
  status?: string;
  reason?: string;
  additions?: number;
  deletions?: number;
}

export interface RevertState {
  action?: string;
  revertId?: string;
  files?: RevertChange[];
  restored?: number;
  deleted?: number;
  conflicts?: number;
  skipped?: number;
}

export interface SessionListItem {
  id: string;
  title: string;
  projectDir?: string;
  provider?: string;
  model?: string;
  mode?: string;
  usage?: {
    prompt_tokens?: number;
    completion_tokens?: number;
    total_tokens?: number;
    cost?: number;
  };
  createdAt: string;
  updatedAt: string;
}

export interface SessionListResult {
  sessions: SessionListItem[];
  nextCursor?: string;
}

export interface SessionInfo {
  acpId: string;
  peggId: string;
  cwd: string;
  title: string;
  mode: SessionMode | string;
  provider: string;
  model: string;
  reasoningEffort?: string;
  permissionMode?: string;
  commands?: SlashCommand[];
  historyOldestSeq?: number;
  historyHasMore?: boolean;
  queue?: QueueItem[];
}

export interface ModelEntry {
  provider: string;
  model: { id: string; name?: string; owned_by?: string };
  reasoningEfforts?: string[];
}

export interface ModelListResult {
  models: ModelEntry[];
  preferred?: ModelEntry;
  decisionModels?: ModelEntry[];
}

export interface PromptResult {
  stopReason: string;
  _meta?: Record<string, unknown>;
}

export interface PermissionOption {
  optionId: string;
  name: string;
  kind: string;
}

export interface PermissionParams {
  sessionId: string;
  _meta?: Record<string, unknown>;
  toolCall?: {
    toolCallId?: string;
    title?: string;
    kind?: string;
    rawInput?: unknown;
  };
  options?: PermissionOption[];
}

export interface AskQuestion {
  id: string;
  question: string;
  type: "text" | "select" | "multiselect" | "boolean" | string;
  options?: string[];
  required?: boolean;
}

export interface AskParams {
  sessionId: string;
  agentId?: string;
  agentName?: string;
  questions: AskQuestion[];
}

export interface Theme {
  name: string;
  label: string;
  dark: boolean;
  tokens: Record<string, string>;
}

export interface WindowPrefs {
  width?: number;
  height?: number;
  x?: number;
  y?: number;
}

export interface Recent {
  path: string;
  name: string;
  openedAt: string;
}

export interface RemoveRecentResult {
  recents: Recent[];
  workspace: string;
}

export type SidebarMode = "sidebar" | "inset" | "floating";
export type LayoutMode = "default" | "compact" | "full";
export type Direction = "ltr" | "rtl";
export type ChatHistoryMode = "detailed" | "compact";

export interface Prefs {
  theme: string;
  themeMode: "auto" | "light" | "dark";
  workspace: string;
  recents: Recent[];
  binaryPath: string;
  autoDownload: boolean;
  sendOnEnter: boolean;
  fontScale: number;
  sidebarCollapsed: boolean;
  sidebarWidth: number;
  sidebarMode: SidebarMode;
  layoutMode: LayoutMode;
  direction: Direction;
  chatHistoryMode: ChatHistoryMode;
  lastSession: string;
  window: WindowPrefs;
}

export interface BinaryStatus {
  found: boolean;
  path?: string;
  version?: string;
  source?: string;
  managed?: boolean;
  offline?: boolean;
  error?: string;
}

export interface SelfUpdateStatus {
  currentVersion: string;
  latestVersion?: string;
  state:
    | "idle"
    | "checking"
    | "available"
    | "downloading"
    | "ready"
    | "unsupported"
    | "error";
  available: boolean;
  supported: boolean;
  desktopAvailable: boolean;
  desktopReady: boolean;
  ready: boolean;
  progress: number;
  error?: string;
  releaseUrl?: string;
  targetPath?: string;
  agentCurrentVersion?: string;
  agentLatestVersion?: string;
  agentAvailable: boolean;
  agentSupported: boolean;
  agentReady: boolean;
  agentTargetPath?: string;
}

export interface ProviderSetupInfo {
  configured: boolean;
  dismissed: boolean;
}

export interface ForeverStatus {
  state: string;
  url?: string;
  error?: string;
  logs: string[];
  configured: boolean;
  provider: string;
}

export interface RecommendedDefaults {
  available: boolean;
  changes: string[];
  skipped: string[];
  error?: string;
}

export interface BootstrapInfo {
  platform: string;
  arch: string;
  version: string;
  home: string;
  prefs: Prefs;
  themes: Theme[];
  binary: BinaryStatus;
  selfUpdate: SelfUpdateStatus;
  defaultWorkspace: string;
  workspace: string;
  logPath: string;
  language: string;
  nativeTitlebar: boolean;
  providerSetup?: ProviderSetupInfo;
}

export interface Attachment {
  id: string;
  name: string;
  mediaType: string;
  size: number;
  path?: string;
  data?: string;
  text?: string;
}

export interface PromptAttachment {
  name: string;
  mediaType: string;
  data?: string;
  text?: string;
  path?: string;
  size?: number;
}

export interface BinaryProgress {
  stage: string;
  percent: number;
  detail?: string;
}

export interface AcpStatus {
  state: "connected" | "exited" | "error" | string;
  message?: string;
  code?: number;
}

export interface PermissionRequest {
  requestId: string;
  params: PermissionParams;
}

export interface AskRequest {
  requestId: string;
  params: AskParams;
}

export interface LanguageOption {
  code: string;
  label: string;
}

export interface ModelOption {
  id: string;
  name?: string;
  reasoningEfforts?: string[];
}

export interface ProviderCatalogEntry {
  name: string;
  configured: boolean;
  kind: string;
  hint: string;
}

export interface ProviderOption {
  name: string;
  driver?: string;
  models: ModelOption[];
}

export interface STTProviderEntry {
  name: string;
  configured: boolean;
  models: string[];
}

export interface STTSettings {
  providers: string[];
  configured: string[];
  provider: string;
  model: string;
  models: string[];
  modelsByProvider: Record<string, string[]>;
  entries: STTProviderEntry[];
  recordCommand: string;
  maxDuration: number;
}

export interface GeneralSettings {
  provider: string;
  model: string;
  reasoningEffort: string;
  language: string;
  languages: LanguageOption[];
  providers: ProviderOption[];
  stt: STTSettings;
}

export interface SessionSettings {
  acpId: string;
  peggId: string;
  title: string;
  cwd: string;
  mode: string;
  provider: string;
  model: string;
}

export interface CompactionSettings {
  enabled: boolean;
  strategies: string[];
  allStrategies: string[];
  threshold: number;
  maxMessages: number;
  maxToolOutputChars: number;
}

export interface ToolPermission {
  name: string;
  mode: string;
  group: string;
}

export interface PermissionsSettings {
  default: string;
  modes: string[];
  tools: ToolPermission[];
  judgeProvider: string;
  judgeModel: string;
  judgeThreshold: number;
  defaults: Record<string, string>;
}

export interface MemoryModelRef {
  provider: string;
  model: string;
}

export interface MemorySettings {
  enabled: boolean;
  observer?: MemoryModelRef;
  relevance?: MemoryModelRef;
  gate: string;
  threshold: number;
  contextBudget: number;
  maxResults: number;
  consolidate: boolean;
  entries: number;
  lastEntry: string;
}

export interface MCPServerSetting {
  name: string;
  type: string;
  command?: string;
  args?: string[];
  url?: string;
  env: number;
  headers: number;
}

export interface SkillSetting {
  name: string;
  description: string;
  source: string;
  path: string;
}

export interface RuleSetting {
  name: string;
  source: string;
  path: string;
  preview: string;
}

export interface PluginSetting {
  name: string;
  path: string;
  enabled: boolean;
  status: string;
}

export interface SystemSettings {
  appVersion: string;
  agentVersion: string;
  platform: string;
  arch: string;
  binaryPath: string;
  binaryVersion: string;
  binarySource: string;
  configPath: string;
  configDir: string;
  projectDir: string;
  logPath: string;
  memoryDir: string;
  skillsDir: string;
  rulesDir: string;
  pluginsDir: string;
}

export interface SettingsSnapshot {
  general: GeneralSettings;
  session: SessionSettings;
  compaction: CompactionSettings;
  permissions: PermissionsSettings;
  memory: MemorySettings;
  system: SystemSettings;
  pluginsEnabled: boolean;
  mcp: MCPServerSetting[];
  skills: SkillSetting[];
  rules: RuleSetting[];
  plugins: PluginSetting[];
}

export interface ConnectStatus {
  state: string;
  pid?: number;
  startedAt?: string;
  error?: string;
  logs: string[];
}

export interface ConnectSettings {
  enabled: boolean;
  token?: string;
  clearToken?: boolean;
  tokenMasked: string;
  hasToken: boolean;
  deviceName: string;
  deviceId: string;
  publicKey: string;
  autoApprove: boolean;
  maxConcurrency: number;
  responseTimeout: number;
  allowedMethods: string[];
  status: ConnectStatus;
}

export interface TeamProvider {
  name: string;
  baseUrl: string;
  apiKeyMasked: string;
}

export interface TeamStatus {
  state: string;
  url?: string;
  error?: string;
  logs: string[];
  providers: TeamProvider[];
}

export interface MCPServerInput {
  name: string;
  type: string;
  command: string;
  args: string[];
  env: Record<string, string>;
  url: string;
  headers: Record<string, string>;
}

export interface HubSkill {
  name: string;
  skillId: string;
  source: string;
  url: string;
  license?: string;
  official: boolean;
}

export interface HubSearchResult {
  items: HubSkill[];
  nextCursor?: number | null;
}

export interface SkillMutationResult {
  name?: string;
  path?: string;
  commands?: SlashCommand[];
}

export type CatalogKind = "skills" | "mcp" | "plugins";

export interface CatalogItem {
  kind: CatalogKind;
  id: string;
  name: string;
  description?: string;
  source: string;
  url: string;
  license?: string;
  official: boolean;
  tags?: string[];
  version?: string;
  transport?: string;
  transports?: string[];
  capabilities?: string[];
  platforms?: string[];
  repository?: string;
  homepage?: string;
  requiredEnv?: string[];
  skillId?: string;
  installedVersion?: string;
  updateAvailable?: boolean;
}

export interface CatalogSearchResult {
  items: CatalogItem[];
  nextCursor?: number | null;
}

export interface CatalogEntry extends CatalogItem {
  configJSON?: string;
  installCommand?: string;
  readmeSource?: string;
  peggRequirement?: string;
  protocolRequirement?: number;
  compatibilityWarnings?: string[];
}

export interface CatalogMutationResult {
  name?: string;
  path?: string;
  restartRequired?: boolean;
  commands?: SlashCommand[];
  warnings?: string[];
  catalogVersion?: string;
  installedVersion?: string;
}

export interface CatalogInstalled {
  skills: string[];
  mcp: string[];
  plugins: string[];
}

export interface PluginSettingField {
  id: string;
  label?: string;
  placeholder?: string;
  value?: string;
  secret?: boolean;
  required?: boolean;
  options?: string[];
}

export interface PluginSettingAction {
  id: string;
  label: string;
  description?: string;
  confirm?: boolean;
  fields?: PluginSettingField[];
}

export interface PluginSettingMetric {
  label: string;
  value: string;
  detail?: string;
  badge?: string;
}

export interface PluginSettingItem {
  id?: string;
  title: string;
  detail?: string;
  badge?: string;
  disabled?: boolean;
  fields?: PluginSettingField[];
  action?: string;
  column?: string;
  meta?: Record<string, string>;
}

export interface PluginSettingSection {
  title: string;
  kind?: string;
  items: PluginSettingItem[];
  note?: string;
}

export interface PluginSettingPage {
  id: string;
  title: string;
  description?: string;
  owner: string;
  layout?: string;
  metrics?: PluginSettingMetric[];
  sections: PluginSettingSection[];
  actions: PluginSettingAction[];
  settings?: PluginSettingField[];
  saveAction?: string;
  footer?: string;
}

export interface PluginSettingResult {
  output?: string;
  page?: PluginSettingPage;
}

export interface ViewSpan {
  text: string;
  style?: string;
}

export interface ViewLine {
  text?: string;
  spans?: ViewSpan[];
}

export interface ViewFragment {
  id?: string;
  title?: string;
  badge?: string;
  style?: string;
  lines?: ViewLine[];
  priority?: number;
}

export interface ViewKeyBinding {
  id: string;
  key: string;
  label: string;
  description?: string;
}

export interface ViewMenuItem {
  id: string;
  title: string;
  detail?: string;
  badge?: string;
  disabled?: boolean;
}

export interface DesktopViewState {
  header?: ViewLine[];
  footer?: ViewLine[];
  statusLeft?: ViewSpan[];
  statusRight?: ViewSpan[];
  replaceStatus?: boolean;
  chatItems?: ViewFragment[];
  emptyItems?: ViewFragment[];
  placeholder?: string;
  menuItems?: ViewMenuItem[];
  keyBindings?: ViewKeyBinding[];
  settingsPages?: PluginSettingPage[];
}

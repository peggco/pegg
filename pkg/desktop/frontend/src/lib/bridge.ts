import * as GoApp from "../../wailsjs/go/main/App";
import { EventsOn, EventsOff } from "../../wailsjs/runtime/runtime";
import type {
  DesktopViewState,
  AcpStatus,
  AskRequest,
  Attachment,
  BinaryProgress,
  BinaryStatus,
  BootstrapInfo,
  ModelListResult,
  PermissionRequest,
  Prefs,
  PromptAttachment,
  PromptResult,
  QueueAttachment,
  QueueItem,
  Recent,
  RemoveRecentResult,
  SessionInfo,
  SessionListResult,
  SettingsSnapshot,
  SlashCommand,
  UsageCardData,
  ProviderCatalogEntry,
  GeneralSettings,
  CompactionSettings,
  PermissionsSettings,
  MemorySettings,
  Theme,
  ConnectSettings,
  ConnectStatus,
  TeamStatus,
  ProviderSetupInfo,
  ForeverStatus,
  RecommendedDefaults,
  MCPServerInput,
  HubSearchResult,
  HubSkill,
  SkillMutationResult,
  SelfUpdateStatus,
  CatalogEntry,
  CatalogInstalled,
  CatalogMutationResult,
  CatalogSearchResult,
  PluginSettingPage,
  PluginSettingResult,
} from "../types";

export interface NewSessionInput {
  cwd: string;
  mode?: string;
  provider?: string;
  model?: string;
  reasoningEffort?: string;
}

export interface LoadSessionInput {
  peggId: string;
  cwd?: string;
  title?: string;
  mode?: string;
  provider?: string;
  model?: string;
}

export interface LoadHistoryInput {
  sessionId: string;
  cwd?: string;
  beforeSeq: number;
  limit: number;
}

export interface HistoryPageResult {
  oldestSeq: number;
  hasMore: boolean;
}

export interface PromptInput {
  sessionId: string;
  text: string;
  attachments?: PromptAttachment[];
}

export interface QueueAddInput {
  sessionId: string;
  text: string;
  attachments?: PromptAttachment[];
}

export interface QueueItemInput {
  sessionId: string;
  id: string;
}

export interface CommandInput {
  sessionId: string;
  name: string;
  args: string;
}

export interface CommandResult {
  output?: string;
  agentId?: string;
  title?: string;
  usage?: UsageCardData;
  copy?: string;
}

export interface QueueResult {
  item?: QueueItem;
  queue?: QueueItem[];
}

export interface QueueRemoveResult {
  item?: {
    id: string;
    text: string;
    attachments?: QueueAttachment[];
  };
  queue?: QueueItem[];
}

export interface ForkResult {
  sessionId: string;
  title?: string;
  parentId?: string;
}

export interface RevertResult {
  removed: number;
  snapshotId?: string;
}

export interface STTResult {
  text: string;
  provider?: string;
  model?: string;
}

const App = GoApp as unknown as {
  Bootstrap(): Promise<BootstrapInfo>;
  Platform(): Promise<string>;
  Log(message: string): Promise<void>;
  Notify(title: string, body: string): Promise<void>;
  SearchFiles(query: string, limit: number): Promise<string[]>;
  SettingsSnapshot(): Promise<SettingsSnapshot>;
  SlashCommands(): Promise<SlashCommand[]>;
  ProviderCatalog(): Promise<ProviderCatalogEntry[]>;
  ProviderDrivers(): Promise<string[]>;
  AddProvider(name: string, apiKey: string, baseURL: string): Promise<void>;
  AddCustomProvider(
    name: string,
    driver: string,
    apiKey: string,
    baseURL: string,
  ): Promise<void>;
  RemoveProvider(name: string): Promise<void>;
  AddSTTProvider(name: string, apiKey: string, baseURL: string): Promise<void>;
  RemoveSTTProvider(name: string): Promise<void>;
  AddMCPServer(input: MCPServerInput): Promise<void>;
  RemoveMCPServer(name: string): Promise<void>;
  SaveGeneralSettings(g: GeneralSettings): Promise<void>;
  SaveLanguage(language: string): Promise<void>;
  SaveCompactionSettings(c: CompactionSettings): Promise<void>;
  SavePermissionSettings(p: PermissionsSettings): Promise<void>;
  SaveMemorySettings(m: MemorySettings): Promise<void>;
  TogglePluginSettings(name: string): Promise<boolean>;
  PluginSettingsPages(): Promise<PluginSettingPage[]>;
  PluginSettingsRefresh(): Promise<PluginSettingPage[]>;
  PluginSettingsAction(
    owner: string,
    pageId: string,
    actionId: string,
    values: Record<string, string>,
  ): Promise<PluginSettingResult>;
  ViewState(): Promise<DesktopViewState>;
  SaveViewSettings(tab: string, values: Record<string, string>): Promise<void>;
  RunViewCommand(id: string): Promise<void>;
  SetReasoningEffort(
    sessionId: string,
    provider: string,
    model: string,
    effort: string,
  ): Promise<SessionInfo>;
  Version(): Promise<string>;
  LogPath(): Promise<string>;
  BinaryStatus(): Promise<BinaryStatus>;
  FindBinary(): Promise<BinaryStatus>;
  SetBinaryPath(path: string): Promise<BinaryStatus>;
  PickBinary(): Promise<string>;
  InstallBinary(): Promise<BinaryStatus>;
  SelfUpdateStatus(): Promise<SelfUpdateStatus>;
  CheckDesktopUpdate(): Promise<SelfUpdateStatus>;
  DownloadDesktopUpdate(): Promise<SelfUpdateStatus>;
  RestartToUpdate(): Promise<void>;
  PickWorkspace(): Promise<string>;
  OpenWorkspace(path: string): Promise<string>;
  SavePrefs(p: Prefs): Promise<Prefs>;
  SetTheme(name: string, mode: string): Promise<Prefs>;
  ApplyWindowTheme(dark: boolean): Promise<void>;
  Themes(): Promise<Theme[]>;
  Recents(): Promise<Recent[]>;
  RemoveRecent(path: string): Promise<RemoveRecentResult>;
  WindowMinimise(): Promise<void>;
  WindowToggleMaximise(): Promise<void>;
  WindowClose(): Promise<void>;
  WindowMaximised(): Promise<boolean>;
  OpenExternal(url: string): Promise<void>;
  RevealPath(path: string): Promise<void>;
  OpenPath(path: string): Promise<void>;
  SaveCopy(path: string, name: string): Promise<string>;
  ReadAttachment(path: string): Promise<Attachment>;
  AttachFiles(): Promise<Attachment[]>;
  NewSession(input: NewSessionInput): Promise<SessionInfo>;
  ResetSession(): Promise<void>;
  LoadSession(input: LoadSessionInput): Promise<SessionInfo>;
  ListSessions(cwd: string, all: boolean): Promise<SessionListResult>;
  LoadSessionsPage(
    cwd: string,
    all: boolean,
    cursor: string,
  ): Promise<SessionListResult>;
  LoadHistory(input: LoadHistoryInput): Promise<HistoryPageResult>;
  SendPrompt(input: PromptInput): Promise<PromptResult>;
  RunCommand(input: CommandInput): Promise<CommandResult>;
  Cancel(sessionId: string): Promise<void>;
  QueueAdd(input: QueueAddInput): Promise<QueueResult>;
  QueueRemove(input: QueueItemInput): Promise<QueueRemoveResult>;
  QueueSendNow(input: QueueItemInput): Promise<QueueResult>;
  SetMode(sessionId: string, mode: string): Promise<SessionInfo>;
  SetModel(
    sessionId: string,
    provider: string,
    model: string,
  ): Promise<SessionInfo>;
  ListModels(provider: string): Promise<ModelListResult>;
  RenameSession(sessionId: string, title: string): Promise<void>;
  DeleteSession(sessionId: string): Promise<void>;
  ForkSession(
    sessionId: string,
    messageId: string,
    userMessageIndex: number,
  ): Promise<ForkResult>;
  RevertSession(
    sessionId: string,
    messageId: string,
    userMessageIndex: number,
  ): Promise<RevertResult>;
  UndoRevertSession(
    sessionId: string,
    snapshotId: string,
  ): Promise<{ restored: boolean }>;
  RecordStart(): Promise<void>;
  RecordStop(): Promise<STTResult>;
  RespondPermission(requestId: string, optionId: string): Promise<void>;
  RespondAsk(requestId: string, answers: Record<string, string>): Promise<void>;
  ConnectSettings(): Promise<ConnectSettings>;
  SaveConnectSettings(settings: ConnectSettings): Promise<ConnectSettings>;
  ConnectStart(): Promise<ConnectStatus>;
  ConnectStop(): Promise<ConnectStatus>;
  ConnectLogout(): Promise<ConnectSettings>;
  ConnectResetDevice(): Promise<ConnectSettings>;
  TeamStatus(): Promise<TeamStatus>;
  TeamConnect(): Promise<TeamStatus>;
  TeamCancel(): Promise<TeamStatus>;
  TeamRefresh(provider: string): Promise<TeamStatus>;
  TeamRemove(provider: string): Promise<TeamStatus>;
  ProviderSetup(): Promise<ProviderSetupInfo>;
  DismissProviderSetup(): Promise<void>;
  PeggStatus(): Promise<ForeverStatus>;
  PeggLogin(): Promise<ForeverStatus>;
  PeggCancel(): Promise<ForeverStatus>;
  PeggLogout(): Promise<ForeverStatus>;
  FetchRecommendedDefaults(): Promise<RecommendedDefaults>;
  ApplyRecommendedDefaults(): Promise<void>;
  SearchHubSkills(query: string, limit: number): Promise<HubSkill[]>;
  SearchHubSkillsFiltered(
    query: string,
    limit: number,
    filter: string,
    cursor: number,
  ): Promise<HubSearchResult>;
  SkillReadme(source: string): Promise<string>;
  InstallHubSkill(
    source: string,
    skillId: string,
    scope: string,
  ): Promise<SkillMutationResult>;
  ReloadSkills(): Promise<SlashCommand[]>;
  SearchCatalog(
    kind: string,
    query: string,
    filter: string,
    limit: number,
    cursor: number,
  ): Promise<CatalogSearchResult>;
  GetCatalogEntry(kind: string, id: string): Promise<CatalogEntry>;
  CatalogReadme(kind: string, id: string): Promise<string>;
  InstallCatalogMCP(
    id: string,
    env: Record<string, string>,
    headers: Record<string, string>,
    scope: string,
  ): Promise<CatalogMutationResult>;
  InstallCatalogPlugin(
    source: string,
    name: string,
  ): Promise<CatalogMutationResult>;
  UpdateCatalogPlugin(
    source: string,
    name: string,
  ): Promise<CatalogMutationResult>;
  CatalogInstalled(): Promise<CatalogInstalled>;
};

export const api = App;

export const hasWails =
  typeof window !== "undefined" && typeof (window as any).go !== "undefined";

type Unsubscribe = () => void;

function on<T>(event: string, cb: (payload: T) => void): Unsubscribe {
  if (!hasWails) return () => undefined;
  return EventsOn(event, (payload: T) => cb(payload));
}

export function onUpdate(
  cb: (sessionId: string, updates: unknown[]) => void,
): Unsubscribe {
  return on<string>("acp:update", (raw) => {
    try {
      const payload = JSON.parse(raw) as {
        sessionId: string;
        updates: unknown[];
      };
      cb(payload.sessionId, payload.updates ?? []);
    } catch {
      /* ignore malformed frame */
    }
  });
}

export function onPermission(
  cb: (req: PermissionRequest) => void,
): Unsubscribe {
  return on<PermissionRequest>("acp:permission", cb);
}

export function onAsk(cb: (req: AskRequest) => void): Unsubscribe {
  return on<AskRequest>("acp:ask", cb);
}

export function onStatus(cb: (status: AcpStatus) => void): Unsubscribe {
  return on<AcpStatus>("acp:status", cb);
}

export function onLoading(
  cb: (payload: { sessionId: string; loading: boolean }) => void,
): Unsubscribe {
  return on("acp:loading", cb);
}

export function onPendingClear(cb: () => void): Unsubscribe {
  return on("acp:pending-clear", cb);
}

export function onSessionsChanged(cb: () => void): Unsubscribe {
  return on("sessions:changed", cb);
}

export function onBinaryProgress(
  cb: (progress: BinaryProgress) => void,
): Unsubscribe {
  return on<BinaryProgress>("binary:progress", cb);
}

export function onDesktopUpdate(
  cb: (status: SelfUpdateStatus) => void,
): Unsubscribe {
  return on<SelfUpdateStatus>("desktop:update", cb);
}

export function onFileDrop(cb: (paths: string[]) => void): Unsubscribe {
  if (!hasWails) return () => undefined;
  return EventsOn(
    "wails:file-drop",
    (_x: number, _y: number, paths: string[]) => {
      if (Array.isArray(paths) && paths.length) cb(paths);
    },
  );
}

export function onConnectStatus(
  cb: (status: ConnectStatus) => void,
): Unsubscribe {
  return on<ConnectStatus>("connect:status", cb);
}

export function onTeamStatus(cb: (status: TeamStatus) => void): Unsubscribe {
  return on<TeamStatus>("team:status", cb);
}

export function onPeggStatus(cb: (status: ForeverStatus) => void): Unsubscribe {
  return on<ForeverStatus>("pegg:status", cb);
}

export function onPeggLog(cb: (line: string) => void): Unsubscribe {
  return on<string>("pegg:log", cb);
}

export function onDesktopView(
  cb: (view: DesktopViewState) => void,
): Unsubscribe {
  return on<DesktopViewState>("desktop:view", cb);
}

export function offAll(events: string[]): void {
  if (!hasWails) return;
  for (const event of events) EventsOff(event);
}

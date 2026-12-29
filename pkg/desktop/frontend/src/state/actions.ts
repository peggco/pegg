import { api } from "../lib/bridge";
import type {
  AcpStatus,
  Attachment,
  AttachmentInfo,
  BinaryProgress,
  CatalogEntry,
  CatalogInstalled,
  CatalogKind,
  CatalogMutationResult,
  CatalogSearchResult,
  ForeverStatus,
  RecommendedDefaults,
  ModelEntry,
  ModelListResult,
  HubSearchResult,
  HubSkill,
  PromptAttachment,
  PromptResult,
  SelfUpdateStatus,
  SessionListItem,
  SessionUpdate,
  SkillMutationResult,
  SlashCommand,
  Theme,
} from "../types";
import { resolveTheme, applyTheme } from "../lib/theme";
import { readStoredLanguage, setLanguage } from "../lib/i18n";
import { clampSidebarWidth } from "../lib/sidebar";
import { parseSlashCommand, type ParsedSlashCommand } from "../lib/slash";
import {
  addAsk,
  addNotice,
  addPermission,
  addUsageCard,
  appendUser,
  applyUpdates,
  attachmentType,
  emptyChat,
  finalizeRestoredTasks,
  pruneChat,
  resolveAsk,
  resolvePermission,
  setAskAnswer,
  settlePendingTools,
  type ChatItem,
  type ChatState,
} from "./chat";
import { store, type UIState } from "./store";

export function errorText(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  try {
    return JSON.stringify(err);
  } catch {
    return "Unknown error";
  }
}

export function applyResolvedTheme(
  themes: Theme[],
  prefs: UIState["prefs"],
): Theme | undefined {
  const theme = resolveTheme(themes, prefs.theme, prefs.themeMode);
  if (!theme) return undefined;
  applyTheme(theme, prefs.fontScale || 1);
  store.set({ theme });
  void api.ApplyWindowTheme(theme.dark).catch(() => undefined);
  return theme;
}

export async function bootstrap(): Promise<void> {
  try {
    const boot = await api.Bootstrap();
    const themes = boot.themes?.length ? boot.themes : [];
    const prefs = boot.prefs;
    const language = setLanguage(boot.language || readStoredLanguage() || "en");
    store.set({
      ready: true,
      boot,
      themes,
      prefs,
      workspace: boot.workspace,
      recents: prefs.recents ?? [],
      binary: boot.binary,
      selfUpdate: boot.selfUpdate,
      providerSetup: boot.providerSetup,
      sidebarCollapsed: prefs.sidebarCollapsed,
      language,
      status: { state: boot.binary.found ? "connecting" : "disconnected" },
    });
    applyResolvedTheme(themes, prefs);
    if (boot.binary.found) {
      await loadSessions();
      await loadModels();
      await loadCommandsCatalog();
    }
    void refreshSelfUpdateStatus();
  } catch (err) {
    store.set({ ready: true, error: errorText(err) });
    store.toast("error", errorText(err));
  }
}

export async function loadSessions(): Promise<void> {
  const { workspace } = store.get();
  if (!workspace.trim()) {
    store.set({
      sessions: [],
      sessionsNextCursor: undefined,
      sessionsLoading: false,
    });
    return;
  }
  store.set({ sessionsLoading: true });
  void api.Log(`loadSessions workspace=${workspace}`).catch(() => undefined);
  try {
    const res = await api.LoadSessionsPage(workspace, false, "");
    // The project may have changed again while this page was in flight; a late
    // answer must not put the previous project's sessions back on screen.
    if (store.get().workspace !== workspace) return;
    store.set({
      sessions: res.sessions ?? [],
      sessionsLoading: false,
      sessionsNextCursor: res.nextCursor,
    });
  } catch (err) {
    store.set({ sessionsLoading: false });
    const text = errorText(err);
    void api.Log(`loadSessions failed: ${text}`).catch(() => undefined);
    if (!/not running|binary/i.test(text))
      store.toast("warn", `Could not load sessions: ${text}`);
  }
}

export async function loadMoreSessions(): Promise<void> {
  const state = store.get();
  const workspace = state.workspace;
  if (
    !workspace.trim() ||
    state.sessionsLoading ||
    !state.sessionsNextCursor
  ) {
    return;
  }
  store.set({ sessionsLoading: true });
  try {
    const res = await api.LoadSessionsPage(
      workspace,
      false,
      state.sessionsNextCursor,
    );
    if (store.get().workspace !== workspace) return;
    store.set((current) => {
      const seen = new Set(current.sessions.map((item) => item.id));
      const extra = (res.sessions ?? []).filter((item) => !seen.has(item.id));
      return {
        sessions: [...current.sessions, ...extra],
        sessionsLoading: false,
        sessionsNextCursor: res.nextCursor,
      };
    });
  } catch (err) {
    store.set({ sessionsLoading: false });
    const text = errorText(err);
    if (!/not running|binary/i.test(text))
      store.toast("warn", `Could not load sessions: ${text}`);
  }
}

export async function loadCommandsCatalog(): Promise<void> {
  try {
    const commands = await api.SlashCommands();
    store.set({ commandsCatalog: commands ?? [] });
  } catch {
    /* the session's server-provided commands remain available */
  }
}

export function setSelfUpdate(status: SelfUpdateStatus): void {
  store.set({ selfUpdate: status });
}

export async function refreshSelfUpdateStatus(): Promise<void> {
  try {
    store.set({ selfUpdate: await api.SelfUpdateStatus() });
  } catch {
    /* self-update is optional */
  }
}

export async function checkDesktopUpdate(): Promise<void> {
  const current = store.get().selfUpdate;
  store.set({ selfUpdate: { ...current, state: "checking", error: "" } });
  try {
    store.set({ selfUpdate: await api.CheckDesktopUpdate() });
  } catch (err) {
    store.set({
      selfUpdate: {
        ...store.get().selfUpdate,
        state: "error",
        error: errorText(err),
      },
    });
    store.toast("error", errorText(err));
  }
}

export async function downloadDesktopUpdate(): Promise<void> {
  const current = store.get().selfUpdate;
  store.set({ selfUpdate: { ...current, state: "downloading", error: "" } });
  try {
    store.set({ selfUpdate: await api.DownloadDesktopUpdate() });
  } catch (err) {
    store.set({
      selfUpdate: {
        ...store.get().selfUpdate,
        state: "error",
        error: errorText(err),
      },
    });
    store.toast("error", errorText(err));
  }
}

export async function restartToUpdate(): Promise<void> {
  try {
    await api.RestartToUpdate();
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function refreshRecents(): Promise<void> {
  try {
    store.set({ recents: (await api.Recents()) ?? [] });
  } catch {
    /* ignore */
  }
}

export async function chooseWorkspace(): Promise<void> {
  try {
    const path = await api.PickWorkspace();
    if (!path) return;
    await setWorkspace(path);
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function setWorkspace(path: string): Promise<void> {
  try {
    const abs = await api.OpenWorkspace(path);
    clearProjectState({ workspace: abs });
    await refreshRecents();
    await loadSessions();
    await loadCommandsCatalog();
    const prefs = await api.SavePrefs({ ...store.get().prefs, workspace: abs });
    store.set({ prefs });
    store.toast("success", `Workspace: ${abs}`);
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

// clearProjectState drops everything that belongs to the project that was open
// before, so switching projects never leaves the previous one's chat, session
// list, or slash commands on screen while the new one loads.
function clearProjectState(patch: { workspace: string }): void {
  store.set({
    workspace: patch.workspace,
    view: "welcome",
    subagentView: null,
    chat: emptyChat(),
    sessions: [],
    sessionsNextCursor: undefined,
    sessionsLoading: false,
    loadingSession: undefined,
    commandsCatalog: [],
  });
}

// removeRecent forgets a local project. Nothing on disk is touched; when the
// removed project is the open one, the backend selects the project of the most
// recent session instead.
export async function removeRecent(path: string): Promise<void> {
  const removedActive = store.get().workspace === path;
  try {
    const res = await api.RemoveRecent(path);
    store.set({ recents: res.recents ?? [] });
    if (!removedActive || store.get().workspace !== path) return;
    clearProjectState({ workspace: res.workspace });
    if (res.workspace) {
      await loadSessions();
      await loadCommandsCatalog();
    }
    store.set({
      prefs: {
        ...store.get().prefs,
        workspace: res.workspace,
        lastSession: res.workspace ? store.get().prefs.lastSession : "",
      },
    });
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function setTheme(
  name: string,
  mode: "auto" | "light" | "dark",
): Promise<void> {
  const state = store.get();
  const prefs = { ...state.prefs, theme: name, themeMode: mode };
  store.set({ prefs });
  applyResolvedTheme(state.themes, prefs);
  try {
    const saved = await api.SetTheme(name, mode);
    store.set({ prefs: saved });
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export function toggleAppearance(): void {
  const dark = store.get().theme?.dark ?? true;
  const target = dark ? "light" : "dark";
  void setTheme(target, target);
}

export async function savePrefs(
  patch: Partial<UIState["prefs"]>,
): Promise<void> {
  const prefs = { ...store.get().prefs, ...patch };
  store.set({ prefs });
  try {
    const saved = await api.SavePrefs(prefs);
    store.set({ prefs: saved });
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export async function installBinary(): Promise<void> {
  store.set({
    installing: true,
    installProgress: { stage: "Starting", percent: 0 },
  });
  try {
    const st = await api.InstallBinary();
    store.set({ binary: st, installing: false, installProgress: undefined });
    if (st.found) {
      store.toast("success", `Pegg ${st.version ?? ""} installed`);
      await loadSessions();
    } else {
      store.toast("error", st.error ?? "Install failed");
    }
  } catch (err) {
    store.set({ installing: false, installProgress: undefined });
    store.toast("error", errorText(err));
  }
}

export async function findBinary(): Promise<void> {
  try {
    const st = await api.FindBinary();
    store.set({ binary: st });
    if (st.found) {
      store.toast("success", `Found Pegg ${st.version ?? ""}`);
      await loadSessions();
    } else {
      store.toast("warn", st.error ?? "Pegg binary not found");
    }
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function chooseBinary(): Promise<void> {
  try {
    const path = await api.PickBinary();
    if (!path) return;
    const st = await api.SetBinaryPath(path);
    store.set({ binary: st });
    store.toast("success", `Using Pegg ${st.version ?? ""}`);
    await loadSessions();
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export function setBinaryProgress(p: BinaryProgress): void {
  store.set({ installProgress: p });
}

export function setServerStatus(status: AcpStatus): void {
  store.set({ status });
  if (status.state === "exited" || status.state === "error") {
    store.setChat((chat) =>
      chat.running
        ? addNotice(
            { ...chat, running: false },
            status.message
              ? `Connection lost: ${status.message}`
              : "Pegg server exited",
            "error",
          )
        : chat,
    );
  }
}

export function startNewChat(): void {
  void api.ResetSession().catch(() => undefined);
  store.set({
    view: "welcome",
    subagentView: null,
    chat: emptyChat(),
    composerFocus: store.get().composerFocus + 1,
  });
}

function sessionListToChat(item: SessionListItem): ChatState {
  return {
    ...emptyChat(),
    acpId: item.id,
    peggId: item.id,
    title: item.title || "Session",
    cwd: item.projectDir,
    mode: (item.mode as ChatState["mode"]) || "auto",
    provider: item.provider,
    model: item.model,
    loading: true,
    historyOldestSeq: 0,
    historyHasMore: false,
    historyLoading: false,
    usage: {
      used: item.usage?.total_tokens ?? 0,
      size: 0,
      cost: item.usage?.cost,
    },
  };
}

export async function openSession(item: SessionListItem): Promise<void> {
  const previous = store.get().chat;
  const keepRevert = previous.peggId === item.id || previous.acpId === item.id;
  store.set({
    view: "chat",
    subagentView: null,
    loadingSession: item.id,
    chat: { ...sessionListToChat(item), ...(keepRevert && previous.revert ? { revert: previous.revert } : {}) },
  });
  try {
    const info = await api.LoadSession({
      peggId: item.id,
      cwd: item.projectDir || store.get().workspace,
      title: item.title,
      mode: item.mode,
      provider: item.provider,
      model: item.model,
    });
    store.setChat((chat) =>
      chat.acpId === info.acpId
        ? {
            ...chat,
            acpId: info.acpId,
            peggId: info.peggId,
            cwd: info.cwd,
            title: info.title || chat.title,
            mode: (info.mode as ChatState["mode"]) || chat.mode,
            provider: info.provider || chat.provider,
            model: info.model || chat.model,
            loading: false,
            historyOldestSeq: info.historyOldestSeq ?? chat.historyOldestSeq,
            historyHasMore: info.historyHasMore ?? chat.historyHasMore,
            queue: info.queue ?? chat.queue,
          }
        : chat,
    );
  } catch (err) {
    store.setChat((chat) =>
      addNotice({ ...chat, loading: false }, errorText(err), "error"),
    );
    store.toast("error", errorText(err));
  } finally {
    store.set({ loadingSession: undefined });
  }
}

export async function renameSession(
  item: SessionListItem,
  title: string,
): Promise<void> {
  const clean = title.trim();
  if (!clean) return;
  try {
    await api.RenameSession(item.id, clean);
    store.set((s) => ({
      sessions: s.sessions.map((x) =>
        x.id === item.id ? { ...x, title: clean } : x,
      ),
    }));
    store.setChat((chat) =>
      chat.peggId === item.id ? { ...chat, title: clean } : chat,
    );
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function deleteSession(item: SessionListItem): Promise<void> {
  try {
    await api.DeleteSession(item.id);
    store.set((s) => ({
      sessions: s.sessions.filter((x) => x.id !== item.id),
    }));
    if (store.get().chat.peggId === item.id) startNewChat();
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export interface MessageRef {
  messageId?: string;
  userMessageIndex?: number;
  text?: string;
}

function hasMessageRef(ref: MessageRef): boolean {
  return Boolean(ref.messageId) || ref.userMessageIndex !== undefined;
}

export async function forkMessage(ref: MessageRef): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId || !hasMessageRef(ref)) return;
  if (chat.running) {
    store.toast("warn", "Wait for Pegg to finish before forking.");
    return;
  }
  try {
    const res = await api.ForkSession(
      chat.acpId,
      ref.messageId ?? "",
      ref.userMessageIndex ?? -1,
    );
    await loadSessions();
    await openSession({
      id: res.sessionId,
      title: res.title || "Forked session",
      projectDir: chat.cwd,
      mode: chat.mode,
      provider: chat.provider,
      model: chat.model,
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
    });
    store.toast("success", "Forked session");
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function revertMessage(ref: MessageRef): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId || !hasMessageRef(ref)) return;
  if (chat.running) {
    store.toast("warn", "Wait for Pegg to finish before reverting.");
    return;
  }
  try {
    const res = await api.RevertSession(
      chat.acpId,
      ref.messageId ?? "",
      ref.userMessageIndex ?? -1,
    );
    const current = store.get().chat;
    store.setChat((c) => ({
      ...c,
      items: c.items.slice(0, Math.max(0, c.items.length - res.removed)),
    }));
    if (current.acpId) {
      const item = store.get().sessions.find((s) => s.id === current.peggId);
      if (item) await openSession(item);
    }
    if (ref.text) {
      window.dispatchEvent(
        new CustomEvent("pegg:composer-text", { detail: ref.text }),
      );
    }
    store.toast(
      "success",
      `Reverted ${res.removed} message${res.removed === 1 ? "" : "s"}`,
    );
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function undoRevert(snapshotId: string | undefined): Promise<void> {
  const chat = store.get().chat;
  if (!chat.peggId || !snapshotId) return;
  if (chat.running) {
    store.toast("warn", "Wait for Pegg to finish before undoing the revert.");
    return;
  }
  try {
    await api.UndoRevertSession(chat.peggId, snapshotId);
    store.setChat((c) => ({ ...c, revert: undefined }));
    const item = store.get().sessions.find((s) => s.id === chat.peggId);
    if (item) await openSession(item);
    else {
      await openSession({
        id: chat.peggId,
        title: chat.title,
        projectDir: chat.cwd ?? store.get().workspace,
        mode: chat.mode,
        provider: chat.provider,
        model: chat.model,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      });
    }
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export interface SendInput {
  text: string;
  displayText?: string;
  attachments?: PromptAttachment[];
}

interface AutoRevertMeta {
  messageId?: string;
  text?: string;
  attachments?: AttachmentInfo[];
  removed?: number;
  snapshotId?: string;
}

function autoRevertMeta(result: PromptResult | undefined): AutoRevertMeta | undefined {
  const value = result?._meta?.["com.pegg/autoRevert"];
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as AutoRevertMeta)
    : undefined;
}

function lastRootUserIndex(items: ChatItem[]): number {
  for (let index = items.length - 1; index >= 0; index -= 1) {
    const item = items[index];
    if (item.kind === "user" && !item.agentId) return index;
  }
  return -1;
}

function autoRevertAttachments(
  sent: PromptAttachment[],
  meta: AutoRevertMeta,
): Attachment[] {
  const stamp = Date.now();
  if (sent.length) {
    return sent.map((att, index) => ({
      id: `auto-revert-${stamp}-${index}`,
      name: att.name || "attachment",
      mediaType: att.mediaType || "application/octet-stream",
      size: att.size ?? 0,
      path: att.path,
      data: att.data,
      text: att.text,
    }));
  }
  return (meta.attachments ?? []).map((att, index) => ({
    id: `auto-revert-${stamp}-${index}`,
    name: att.name || "attachment",
    mediaType: att.mediaType || "application/octet-stream",
    size: att.size ?? 0,
    path: att.path,
  }));
}

async function executeSlashCommand(
  parsed: ParsedSlashCommand,
  chat: ChatState,
): Promise<void> {
  const meta = parsed.command._meta ?? {};
  if (meta["com.pegg/requiresSession"] === true && !chat.acpId) {
    store.toast("warn", "No active session");
    return;
  }
  const allowIdle = meta["com.pegg/allowIdle"] !== false;
  const allowRunning = meta["com.pegg/allowRunning"] !== false;
  if (chat.running && !allowRunning) {
    store.toast("warn", "This command is not available while the agent is running");
    return;
  }
  if (!chat.running && !allowIdle) {
    store.toast("warn", "This command is only available while the agent is running");
    return;
  }
  try {
    const res = await api.RunCommand({
      sessionId: chat.acpId ?? "",
      name: parsed.name,
      args: parsed.args,
    });
    if (res?.usage) {
      const usage = res.usage;
      store.setChat((chat) => addUsageCard(chat, usage));
      return;
    }
    if (res?.copy != null) {
      try {
        await navigator.clipboard.writeText(res.copy);
      } catch {
        store.toast("warn", "Clipboard is unavailable");
        return;
      }
      const output = (res.output ?? "").trim();
      if (output) store.toast("info", output);
      return;
    }
    const output = (res?.output ?? "").trim();
    if (output) store.toast("info", output);
  } catch (err) {
    const message = errorText(err);
    const unavailable =
      /no active session|not available while|only available while/i.test(message);
    store.toast(unavailable ? "warn" : "error", message);
  }
}

export async function sendPrompt(input: SendInput): Promise<void> {
  const state = store.get();
  const text = input.text;
  if (!text.trim() && !input.attachments?.length) return;
  if (!state.workspace) {
    store.toast("warn", "Choose a project folder first");
    return;
  }

  const parsed = parseSlashCommand(text, [
    ...state.chat.commands,
    ...state.commandsCatalog,
  ]);
  if (parsed) {
    await executeSlashCommand(parsed, state.chat);
    return;
  }

  store.set({ view: "chat" });
  let chat = store.get().chat;
  if (chat.running) {
    await enqueuePrompt(input);
    return;
  }

  if (!chat.acpId) {
    store.setChat((c) => ({ ...c, loading: true }));
    try {
      const info = await api.NewSession({
        cwd: state.workspace,
        mode: chat.mode,
        provider: chat.provider,
        model: chat.model,
        reasoningEffort: chat.reasoningEffort,
      });
      chat = {
        ...store.get().chat,
        acpId: info.acpId,
        peggId: info.peggId,
        cwd: info.cwd,
        title: info.title || "New session",
        mode: (info.mode as ChatState["mode"]) || "auto",
        provider: info.provider || store.get().chat.provider,
        model: info.model || store.get().chat.model,
        reasoningEffort:
          info.reasoningEffort || store.get().chat.reasoningEffort,
        permissionMode: info.permissionMode,
        commands: info.commands?.length
          ? info.commands
          : store.get().chat.commands,
        loading: false,
        running: true,
      };
    } catch (err) {
      store.setChat((c) => ({ ...c, loading: false, running: false }));
      store.setChat((c) => addNotice(c, errorText(err), "error"));
      store.toast("error", errorText(err));
      return;
    }
  } else {
    chat = { ...chat, running: true };
  }

  const shownTitle =
    chat.title === "New session" || !chat.title
      ? input.text.trim().slice(0, 64) ||
        input.attachments?.[0]?.name ||
        "New session"
      : chat.title;
  const attachmentInfos = input.attachments?.map((att) => ({
    name: att.name,
    mediaType: att.mediaType,
    type: attachmentType(att.mediaType),
    size: att.size,
    path: att.path,
  }));
  chat = appendUser(
    chat,
    input.text,
    input.displayText ?? input.text,
    attachmentInfos,
  );
  chat = { ...chat, title: shownTitle };
  store.setChat(() => chat);
  const sentAttachments = input.attachments ?? [];
  const sentUser = chat.items[chat.items.length - 1];

  try {
    const result = await api.SendPrompt({
      sessionId: chat.acpId!,
      text,
      attachments: input.attachments,
    });
    const autoRevert = autoRevertMeta(result);
    if (autoRevert) {
      let localText: string | undefined;
      store.setChat((c) => {
        const index = lastRootUserIndex(c.items);
        const localItem = index >= 0 ? c.items[index] : sentUser;
        if (localItem?.kind === "user") localText = localItem.text;
        return {
          ...c,
          items: index >= 0 ? c.items.slice(0, index) : c.items,
          usage: { used: 0, size: 0 },
          plan: [],
          running: false,
        };
      });
      window.dispatchEvent(
        new CustomEvent("pegg:queue-restore", {
          detail: {
            text: localText ?? autoRevert.text,
            attachments: autoRevertAttachments(sentAttachments, autoRevert),
          },
        }),
      );
      void loadSessions();
      return;
    }
    const toolStatus =
      result?.stopReason === "cancelled" ? "cancelled" : "completed";
    store.setChat((c) => ({
      ...settlePendingTools(c, toolStatus),
      running: false,
    }));
    if (result?.stopReason !== "cancelled" && !document.hasFocus()) {
      const lastAssistant = [...store.get().chat.items]
        .reverse()
        .find(
          (item): item is Extract<ChatItem, { kind: "assistant" }> =>
            item.kind === "assistant" && item.text.trim().length > 0,
        );
      const summary =
        lastAssistant?.text.replace(/\s+/g, " ").trim().slice(0, 140) ||
        "Task completed";
      void api.Notify("Pegg finished", summary).catch(() => undefined);
    }
    void loadSessions();
  } catch (err) {
    const message = errorText(err);
    store.setChat((c) =>
      addNotice(
        { ...settlePendingTools(c, "failed"), running: false },
        message,
        "error",
      ),
    );
    store.toast("error", message);
  }
}

async function enqueuePrompt(input: SendInput): Promise<void> {
  let chat = store.get().chat;
  if (!chat.acpId) {
    const state = store.get();
    if (!state.workspace) {
      store.toast("warn", "Choose a project folder first");
      return;
    }
    store.setChat((c) => ({ ...c, loading: true }));
    try {
      const info = await api.NewSession({
        cwd: state.workspace,
        mode: chat.mode,
        provider: chat.provider,
        model: chat.model,
        reasoningEffort: chat.reasoningEffort,
      });
      chat = {
        ...store.get().chat,
        acpId: info.acpId,
        peggId: info.peggId,
        cwd: info.cwd,
        title: info.title || "New session",
        mode: (info.mode as ChatState["mode"]) || "auto",
        provider: info.provider || store.get().chat.provider,
        model: info.model || store.get().chat.model,
        reasoningEffort:
          info.reasoningEffort || store.get().chat.reasoningEffort,
        permissionMode: info.permissionMode,
        commands: info.commands?.length
          ? info.commands
          : store.get().chat.commands,
        queue: info.queue ?? [],
        loading: false,
      };
      store.setChat(() => chat);
    } catch (err) {
      store.setChat((c) => ({ ...c, loading: false }));
      store.setChat((c) => addNotice(c, errorText(err), "error"));
      store.toast("error", errorText(err));
      return;
    }
  }
  try {
    const res = await api.QueueAdd({
      sessionId: chat.acpId!,
      text: input.text,
      attachments: input.attachments,
    });
    store.setChat((c) => ({ ...c, queue: res.queue ?? c.queue }));
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function queueSendNow(id: string): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId) return;
  try {
    const res = await api.QueueSendNow({ sessionId: chat.acpId, id });
    store.setChat((c) => ({ ...c, queue: res.queue ?? c.queue }));
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export async function cancelQueued(id: string): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId) return;
  try {
    const res = await api.QueueRemove({ sessionId: chat.acpId, id });
    store.setChat((c) => ({ ...c, queue: res.queue ?? c.queue }));
    const item = res.item;
    if (!item) return;
    const attachments: Attachment[] = (item.attachments ?? []).map(
      (att, index) => ({
        id: `queue-${Date.now()}-${index}`,
        name: att.name || "attachment",
        mediaType: att.mediaType || "application/octet-stream",
        size: att.size ?? 0,
        path: att.path,
        data: att.data,
        text: att.text,
      }),
    );
    window.dispatchEvent(
      new CustomEvent("pegg:queue-restore", {
        detail: { text: item.text, attachments },
      }),
    );
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export async function cancelPrompt(): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId) return;
  try {
    await api.Cancel(chat.acpId);
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export async function changeMode(mode: ChatState["mode"]): Promise<void> {
  const chat = store.get().chat;
  store.setChat((c) => ({ ...c, mode }));
  if (!chat.acpId) return;
  try {
    const info = await api.SetMode(chat.acpId, mode);
    store.setChat((c) => ({
      ...c,
      mode: (info.mode as ChatState["mode"]) || mode,
    }));
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function changeModel(
  provider: string,
  model: string,
  options: { silent?: boolean } = {},
): Promise<void> {
  store.setChat((c) => ({ ...c, provider, model }));
  const acpId = store.get().chat.acpId;
  if (!acpId) return;
  try {
    await api.SetModel(acpId, provider, model);
    if (!options.silent) store.toast("success", `Model: ${model}`);
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function changeReasoning(effort: string): Promise<void> {
  const chat = store.get().chat;
  store.setChat((c) => ({ ...c, reasoningEffort: effort }));
  if (!chat.acpId) return;
  try {
    const info = await api.SetReasoningEffort(
      chat.acpId,
      chat.provider ?? "",
      chat.model ?? "",
      effort,
    );
    store.setChat((c) => ({
      ...c,
      reasoningEffort: info.reasoningEffort || effort,
    }));
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

let modelsReloadPending = false;

function applyModelList(res: ModelListResult): void {
  const models: ModelEntry[] = res.models ?? [];
  store.set({ models, decisionModels: res.decisionModels ?? [], modelsLoading: false });
  if (!models.length) return;

  const chat = store.get().chat;
  if (chat.running) return;
  const exists = models.some(
    (entry) =>
      entry.provider === chat.provider && entry.model.id === chat.model,
  );
  if (exists) return;

  const pick =
    res.preferred ??
    models.find((entry) => entry.provider === "pegg-forever") ??
    models[0];
  if (!pick) return;
  if (chat.acpId) {
    void changeModel(pick.provider, pick.model.id, { silent: true });
  } else {
    store.setChat((current) => ({
      ...current,
      provider: pick.provider,
      model: pick.model.id,
    }));
  }
}

export async function loadModels(): Promise<void> {
  if (store.get().modelsLoading) {
    modelsReloadPending = true;
    return;
  }
  store.set({ modelsLoading: true });
  try {
    const res = await api.ListModels("");
    applyModelList(res);
    if (!(res.models ?? []).length) {
      const setup = store.get().providerSetup;
      const onboardingActive = setup && !setup.configured && !setup.dismissed;
      if (!onboardingActive) {
        store.toast(
          "warn",
          "No models configured. Add a provider in Pegg settings.",
        );
      }
    }
  } catch (err) {
    store.set({ modelsLoading: false });
    store.toast("warn", errorText(err));
  } finally {
    if (modelsReloadPending) {
      modelsReloadPending = false;
      void loadModels();
    }
  }
}

export async function waitForModels(timeoutMs = 60000): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  store.set({ modelsLoading: true });
  try {
    while (Date.now() < deadline) {
      try {
        const res = await api.ListModels("");
        if ((res.models ?? []).length) {
          applyModelList(res);
          return true;
        }
      } catch {
        // retry until the deadline
      }
      await new Promise((resolve) => setTimeout(resolve, 1000));
    }
    return false;
  } finally {
    store.set({ modelsLoading: false });
  }
}

export async function respondPermission(
  requestId: string,
  optionId: string,
): Promise<void> {
  store.setChat((c) => resolvePermission(c, requestId));
  try {
    await api.RespondPermission(requestId, optionId);
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export async function respondAsk(
  requestId: string,
  answers: Record<string, string>,
): Promise<void> {
  store.setChat((c) => resolveAsk(c, requestId));
  try {
    await api.RespondAsk(requestId, answers);
  } catch (err) {
    store.toast("error", errorText(err));
  }
}

export function answerAsk(
  requestId: string,
  answers: Record<string, string>,
): void {
  store.setChat((c) => setAskAnswer(c, requestId, answers));
}

export async function attachFiles(): Promise<Attachment[]> {
  try {
    return await api.AttachFiles();
  } catch (err) {
    store.toast("error", errorText(err));
    return [];
  }
}

export async function readDropped(paths: string[]): Promise<Attachment[]> {
  const out: Attachment[] = [];
  for (const path of paths) {
    try {
      out.push(await api.ReadAttachment(path));
    } catch (err) {
      store.toast("warn", `${path}: ${errorText(err)}`);
    }
  }
  return out;
}

let recording = false;

export async function toggleRecording(): Promise<void> {
  try {
    if (!recording) {
      await api.RecordStart();
      recording = true;
      store.toast("info", "Listening… press the mic again to stop");
    } else {
      recording = false;
      const res = await api.RecordStop();
      if (res?.text) {
        window.dispatchEvent(
          new CustomEvent("pegg:transcript", { detail: res.text }),
        );
      }
    }
  } catch (err) {
    recording = false;
    store.toast("error", errorText(err));
  }
}

function btwSubagentId(update: SessionUpdate): string {
  if (update.sessionUpdate !== "subagent") return "";
  const meta = update._meta ?? {};
  const agentId =
    typeof meta["com.pegg/agentId"] === "string"
      ? meta["com.pegg/agentId"]
      : "";
  if (!agentId) return "";
  const names = [
    meta["com.pegg/agentName"],
    meta["com.pegg/taskName"],
    update.name,
  ];
  const isBtw = names.some(
    (name) =>
      typeof name === "string" && name.trim().toLowerCase() === "btw",
  );
  return isBtw ? agentId : "";
}

export function handleUpdates(
  sessionId: string,
  updates: SessionUpdate[],
): void {
  const chat = store.get().chat;
  if (!chat.acpId) {
    const commands = updates.filter(
      (update) => update.sessionUpdate === "available_commands_update",
    );
    if (commands.length) store.setChat((c) => applyUpdates(c, commands));
    return;
  }
  if (sessionId !== chat.acpId && sessionId !== chat.peggId) return;
  const historyUpdate = (u: SessionUpdate) =>
    u.sessionUpdate === "agent_message_chunk" ||
    u.sessionUpdate === "user_message_chunk" ||
    u.sessionUpdate === "agent_thought_chunk" ||
    u.sessionUpdate === "tool_call" ||
    u.sessionUpdate === "tool_call_update";
  const isHistory = (u: SessionUpdate) => {
    const meta = u._meta;
    if (
      meta?.["com.pegg/historyPage"] === true ||
      meta?.["com.pegg/historyReplay"] === true ||
      meta?.["com.pegg/historyLoad"] === true
    ) {
      return true;
    }
    if (!chat.loading || !historyUpdate(u)) return false;
    const agentId =
      typeof meta?.["com.pegg/agentId"] === "string"
        ? meta["com.pegg/agentId"]
        : "";
    return !(agentId && chat.subagents[agentId]);
  };
  const history = updates.filter(isHistory);
  const live = updates.filter((u) => !isHistory(u));
  for (const update of live) {
    if (update.sessionUpdate === "notice") {
      const kind =
        update.severity === "error"
          ? "error"
          : update.severity === "warning"
            ? "warn"
            : "info";
      const text =
        [update.title, update.description].filter(Boolean).join(": ") || "Notice";
      const key =
        update.sessionUpdate === "notice" && update.title === "Agent warning"
          ? "agent-retry"
          : undefined;
      store.toast(kind, text, key);
    } else if (update.sessionUpdate === "error") {
      const text = update.error || "Unknown error";
      store.toast("error", text);
    }
  }
  store.setChat((c) => {
    let next = live.length ? applyUpdates(c, live) : c;
    if (history.length) {
      const prependHistory = history.some(
        (u) => u._meta?.["com.pegg/historyPage"] === true,
      );
      const temp = applyUpdates(
        {
          ...c,
          items: [],
          plan: [],
          permissions: [],
          asks: [],
          subagents: { ...c.subagents },
        },
        history,
      );
      const restored = finalizeRestoredTasks(temp.items);
      next = {
        ...next,
        items: prependHistory ? [...restored, ...next.items] : [...next.items, ...restored],
        counter: Math.max(next.counter, temp.counter),
        subagents: { ...temp.subagents, ...next.subagents },
        historyLoading: false,
      };
    }
    if (!history.length && next.stickToBottom) next = pruneChat(next);
    if (
      updates.some(
        (u) =>
          u.sessionUpdate === "agent_message_chunk" ||
          u.sessionUpdate === "user_message_chunk",
      )
    ) {
      next = settlePendingTools(next, "completed");
    }
    if (
      updates.some(
        (u) => u.sessionUpdate === "notice" && u.severity === "error",
      )
    ) {
      next = { ...next, running: false };
    }
    return next;
  });
  for (const update of live) {
    const agentId = btwSubagentId(update);
    if (!agentId) continue;
    const run = store.get().chat.subagents[agentId];
    if (!run || run.autoOpened) continue;
    const canOpen = store.get().subagentView === null;
    store.setChat((c) => {
      const current = c.subagents[agentId];
      if (!current || current.autoOpened) return c;
      return {
        ...c,
        subagents: {
          ...c.subagents,
          [agentId]: { ...current, autoOpened: true },
        },
      };
    });
    if (canOpen) openSubagent(agentId);
  }
  const titleUpdate = live.find(
    (update) => update.sessionUpdate === "session_info_update" && update.title,
  );
  if (titleUpdate?.title) {
    const title = titleUpdate.title;
    const ids = new Set([chat.peggId, chat.acpId].filter(Boolean));
    store.set((state) => ({
      sessions: state.sessions.map((item) =>
        ids.has(item.id) ? { ...item, title } : item,
      ),
    }));
  }
}

const HISTORY_PAGE_SIZE = 200;

let historyTimeout: number | undefined;

function clearHistoryTimeout(): void {
  if (historyTimeout === undefined) return;
  window.clearTimeout(historyTimeout);
  historyTimeout = undefined;
}

export async function loadOlderMessages(): Promise<void> {
  const chat = store.get().chat;
  if (!chat.acpId || !chat.historyHasMore || chat.historyLoading) return;
  const requestId = chat.historyRequestId + 1;
  store.setChat((c) => ({
    ...c,
    historyLoading: true,
    historyRequestId: requestId,
  }));
  clearHistoryTimeout();
  historyTimeout = window.setTimeout(() => {
    historyTimeout = undefined;
    store.setChat((c) =>
      c.historyRequestId === requestId && c.historyLoading
        ? { ...c, historyLoading: false }
        : c,
    );
  }, 4000);
  try {
    const res = await api.LoadHistory({
      sessionId: chat.acpId,
      cwd: chat.cwd,
      beforeSeq: chat.historyOldestSeq,
      limit: HISTORY_PAGE_SIZE,
    });
    store.setChat((c) => {
      if (c.historyRequestId !== requestId) return c;
      const hasMore = Boolean(res.hasMore);
      return {
        ...c,
        historyOldestSeq: res.oldestSeq || c.historyOldestSeq,
        historyHasMore: hasMore,
        historyLoading: hasMore ? c.historyLoading : false,
      };
    });
    if (!res.hasMore) clearHistoryTimeout();
  } catch (err) {
    clearHistoryTimeout();
    store.setChat((c) =>
      c.historyRequestId === requestId ? { ...c, historyLoading: false } : c,
    );
    store.toast("error", errorText(err));
  }
}

export function setStickToBottom(stick: boolean): void {
  store.setChat((c) =>
    c.stickToBottom === stick ? c : { ...c, stickToBottom: stick },
  );
}

export function handlePermission(
  requestId: string,
  params: Parameters<typeof addPermission>[2],
): void {
  store.setChat((c) => addPermission(c, requestId, params));
}

export function handleAsk(
  requestId: string,
  params: Parameters<typeof addAsk>[2],
): void {
  store.setChat((c) => addAsk(c, requestId, params));
}

export function clearPending(): void {
  store.setChat((c) => ({ ...c, permissions: [], asks: [] }));
}

export function handleLoading(payload: {
  sessionId: string;
  loading: boolean;
}): void {
  const chat = store.get().chat;
  if (chat.peggId !== payload.sessionId && chat.acpId !== payload.sessionId)
    return;
  store.setChat((c) => ({ ...c, loading: payload.loading }));
  if (payload.loading) store.set({ loadingSession: payload.sessionId });
  else store.set({ loadingSession: undefined });
}

let sessionsRefreshTimer: number | undefined;

export function handleSessionsChanged(): void {
  if (sessionsRefreshTimer !== undefined)
    window.clearTimeout(sessionsRefreshTimer);
  sessionsRefreshTimer = window.setTimeout(() => {
    sessionsRefreshTimer = undefined;
    void loadSessions();
  }, 400);
}

export function openSubagent(agentId: string): void {
  store.set({ subagentView: agentId });
}

export function closeSubagent(): void {
  store.set({ subagentView: null });
}

export function toggleSettings(open?: boolean): void {
  store.set((s) => ({ settingsOpen: open ?? !s.settingsOpen }));
}

export function openSettings(tab = "general"): void {
  store.set({ settingsOpen: true, settingsTab: tab });
}

export async function refreshProviderSetup(): Promise<void> {
  try {
    store.set({ providerSetup: await api.ProviderSetup() });
  } catch (err) {
    store.toast("warn", errorText(err));
  }
}

export async function peggLogin(): Promise<ForeverStatus> {
  return api.PeggLogin();
}

export async function peggCancel(): Promise<ForeverStatus> {
  return api.PeggCancel();
}

export async function fetchRecommendedDefaults(): Promise<RecommendedDefaults> {
  return api.FetchRecommendedDefaults();
}

export async function applyRecommendedDefaults(): Promise<void> {
  await api.ApplyRecommendedDefaults();
}

export async function peggLogout(): Promise<ForeverStatus> {
  const status = await api.PeggLogout();
  await refreshProviderSetup();
  await loadModels();
  return status;
}

export async function dismissProviderSetup(): Promise<void> {
  await api.DismissProviderSetup();
  store.set((s) => ({
    providerSetup: {
      configured: s.providerSetup?.configured ?? false,
      dismissed: true,
    },
  }));
}

export function toggleCatalog(open?: boolean, tab?: CatalogKind): void {
  store.set((s) => ({
    catalogOpen: open ?? !s.catalogOpen,
    catalogTab: tab ?? s.catalogTab,
  }));
}

export function setCatalogTab(tab: CatalogKind): void {
  store.set({ catalogTab: tab });
}

export async function searchCatalog(
  kind: CatalogKind,
  query: string,
  filter: string,
  limit = 24,
  cursor = 0,
): Promise<CatalogSearchResult> {
  return api.SearchCatalog(kind, query, filter, limit, cursor);
}

export async function fetchCatalogEntry(
  kind: CatalogKind,
  id: string,
): Promise<CatalogEntry> {
  return api.GetCatalogEntry(kind, id);
}

export async function fetchCatalogReadme(
  kind: CatalogKind,
  id: string,
): Promise<string> {
  return api.CatalogReadme(kind, id);
}

export async function fetchCatalogInstalled(): Promise<CatalogInstalled> {
  return api.CatalogInstalled();
}

function applyCatalogMutation(res: CatalogMutationResult, label: string): void {
  applySkillCommands(res.commands);
  store.toast("success", `Installed ${res.name || label}`);
  for (const warning of res.warnings ?? []) {
    store.toast("warn", warning);
  }
  if (res.restartRequired) {
    store.toast("warn", "Restart Pegg Desktop to activate the change");
  }
}

export async function installCatalogMCP(
  id: string,
  env: Record<string, string>,
  headers: Record<string, string>,
  scope: string,
): Promise<CatalogMutationResult> {
  const res = await api.InstallCatalogMCP(id, env, headers, scope);
  applyCatalogMutation(res, id);
  return res;
}

export async function installCatalogPlugin(
  source: string,
  name: string,
): Promise<CatalogMutationResult> {
  const res = await api.InstallCatalogPlugin(source, name);
  applyCatalogMutation(res, name || source);
  return res;
}

export async function updateCatalogPlugin(
  source: string,
  name: string,
): Promise<CatalogMutationResult> {
  const res = await api.UpdateCatalogPlugin(source, name);
  applyCatalogMutation(res, name || source);
  return res;
}

export async function searchHubSkills(
  query: string,
  limit = 20,
): Promise<HubSkill[]> {
  return api.SearchHubSkills(query, limit);
}

export async function searchHubSkillsFiltered(
  query: string,
  limit: number,
  filter: string,
  cursor = 0,
): Promise<HubSearchResult> {
  return api.SearchHubSkillsFiltered(query, limit, filter, cursor);
}

export async function fetchSkillReadme(source: string): Promise<string> {
  return api.SkillReadme(source);
}

function applySkillCommands(commands?: SlashCommand[]): void {
  if (!commands?.length) return;
  store.setChat((chat) => ({ ...chat, commands }));
}

export async function installHubSkill(
  source: string,
  skillId: string,
  scope: string,
): Promise<SkillMutationResult> {
  const res = await api.InstallHubSkill(source, skillId, scope);
  applySkillCommands(res.commands);
  store.toast("success", `Installed ${skillId} (${scope})`);
  return res;
}

export function togglePalette(open?: boolean): void {
  store.set((s) => ({ paletteOpen: open ?? !s.paletteOpen }));
}

export function setSidebarCollapsed(collapsed: boolean): void {
  if (store.get().sidebarCollapsed === collapsed) return;
  store.set({ sidebarCollapsed: collapsed });
  void savePrefs({ sidebarCollapsed: collapsed });
}

export function toggleSidebar(): void {
  setSidebarCollapsed(!store.get().sidebarCollapsed);
}

export function saveSidebarWidth(width: number): void {
  const clamped = clampSidebarWidth(width);
  if (store.get().prefs.sidebarWidth === clamped) return;
  void savePrefs({ sidebarWidth: clamped });
}

export function focusComposer(): void {
  store.set((s) => ({ composerFocus: s.composerFocus + 1 }));
}

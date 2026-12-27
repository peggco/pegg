import { useSyncExternalStore } from 'react';
import type {
  AcpStatus,
  BinaryProgress,
  BinaryStatus,
  BootstrapInfo,
  CatalogKind,
  DesktopViewState,
  ModelEntry,
  Prefs,
  ProviderSetupInfo,
  Recent,
  SelfUpdateStatus,
  SessionListItem,
  Theme,
} from '../types';
import { emptyChat, type ChatState } from './chat';
import { SIDEBAR_DEFAULT_WIDTH } from '../lib/sidebar';

export type ToastKind = 'info' | 'warn' | 'error' | 'success';

export interface Toast {
  id: string;
  kind: ToastKind;
  text: string;
  key?: string;
  duration: number;
  expiresAt: number;
}

const NOTICE_BASE_MS: Record<ToastKind, number> = {
  error: 10_000,
  warn: 6_500,
  info: 4_500,
  success: 3_500,
};

const NOTICE_MAX_MS: Record<ToastKind, number> = {
  error: 16_000,
  warn: 11_000,
  info: 8_000,
  success: 6_000,
};

const NOTICE_PER_CHAR_MS: Record<ToastKind, number> = {
  error: 45,
  warn: 35,
  info: 25,
  success: 20,
};

export const MAX_TOASTS = 4;

// notificationDuration keeps errors readable while bounding how long
// notifications occupy the screen.
export function notificationDuration(kind: ToastKind, text: string): number {
  const clean = text.trim();
  const base = NOTICE_BASE_MS[kind];
  const max = NOTICE_MAX_MS[kind];
  const extra = Math.min(max - base, clean.length * NOTICE_PER_CHAR_MS[kind]);
  return base + extra;
}

export interface UIState {
  ready: boolean;
  boot?: BootstrapInfo;
  themes: Theme[];
  theme?: Theme;
  prefs: Prefs;
  chat: ChatState;
  commandsCatalog: import('../types').SlashCommand[];
  sessions: SessionListItem[];
  sessionsLoading: boolean;
  sessionsNextCursor?: string;
  models: ModelEntry[];
  decisionModels: ModelEntry[];
  modelsLoading: boolean;
  workspace: string;
  recents: Recent[];
  status: AcpStatus;
  binary: BinaryStatus;
  selfUpdate: SelfUpdateStatus;
  providerSetup?: ProviderSetupInfo;
  settingsTab: string;
  installing: boolean;
  installProgress?: BinaryProgress;
  loadingSession?: string;
  toasts: Toast[];
  language: string;
  view: 'welcome' | 'chat';
  desktopView?: DesktopViewState;
  subagentView: string | null;
  sidebarCollapsed: boolean;
  settingsOpen: boolean;
  catalogOpen: boolean;
  catalogTab: CatalogKind;
  paletteOpen: boolean;
  modelsOpen: boolean;
  composerFocus: number;
  error?: string;
}

const initialPrefs: Prefs = {
  theme: 'dark',
  themeMode: 'auto',
  workspace: '',
  recents: [],
  binaryPath: '',
  autoDownload: true,
  sendOnEnter: true,
  fontScale: 1,
  sidebarCollapsed: false,
  sidebarWidth: SIDEBAR_DEFAULT_WIDTH,
  sidebarMode: 'sidebar',
  layoutMode: 'default',
  direction: 'ltr',
  chatHistoryMode: 'compact',
  lastSession: '',
  window: {},
};

export const initialState: UIState = {
  ready: false,
  themes: [],
  prefs: initialPrefs,
  chat: emptyChat(),
  commandsCatalog: [],
  sessions: [],
  sessionsLoading: false,
  sessionsNextCursor: undefined,
  models: [],
  decisionModels: [],
  modelsLoading: false,
  workspace: '',
  recents: [],
  status: { state: 'disconnected' },
  binary: { found: false },
  selfUpdate: { currentVersion: '', state: 'idle', available: false, supported: false, desktopAvailable: false, desktopReady: false, ready: false, progress: 0, agentAvailable: false, agentSupported: false, agentReady: false },
  providerSetup: undefined,
  settingsTab: 'general',
  installing: false,
  toasts: [],
  language: 'en',
  view: 'welcome',
  desktopView: undefined,
  subagentView: null,
  sidebarCollapsed: false,
  settingsOpen: false,
  catalogOpen: false,
  catalogTab: 'skills',
  paletteOpen: false,
  modelsOpen: false,
  composerFocus: 0,
};

class Store {
  private state: UIState = initialState;
  private listeners = new Set<() => void>();
  private toastTimers = new Map<string, number>();

  snapshot = (): UIState => this.state;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  set(patch: Partial<UIState> | ((state: UIState) => Partial<UIState>)): void {
    const next = typeof patch === 'function' ? patch(this.state) : patch;
    this.state = { ...this.state, ...next };
    for (const listener of this.listeners) listener();
  }

  get(): UIState {
    return this.state;
  }

  setChat(updater: (chat: ChatState) => ChatState): void {
    const chat = updater(this.state.chat);
    if (chat === this.state.chat) return;
    this.state = { ...this.state, chat };
    for (const listener of this.listeners) listener();
  }

  toast(kind: Toast['kind'], text: string, key?: string): void {
    const message = text.trim();
    if (!message) return;
    const duration = notificationDuration(kind, message);
    const now = Date.now();
    const existing = this.state.toasts.find((t) =>
      key ? t.key === key : t.kind === kind && t.text === message,
    );
    if (existing) {
      const timer = this.toastTimers.get(existing.id);
      if (timer !== undefined) window.clearTimeout(timer);
      this.toastTimers.delete(existing.id);
      const next: Toast = { ...existing, kind, text: message, key, duration, expiresAt: now + duration };
      this.set((s) => ({ toasts: [...s.toasts.filter((t) => t.id !== existing.id), next] }));
      this.scheduleToast(next.id, duration);
      return;
    }

    const id = `toast-${now}-${Math.random().toString(36).slice(2, 6)}`;
    const next: Toast = { id, kind, text: message, key, duration, expiresAt: now + duration };
    const removed: Toast[] = [];
    this.set((s) => {
      const kept = [...s.toasts, next];
      while (kept.length > MAX_TOASTS) {
        const old = kept.shift();
        if (old) removed.push(old);
      }
      return { toasts: kept };
    });
    for (const old of removed) {
      const timer = this.toastTimers.get(old.id);
      if (timer !== undefined) window.clearTimeout(timer);
      this.toastTimers.delete(old.id);
    }
    this.scheduleToast(next.id, duration);
  }

  dismissToast(id: string): void {
    const timer = this.toastTimers.get(id);
    if (timer !== undefined) window.clearTimeout(timer);
    this.toastTimers.delete(id);
    this.set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }));
  }

  private scheduleToast(id: string, duration: number): void {
    const timer = window.setTimeout(() => {
      this.toastTimers.delete(id);
      this.set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) }));
    }, duration);
    this.toastTimers.set(id, timer);
  }
}

export const store = new Store();

export function useStore<T>(selector: (state: UIState) => T): T {
  return useSyncExternalStore(
    store.subscribe,
    () => selector(store.snapshot()),
    () => selector(initialState),
  );
}

export function useUI(): UIState {
  return useSyncExternalStore(store.subscribe, store.snapshot, () => initialState);
}

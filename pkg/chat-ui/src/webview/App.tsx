import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  filterConversation,
  type ChatItem,
  type ChatState,
  type PendingPermission,
  type PendingQuestion,
  type TaskState,
  type ToolState,
} from '../state';
import type { AttachmentInfo, PlanEntry, RevertState } from '../types';
import { isSlashCommand, parseSlashCommand } from '../commands';
import { filterTodoTools, isTodoTool, planEntriesFromInput } from '../plan';
import {
  createPromptHistory,
  handleHistoryKey,
  promptHistoryEntries,
  rememberPrompt,
  resetPromptHistory,
  type PromptHistory,
} from '../history';
import { renderMarkdown } from './markdown';
import { host } from './host';
import { DiffView } from './DiffView';
import { WriteView } from './WriteView';
import { ActiveWorkControl } from './ActiveWork';
import { QueueStrip } from './QueueStrip';
import { UsageCard } from './UsageCard';
import { useAnchoredScroll } from './useAnchoredScroll';
import {
  mergeNotice,
  noticeDuration,
  type NoticeKind,
  type UiNotice,
} from './notifications';
import {
  activeActivityKey,
  activityCounts,
  buildHistoryRows,
  formatActivityTime,
  type ActivityCounts,
  type ChatHistoryMode,
  type HistoryRow,
} from '../activity';

interface StateMessage {
  type: 'state';
  state: ChatState;
  settings: { sendOnEnter: 'enter' | 'ctrl+enter'; defaultMode: string; historyMode?: ChatHistoryMode };
}

interface TranscriptMessage {
  type: 'transcript';
  text: string;
}

interface FilesMessage {
  type: 'files';
  files: string[];
}

interface RecordingMessage {
  type: 'recording';
  recording: boolean;
}

interface VoiceErrorMessage {
  type: 'voiceError';
  error: string;
}

interface ErrorNoticeMessage {
  type: 'errorNotice';
  error: string;
}

interface ComposerTextMessage {
  type: 'composerText';
  text: string;
}

interface ModelEntry {
  provider: string;
  model: { id: string; name?: string };
}

interface ModelsMessage {
  type: 'models';
  models: ModelEntry[];
}

interface HubSkillEntry {
  name: string;
  skillId: string;
  source: string;
  url?: string;
  license?: string;
  official?: boolean;
}

interface HubSkillsMessage {
  type: 'hubSkills';
  requestId: string;
  items?: HubSkillEntry[];
  error?: string;
}

interface HubSkillInstalledMessage {
  type: 'hubSkillInstalled';
  requestId: string;
  ok: boolean;
  name?: string;
  error?: string;
}

type Incoming =
  | StateMessage
  | TranscriptMessage
  | FilesMessage
  | RecordingMessage
  | VoiceErrorMessage
  | ErrorNoticeMessage
  | ComposerTextMessage
  | ModelsMessage
  | HubSkillsMessage
  | HubSkillInstalledMessage;

interface PopupState {
  kind: 'mention' | 'command';
  anchor: number;
  query: string;
  selected: number;
}

interface Suggestion {
  kind: 'file' | 'command' | 'hub';
  value: string;
  label: string;
  detail: string;
  source?: string;
  skillId?: string;
  official?: boolean;
}

type ComposerPickerState =
  | { kind: 'mode'; anchor: DOMRect }
  | { kind: 'model'; anchor: DOMRect; loading: boolean };

const fallbackCommands = [
  { name: 'init', description: 'Analyze this codebase and create or improve AGENTS.md' },
  { name: 'review', description: 'Review code or changes for bugs and missing tests' },
  { name: 'batch', description: 'Plan and execute a large parallel change' },
  { name: 'rule', description: 'Create or update a project rule' },
];

const emptyState: ChatState = {
  title: 'New session',
  mode: 'auto',
  connected: false,
  running: false,
  items: [],
  plan: [],
  usage: { used: 0, size: 0 },
  commands: [],
  pending: [],
  composerAttachments: [],
  queue: [],
  counter: 0,
  historyOldestSeq: 0,
  historyHasMore: false,
  historyLoading: false,
};

const startSuggestions = [
  ['Explain this codebase', 'Explain the structure of this project and where I should start.'],
  ['Fix the current file', 'Review the active file, find bugs, and fix them.'],
  ['Review my changes', '/review'],
];

export function App() {
  const [state, setState] = useState<ChatState>(emptyState);
  const [settings, setSettings] = useState<StateMessage['settings']>({
    sendOnEnter: 'enter',
    defaultMode: 'auto',
    historyMode: 'compact',
  });
  const [text, setText] = useState('');
  const [files, setFiles] = useState<string[]>([]);
  const [popup, setPopup] = useState<PopupState | null>(null);
  const [recording, setRecording] = useState(false);
  const [notices, setNotices] = useState<UiNotice[]>([]);
  const noticeSeq = useRef(0);
  const notifiedItems = useRef<Set<string>>(new Set());
  const notify = useCallback((kind: NoticeKind, text: string, key?: string) => {
    const message = text.trim();
    if (!message) return;
    const duration = noticeDuration(kind, message);
    const now = Date.now();
    setNotices((current) => {
      const existing = current.find((item) =>
        key ? item.key === key : item.kind === kind && item.text === message,
      );
      const id = existing?.id ?? ++noticeSeq.current;
      return mergeNotice(current, {
        id,
        kind,
        text: message,
        key,
        duration,
        expiresAt: now + duration,
      });
    });
  }, []);
  const dismissNotice = useCallback((id: number) => {
    setNotices((current) => current.filter((item) => item.id !== id));
  }, []);
  const dismissNoticeKey = useCallback((key: string) => {
    setNotices((current) => current.filter((item) => item.key !== key));
  }, []);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const selectedRow = useRef<HTMLButtonElement>(null);
  const sentinel = useRef<HTMLDivElement>(null);
  const textRef = useRef('');
  const [menu, setMenu] = useState<{ item: ChatItem; rect: DOMRect } | null>(null);
  const [agentView, setAgentView] = useState<{ id: string; name?: string } | null>(null);
  const autoOpenedBtw = useRef<Set<string>>(new Set());
  const [models, setModels] = useState<ModelEntry[]>([]);
  const [hubSkills, setHubSkills] = useState<HubSkillEntry[]>([]);
  const [hubLoading, setHubLoading] = useState(false);
  const [hubInstalling, setHubInstalling] = useState<string | null>(null);
  const hubRequest = useRef('');
  const hubInstall = useRef<{ requestId: string; name: string; anchor: number } | null>(null);
  const hubSeq = useRef(0);
  const [composerPicker, setComposerPicker] = useState<ComposerPickerState | null>(null);
  const [showQueueActions, setShowQueueActions] = useState(false);
  const inlinePickers = (window as unknown as { __peggInlinePickers?: boolean }).__peggInlinePickers === true;
  const promptHistory = useRef<PromptHistory>(createPromptHistory());
  const historySession = useRef<string | null>(null);
  const historySeen = useRef(0);
  const historyFirst = useRef('');

  const openMessageMenu = useCallback((item: ChatItem, rect: DOMRect) => {
    setMenu((current) => (current?.item.id === item.id ? null : { item, rect }));
  }, []);

  const openSubagent = useCallback((agentId: string, name?: string) => {
    setAgentView({ id: agentId, name });
    setMenu(null);
  }, []);

  useEffect(() => {
    autoOpenedBtw.current = new Set();
    setAgentView(null);
    setComposerPicker(null);
    setShowQueueActions(false);
  }, [state.acpSessionId, state.peggSessionId]);

  useEffect(() => {
    let target: Extract<ChatItem, { kind: 'subagent' }> | undefined;
    for (const item of state.items) {
      if (item.kind !== 'subagent') continue;
      const name = (item.agentName ?? (item as { name?: string }).name ?? '').toLowerCase();
      if (name !== 'btw') continue;
      if (item.historyReplay === true) continue;
      if (autoOpenedBtw.current.has(item.agentId)) continue;
      autoOpenedBtw.current.add(item.agentId);
      target = item;
    }
    if (target) setAgentView({ id: target.agentId, name: target.agentName ?? 'btw' });
  }, [state.items]);

  useEffect(() => {
    if (state.queue.length === 0) setShowQueueActions(false);
  }, [state.queue.length]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.repeat) return;
      if (
        event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.shiftKey &&
        (event.code === 'KeyQ' || event.key.toLowerCase() === 'q')
      ) {
        if (state.queue.length === 0) return;
        event.preventDefault();
        event.stopPropagation();
        setShowQueueActions((value) => !value);
        return;
      }
      if (event.key === 'Escape' && showQueueActions) {
        event.preventDefault();
        event.stopPropagation();
        setShowQueueActions(false);
        textarea.current?.focus();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [state.queue.length, showQueueActions]);

  const subagentIds = useMemo(() => {
    const ids = new Set<string>();
    for (const item of state.items) {
      if (item.kind === 'subagent') ids.add(item.agentId);
    }
    return ids;
  }, [state.items]);

  const visibleItems = useMemo(
    () => filterTodoTools(filterConversation(state.items, agentView?.id ?? null, subagentIds)),
    [state.items, agentView, subagentIds],
  );

  const activeSubagent = useMemo(() => {
    if (!agentView) return undefined;
    return state.items.find(
      (item): item is Extract<ChatItem, { kind: 'subagent' }> =>
        item.kind === 'subagent' && item.agentId === agentView.id,
    );
  }, [state.items, agentView]);

  const historyMode: ChatHistoryMode = settings.historyMode === 'detailed' ? 'detailed' : 'compact';
  const rows = useMemo(() => buildHistoryRows(visibleItems, historyMode), [visibleItems, historyMode]);
  const scrollItems = useMemo(() => rows.map((row) => ({ id: row.key })), [rows]);
  const runningHistory = agentView ? activeSubagent?.status === 'running' : state.running;
  const activeGroupKey = activeActivityKey(rows, Boolean(runningHistory));
  const [openGroups, setOpenGroups] = useState<Set<string>>(() => new Set());
  const [openRows, setOpenRows] = useState<Set<string>>(() => new Set());
  const groupOpen = (id: string, key: string) => openGroups.has(id) || openGroups.has(key);
  const toggleGroup = (id: string, key: string) =>
    setOpenGroups((current) => {
      const open = current.has(id) || current.has(key);
      const next = new Set(current);
      next.delete(id);
      next.delete(key);
      if (!open) {
        next.add(id);
        next.add(key);
      }
      return next;
    });
  const toggleRow = (id: string) =>
    setOpenRows((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const sessionKey = `${state.acpSessionId ?? ''}:${state.peggSessionId ?? ''}:${agentView?.id ?? ''}`;
  const historyKey = `${state.acpSessionId ?? ''}:${state.peggSessionId ?? ''}`;
  const { scrollerRef, atBottom, onScroll, scrollToBottom, follow } = useAnchoredScroll(
    sessionKey,
    scrollItems,
  );

  useEffect(() => {
    setOpenGroups(new Set());
    setOpenRows(new Set());
  }, [sessionKey]);

  useEffect(() => {
    notifiedItems.current = new Set();
  }, [historyKey]);

  useEffect(() => {
    const session = `${state.acpSessionId ?? ''}:${state.peggSessionId ?? ''}`;
    for (const item of state.items) {
      if (item.kind !== 'notice' && item.kind !== 'error') continue;
      const id = `${session}:${item.id}:${item.createdAt}`;
      if (notifiedItems.current.has(id)) continue;
      notifiedItems.current.add(id);
      const kind: NoticeKind =
        item.kind === 'error'
          ? 'error'
          : item.level === 'error'
            ? 'error'
            : item.level === 'warn'
              ? 'warn'
              : 'info';
      notify(kind, item.text, item.kind === 'notice' && item.level === 'warn' ? 'agent-retry' : undefined);
    }
  }, [state.items, state.acpSessionId, state.peggSessionId, notify]);

  useEffect(() => {
    if (!notices.length) return;
    const next = Math.min(...notices.map((item) => item.expiresAt));
    const delay = Math.max(0, next - Date.now()) + 15;
    const timer = window.setTimeout(() => {
      setNotices((current) => current.filter((item) => item.expiresAt > Date.now()));
    }, delay);
    return () => window.clearTimeout(timer);
  }, [notices]);

  useEffect(() => {
    const entries = promptHistoryEntries(state.items);
    const first = entries[0] ?? '';
    if (historySession.current !== historyKey) {
      historySession.current = historyKey;
      promptHistory.current = createPromptHistory(entries);
      historySeen.current = entries.length;
      historyFirst.current = first;
      return;
    }
    if (entries.length < historySeen.current || first !== historyFirst.current) {
      promptHistory.current = createPromptHistory(entries);
      historySeen.current = entries.length;
      historyFirst.current = first;
      return;
    }
    if (entries.length > historySeen.current) {
      let next = promptHistory.current;
      for (const prompt of entries.slice(historySeen.current)) next = rememberPrompt(next, prompt);
      promptHistory.current = next;
      historySeen.current = entries.length;
      historyFirst.current = first;
    }
  }, [historyKey, state.items]);

  const historyFlags = useRef({ hasMore: false, loading: false, agent: false, cursor: 0 });
  const olderCooldown = useRef(0);
  const lastRequestedSeq = useRef<number | null>(null);
  const wasLoading = useRef(false);

  const requestOlder = useCallback(() => {
    const flags = historyFlags.current;
    if (lastRequestedSeq.current === flags.cursor) return;
    const now = Date.now();
    if (now - olderCooldown.current < 250) return;
    olderCooldown.current = now;
    lastRequestedSeq.current = flags.cursor;
    host.postMessage({ type: 'loadOlderMessages' });
  }, []);

  historyFlags.current = {
    hasMore: state.historyHasMore,
    loading: state.historyLoading,
    agent: Boolean(agentView),
    cursor: state.historyOldestSeq,
  };

  useEffect(() => {
    lastRequestedSeq.current = null;
    olderCooldown.current = 0;
  }, [sessionKey]);

  useEffect(() => {
    if (wasLoading.current && !state.historyLoading) olderCooldown.current = 0;
    wasLoading.current = state.historyLoading;
  }, [state.historyLoading]);

  useEffect(() => {
    const root = scrollerRef.current;
    const target = sentinel.current;
    if (!root || !target || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        const flags = historyFlags.current;
        if (flags.agent || !flags.hasMore || flags.loading) return;
        if (!entries.some((entry) => entry.isIntersecting)) return;
        requestOlder();
      },
      { root, rootMargin: '600px 0px 0px 0px' },
    );
    observer.observe(target);
    return () => observer.disconnect();
  }, [requestOlder, scrollerRef]);

  useEffect(() => {
    if (agentView || !state.historyHasMore || state.historyLoading) return;
    const frame = window.requestAnimationFrame(() => {
      const root = scrollerRef.current;
      const target = sentinel.current;
      if (!root || !target) return;
      const gap = root.getBoundingClientRect().top - target.getBoundingClientRect().bottom;
      if (gap > 600) return;
      requestOlder();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [agentView, state.historyHasMore, state.historyLoading, requestOlder, scrollerRef]);

  const setCaret = useCallback((position: number) => {
    requestAnimationFrame(() => {
      const el = textarea.current;
      if (!el) return;
      el.focus();
      el.setSelectionRange(position, position);
    });
  }, []);

  const insertText = useCallback(
    (value: string, replaceAnchor: number | null = null) => {
      const el = textarea.current;
      const caret = el?.selectionStart ?? textRef.current.length;
      const start = replaceAnchor ?? caret;
      const end = replaceAnchor === null ? (el?.selectionEnd ?? caret) : Math.max(start + 1, caret);
      const current = textRef.current;
      const next = `${current.slice(0, start)}${value}${current.slice(end)}`;
      textRef.current = next;
      setText(next);
      setCaret(start + value.length);
    },
    [setCaret],
  );

  useEffect(() => {
    const onMessage = (event: MessageEvent<Incoming>) => {
      const data = event.data;
      if (data.type === 'state') {
        setState(data.state);
        setSettings(data.settings);
      } else if (data.type === 'transcript') {
        insertText(data.text);
      } else if (data.type === 'files') {
        setFiles(data.files);
      } else if (data.type === 'recording') {
        setRecording(data.recording);
      } else if (data.type === 'voiceError') {
        setRecording(false);
        notify('error', data.error, 'voice');
      } else if (data.type === 'errorNotice') {
        notify('error', data.error);
      } else if (data.type === 'composerText') {
        textRef.current = data.text;
        setText(data.text);
        requestAnimationFrame(() => {
          const el = textarea.current;
          if (!el) return;
          el.focus();
          el.setSelectionRange(data.text.length, data.text.length);
        });
      } else if (data.type === 'models') {
        setModels(data.models);
        setComposerPicker((current) => current?.kind === 'model' ? { ...current, loading: false } : current);
      } else if (data.type === 'hubSkills') {
        if (data.requestId !== hubRequest.current) return;
        setHubSkills(data.items ?? []);
        setHubLoading(false);
      } else if (data.type === 'hubSkillInstalled') {
        const pending = hubInstall.current;
        if (!pending || pending.requestId !== data.requestId) return;
        hubInstall.current = null;
        setHubInstalling(null);
        if (!data.ok) {
          notify('error', data.error ?? 'Could not install skill', 'hub-skill');
          return;
        }
        const name = data.name ?? pending.name;
        const current = textRef.current;
        const el = textarea.current;
        const caret = el?.selectionStart ?? current.length;
        const start = Math.min(pending.anchor, current.length);
        const end = Math.max(start + 1, caret);
        const replacement = `/${name} `;
        const next = `${current.slice(0, start)}${replacement}${current.slice(end)}`;
        textRef.current = next;
        setText(next);
        setPopup(null);
        dismissNoticeKey('hub-skill');
        setCaret(start + replacement.length);
      }
    };
    window.addEventListener('message', onMessage);
    host.postMessage({ type: 'ready' });
    return () => window.removeEventListener('message', onMessage);
  }, [insertText, setCaret, notify, dismissNoticeKey]);

  useEffect(() => {
    if (!menu) return;
    const close = () => setMenu(null);
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      close();
    };
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null;
      if (target?.closest('.message-menu')) return;
      if (target?.closest('.message-body.clickable')) return;
      close();
    };
    window.addEventListener('keydown', onKey, true);
    window.addEventListener('mousedown', onPointerDown, true);
    window.addEventListener('scroll', close, true);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('keydown', onKey, true);
      window.removeEventListener('mousedown', onPointerDown, true);
      window.removeEventListener('scroll', close, true);
      window.removeEventListener('resize', close);
    };
  }, [menu]);

  useLayoutEffect(() => {
    follow();
  }, [state, follow]);

  useEffect(() => {
    if (!textarea.current) return;
    const el = textarea.current;
    el.style.height = 'auto';
    el.style.height = `${Math.min(Math.max(el.scrollHeight, 44), 200)}px`;
  }, [text]);

  const pendingIds = useMemo(() => new Set(state.pending.map((p) => p.id)), [state.pending]);
  const commandList = state.commands.length > 0 ? state.commands : fallbackCommands;
  const localSuggestions = useMemo(() => buildSuggestions(popup, files, commandList), [popup, files, commandList]);
  const hubSuggestions = useMemo<Suggestion[]>(
    () =>
      hubSkills.map((skill) => ({
        kind: 'hub' as const,
        value: skill.name,
        label: `/${skill.name}`,
        detail: skill.source,
        source: skill.source,
        skillId: skill.skillId,
        official: skill.official,
      })),
    [hubSkills],
  );
  const activeSuggestions = useMemo(
    () => (localSuggestions.length > 0 ? localSuggestions : hubSuggestions),
    [localSuggestions, hubSuggestions],
  );

  useEffect(() => {
    selectedRow.current?.scrollIntoView({ block: 'nearest' });
  }, [popup?.selected, activeSuggestions.length]);

  const hubQuery = popup?.kind === 'command' ? popup.query.trim() : '';

  useEffect(() => {
    if (!popup || popup.kind !== 'command' || localSuggestions.length > 0 || hubQuery.length < 2) {
      setHubSkills([]);
      setHubLoading(false);
      return;
    }
    setHubLoading(true);
    const timer = window.setTimeout(() => {
      const requestId = `hub-${++hubSeq.current}`;
      hubRequest.current = requestId;
      host.postMessage({ type: 'searchHubSkills', requestId, query: hubQuery });
    }, 250);
    return () => window.clearTimeout(timer);
  }, [popup?.kind, hubQuery, localSuggestions.length]);

  function send() {
    const value = text.trim();
    if (!value && state.composerAttachments.length === 0) return;
    const parsed = parseSlashCommand(value, state.commands);
    if (parsed) {
      host.postMessage({ type: 'runCommand', name: parsed.name, args: parsed.args });
      setText('');
      textRef.current = '';
      setPopup(null);
      requestAnimationFrame(() => scrollToBottom(true));
      return;
    }
    if (value) promptHistory.current = rememberPrompt(promptHistory.current, value);
    host.postMessage({ type: 'send', text: value });
    setText('');
    textRef.current = '';
    setPopup(null);
    requestAnimationFrame(() => scrollToBottom(true));
  }

  function chooseSuggestion(item: Suggestion) {
    if (!popup) return;
    if (item.kind === 'hub') {
      if (!item.source || !item.skillId) return;
      const requestId = `install-${++hubSeq.current}`;
      hubInstall.current = { requestId, name: item.value, anchor: popup.anchor };
      setHubInstalling(requestId);
      dismissNoticeKey('hub-skill');
      host.postMessage({
        type: 'installHubSkill',
        requestId,
        source: item.source,
        skillId: item.skillId,
      });
      return;
    }
    const el = textarea.current;
    const caret = el?.selectionStart ?? textRef.current.length;
    const current = textRef.current;
    const start = popup.anchor;
    const end = Math.max(start + 1, caret);
    const replacement = `${popup.kind === 'mention' ? '@' : '/'}${item.value} `;
    const next = `${current.slice(0, start)}${replacement}${current.slice(end)}`;
    textRef.current = next;
    setText(next);
    setPopup(null);
    setCaret(start + replacement.length);
  }

  function onKeyDown(event: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (popup && activeSuggestions.length > 0) {
      if (event.key === 'ArrowDown') {
        event.preventDefault();
        setPopup({ ...popup, selected: (popup.selected + 1) % activeSuggestions.length });
        return;
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault();
        setPopup({ ...popup, selected: (popup.selected - 1 + activeSuggestions.length) % activeSuggestions.length });
        return;
      }
      if (event.key === 'Enter' || event.key === 'Tab') {
        event.preventDefault();
        chooseSuggestion(activeSuggestions[popup.selected] ?? activeSuggestions[0]);
        return;
      }
    }
    if (event.key === 'Escape') {
      setPopup(null);
      return;
    }
    if (
      promptHistory.current.index < promptHistory.current.entries.length &&
      ['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(event.key)
    ) {
      promptHistory.current = resetPromptHistory(promptHistory.current);
    }
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      const el = textarea.current;
      const current = textRef.current;
      const outcome = handleHistoryKey(
        {
          history: promptHistory.current,
          value: current,
          selectionCollapsed: !el || el.selectionStart === el.selectionEnd,
          caretAtEnd: !el || el.selectionEnd === current.length,
          popupOpen: Boolean(popup),
        },
        event.key,
      );
      promptHistory.current = outcome.history;
      if (outcome.handled) {
        event.preventDefault();
        if (outcome.text !== current) {
          textRef.current = outcome.text;
          setText(outcome.text);
          el?.setSelectionRange(outcome.text.length, outcome.text.length);
          setCaret(outcome.text.length);
        }
        return;
      }
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      const shouldSend =
        settings.sendOnEnter === 'enter' ? !event.ctrlKey && !event.metaKey : event.ctrlKey || event.metaKey;
      if (shouldSend) {
        event.preventDefault();
        send();
      }
    }
  }

  function onChange(value: string) {
    const previous = textRef.current;
    promptHistory.current = resetPromptHistory(promptHistory.current);
    textRef.current = value;
    setText(value);
    const caret = textarea.current?.selectionStart ?? value.length;
    const inserted = value.length === previous.length + 1 ? firstDifference(previous, value) : -1;
    let next = popup;

    if (next) {
      const marker = next.kind === 'mention' ? '@' : '/';
      const query = value.slice(next.anchor + 1, caret);
      const invalid =
        caret <= next.anchor ||
        next.anchor >= value.length ||
        value[next.anchor] !== marker ||
        /\s/.test(query);
      if (invalid) next = null;
      else if (query !== next.query || next.selected !== 0) next = { ...next, query, selected: 0 };
    }

    if (inserted >= 0) {
      const char = value[inserted];
      if (char === '@' && (inserted === 0 || /\s/.test(value[inserted - 1]))) {
        next = { kind: 'mention', anchor: inserted, query: value.slice(inserted + 1, caret), selected: 0 };
        host.postMessage({ type: 'listFiles' });
      } else if (char === '/' && inserted === 0) {
        next = { kind: 'command', anchor: 0, query: value.slice(1, caret), selected: 0 };
      }
    }
    setPopup(next);
  }

  function onSelect() {
    const current = promptHistory.current;
    if (current.index >= current.entries.length) return;
    const el = textarea.current;
    if (!el) return;
    if (el.selectionStart !== el.selectionEnd || el.selectionEnd !== textRef.current.length) {
      promptHistory.current = resetPromptHistory(current);
    }
  }

  function toggleRecording() {
    dismissNoticeKey('voice');
    if (recording) {
      host.postMessage({ type: 'stopVoice' });
      return;
    }
    setRecording(true);
    host.postMessage({ type: 'startVoice' });
  }

  function onDrop(event: React.DragEvent) {
    event.preventDefault();
    const uriList = event.dataTransfer.getData('text/uri-list');
    const paths = uriList
      .split(/\r?\n/)
      .filter((line) => line.startsWith('file://'))
      .map((line) => decodeURIComponent(new URL(line).pathname));
    if (paths.length > 0) {
      host.postMessage({ type: 'attachPaths', paths });
      return;
    }
    const files = Array.from(event.dataTransfer.files);
    for (const file of files) {
      if (file.type.startsWith('image/')) {
        void fileToBase64(file).then((data) =>
          host.postMessage({
            type: 'addAttachmentData',
            name: file.name,
            mediaType: file.type,
            size: file.size,
            data,
          }),
        );
      } else {
        notify('warn', 'Drop files from the explorer, or use the + button to attach.');
      }
    }
  }

  function onPaste(event: React.ClipboardEvent) {
    const image = Array.from(event.clipboardData.items).find((item) => item.type.startsWith('image/'));
    if (!image) return;
    const file = image.getAsFile();
    if (!file) return;
    event.preventDefault();
    void fileToBase64(file).then((data) =>
      host.postMessage({
        type: 'addAttachmentData',
        name: file.name || 'pasted-image.png',
        mediaType: file.type,
        size: file.size,
        data,
      }),
    );
  }

  const usage = state.usage;
  const cost = usage.cost !== undefined ? ` · $${usage.cost.toFixed(4)}` : '';
  const hideReady = (window as unknown as { __peggHideReady?: boolean }).__peggHideReady === true;
  const tokenText = usage.used > 0 ? `${formatNumber(usage.used)} tokens${cost}` : hideReady ? '' : 'Ready';
  const modelLabel = state.model || state.provider || 'Auto';

  return (
    <div className="app" onDrop={onDrop} onDragOver={(event) => event.preventDefault()}>

      {agentView && (
        <div className="agent-view-bar">
          <button className="agent-back" onClick={() => setAgentView(null)}>
            ← Back
          </button>
          <span className="agent-view-name">{activeSubagent?.agentName || agentView.name || 'Subagent'}</span>
          {activeSubagent?.task && <span className="agent-view-task">{activeSubagent.task}</span>}
          <span className={`agent-view-status status-${activeSubagent?.status ?? 'running'}`}>
            {activeSubagent?.status === 'running' ? 'working…' : activeSubagent?.status === 'error' ? 'failed' : 'done'}
          </span>
        </div>
      )}

      <main className="messages" ref={scrollerRef} onScroll={onScroll}>
        <div ref={sentinel} className="history-sentinel" aria-hidden="true" />
        {!agentView && state.items.length === 0 && !state.running && (
          <div className="empty">
            <div className="empty-title">Ask Pegg about this workspace</div>
            <div className="empty-subtitle">
              Explain code, fix a bug, review changes, or write tests. Type <code>/</code> for skills and{' '}
              <code>@</code> to mention files.
            </div>
            <div className="suggestions">
              {startSuggestions.map(([label, value]) => (
                <button
                  key={label}
                  className="suggestion"
                  onClick={() => {
                    promptHistory.current = resetPromptHistory(promptHistory.current);
                    setText(value);
                  }}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
        )}

        {rows.map((row) => (
          <div key={row.key} className="msg-slot" data-msg-id={row.key}>
            {row.kind === 'activity' ? (
              <ActivityGroup
                group={row}
                open={groupOpen(row.id, row.key)}
                active={row.key === activeGroupKey}
                onToggle={() => toggleGroup(row.id, row.key)}
                openRows={openRows}
                onToggleRow={toggleRow}
              />
            ) : (
              <ItemView
                item={row.item}
                onOpenMenu={openMessageMenu}
                onOpenSubagent={openSubagent}
              />
            )}
          </div>
        ))}

        {agentView && visibleItems.length === 0 && activeSubagent?.status === 'running' && (
          <div className="agent-view-empty">
            <span className="spinner" />
            <span>{activeSubagent.agentName || 'The subagent'} is working…</span>
          </div>
        )}

        {state.pending.map((pending) =>
          pending.kind === 'permission' ? (
            <PermissionCard key={pending.id} pending={pending} />
          ) : (
            <QuestionCard key={pending.id} pending={pending} />
          ),
        )}

        {!agentView && state.running && (
          <div className="working">
            <span className="spinner" />
            <span>Pegg is working…</span>
          </div>
        )}
        <div className="messages-spacer" />
      </main>

      {!atBottom && (
        <button className="scroll-bottom" title="Scroll to bottom" onClick={() => scrollToBottom(true)}>
          <ArrowDownIcon />
        </button>
      )}

      <footer className={`composer-wrap ${agentView ? 'disabled' : ''}`}>
        <div className="composer-tip">
          {agentView
            ? 'Viewing a subagent — go back to continue the conversation.'
            : (
                <>
                  Tip: Type <code>/</code> for skills and <code>@</code> to mention files or folders.
                  {' '}Up recalls a previous prompt when the composer is empty.
                </>
              )}
        </div>

        <RevertPanel
          revert={state.revert}
          running={state.running}
          onUndo={(snapshotId) => host.postMessage({ type: 'undoRevert', snapshotId })}
        />

        <NoticeStack notices={notices} onDismiss={dismissNotice} />

        <QueueStrip
          items={state.queue ?? []}
          showActions={showQueueActions}
          onCloseActions={() => setShowQueueActions(false)}
          onSendNow={(id) => {
            setShowQueueActions(false);
            host.postMessage({ type: 'queueSendNow', id });
          }}
          onCancel={(id) => {
            setShowQueueActions(false);
            host.postMessage({ type: 'queueCancel', id });
          }}
        />

        <div className="composer">
        {popup && (activeSuggestions.length > 0 || hubLoading) && (
          <div className="suggestions-popup" role="listbox">
            {activeSuggestions.map((item, index) => (
              <button
                key={`${item.kind}-${item.value}`}
                ref={index === popup.selected ? selectedRow : undefined}
                className={`suggestion-row ${index === popup.selected ? 'selected' : ''}`}
                role="option"
                aria-selected={index === popup.selected}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => chooseSuggestion(item)}
              >
                {item.kind === 'file' ? <FileBadge path={item.value} /> : <CommandBadge />}
                {item.kind === 'hub' ? <span className="hub-badge">Hub</span> : null}
                <span className="suggestion-name">{item.label}</span>
                <span className="suggestion-detail">
                  {item.kind === 'hub' && hubInstalling ? 'Installing…' : item.detail}
                </span>
              </button>
            ))}
            {hubLoading && activeSuggestions.length === 0 ? (
              <div className="suggestion-row hub-loading">
                <span className="spinner" />
                <span className="suggestion-detail">Searching the hub…</span>
              </div>
            ) : null}
          </div>
        )}

          {state.composerAttachments.length > 0 && (
            <div className="attachments">
              {state.composerAttachments.map((attachment) => (
                <div className="attachment" key={attachment.id} title={attachment.path ?? attachment.name}>
                  <span className="attachment-name">{attachment.name}</span>
                  <button
                    className="attachment-remove"
                    title="Remove"
                    onClick={() => host.postMessage({ type: 'removeAttachment', id: attachment.id })}
                  >
                    ×
                  </button>
                </div>
              ))}
            </div>
          )}
          <textarea
            ref={textarea}
            value={text}
            rows={1}
            placeholder={agentView ? 'Viewing a subagent chat' : 'Ask a question about your code or project'}
            disabled={Boolean(agentView)}
            onChange={(event) => onChange(event.target.value)}
            onKeyDown={onKeyDown}
            onSelect={onSelect}
            onPaste={onPaste}
          />
          <div className="composer-toolbar">
            <div className="left-actions">
              <button className="icon-button" title="Attach files" onClick={() => host.postMessage({ type: 'pickFiles' })}>
                <PlusIcon />
              </button>
              <button
                className="composer-pill"
                onClick={(event) => {
                  if (!inlinePickers) {
                    host.postMessage({ type: 'pickMode' });
                    return;
                  }
                  const anchor = event.currentTarget.getBoundingClientRect();
                  setComposerPicker((current) => current?.kind === 'mode' ? null : { kind: 'mode', anchor });
                }}
                title="Change mode"
              >
                <AgentIcon />
                {modeLabel(state.mode || 'auto')}
              </button>
              <button
                className="composer-pill model-pill"
                onClick={(event) => {
                  const anchor = event.currentTarget.getBoundingClientRect();
                  if (!inlinePickers) {
                    host.postMessage({ type: 'pickModel' });
                    return;
                  }
                  if (composerPicker?.kind === 'model') {
                    setComposerPicker(null);
                    return;
                  }
                  setComposerPicker({ kind: 'model', anchor, loading: models.length === 0 });
                  host.postMessage({ type: 'pickModel' });
                }}
                title="Change model"
              >
                <ModelIcon />
                {modelLabel}
              </button>
              <ActiveWorkControl state={state} onOpenTask={(agentId, name) => openSubagent(agentId, name)} />
            </div>
            <div className="right-actions">
              <button className="icon-button" title="Settings" onClick={() => host.postMessage({ type: 'openSettings' })}>
                <SlidersIcon />
              </button>
              <button
                className={`icon-button ${recording ? 'recording' : ''}`}
                title={recording ? 'Stop recording' : 'Voice input'}
                onClick={toggleRecording}
              >
                <MicIcon />
              </button>
              {state.running ? (
                <>
                  {!agentView && (text.trim().length > 0 || state.composerAttachments.length > 0) && (
                    <button className="send" title="Queue message" onClick={send}>
                      <ArrowUpIcon />
                    </button>
                  )}
                  <button className="send stop" title="Stop" onClick={() => host.postMessage({ type: 'stop' })}>
                    <StopIcon />
                  </button>
                </>
              ) : (
                <button
                  className="send"
                  title="Send"
                  disabled={Boolean(agentView) || (!text.trim() && state.composerAttachments.length === 0)}
                  onClick={send}
                >
                  <ArrowUpIcon />
                </button>
              )}
            </div>
          </div>
        </div>
        <div className="status-line">
          <span>{tokenText}</span>
          {pendingIds.size > 0 && <span className="waiting">Waiting for your input</span>}
        </div>
      </footer>

      {composerPicker && (
        <ComposerPicker
          picker={composerPicker}
          models={models}
          mode={state.mode}
          provider={state.provider}
          model={state.model}
          onClose={() => setComposerPicker(null)}
          onMode={(mode) => {
            host.postMessage({ type: 'setMode', mode });
            setComposerPicker(null);
          }}
          onModel={(entry) => {
            host.postMessage({ type: 'setModel', provider: entry.provider, model: entry.model.id });
            setComposerPicker(null);
          }}
        />
      )}

      {menu && menu.item.kind === 'user' && (
        <MessageMenu
          rect={menu.rect}
          supported={Boolean(state.historySupported)}
          running={state.running}
          onCopy={() => {
            host.postMessage({ type: 'copyText', text: menu.item.kind === 'user' ? menu.item.text : '' });
            setMenu(null);
          }}
          onFork={() => {
            host.postMessage({ type: 'forkMessage', id: menu.item.id });
            setMenu(null);
          }}
          onRevert={() => {
            host.postMessage({ type: 'revertMessage', id: menu.item.id });
            setMenu(null);
          }}
        />
      )}
    </div>
  );
}

function ComposerPicker({
  picker,
  models,
  mode,
  provider,
  model,
  onClose,
  onMode,
  onModel,
}: {
  picker: ComposerPickerState;
  models: ModelEntry[];
  mode: string;
  provider?: string;
  model?: string;
  onClose: () => void;
  onMode: (mode: string) => void;
  onModel: (entry: ModelEntry) => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const selectedItem = useRef<HTMLButtonElement>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(0);

  const modes = [
    { id: 'auto', label: 'Auto', detail: 'Let Pegg decide' },
    { id: 'plan', label: 'Plan', detail: 'Read-only planning' },
    { id: 'build', label: 'Build', detail: 'Execute immediately' },
  ];
  const filtered = useMemo(() => {
    if (picker.kind !== 'model') return [];
    const q = query.trim().toLowerCase();
    if (!q) return models;
    return models.filter((entry) => {
      const hay = `${entry.model.name ?? ''} ${entry.model.id} ${entry.provider}`.toLowerCase();
      return hay.includes(q);
    });
  }, [picker.kind, models, query]);

  useEffect(() => {
    setSelected(picker.kind === 'mode' ? Math.max(0, modes.findIndex((item) => item.id === mode)) : 0);
    if (picker.kind === 'model') input.current?.focus();
    else ref.current?.focus();
  }, [picker.kind]);

  useEffect(() => {
    setSelected(0);
  }, [query]);

  useEffect(() => {
    selectedItem.current?.scrollIntoView({ block: 'nearest' });
  }, [selected, filtered.length]);

  useEffect(() => {
    const onDown = (event: MouseEvent) => {
      const target = event.target as HTMLElement | null;
      if (target?.closest('.composer-picker') || target?.closest('.composer-pill')) return;
      closeRef.current();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        closeRef.current();
      }
    };
    const closeWindow = () => closeRef.current();
    window.addEventListener('mousedown', onDown, true);
    window.addEventListener('keydown', onKey, true);
    window.addEventListener('resize', closeWindow);
    window.addEventListener('blur', closeWindow);
    return () => {
      window.removeEventListener('mousedown', onDown, true);
      window.removeEventListener('keydown', onKey, true);
      window.removeEventListener('resize', closeWindow);
      window.removeEventListener('blur', closeWindow);
    };
  }, []);

  const choose = (index: number) => {
    if (picker.kind === 'mode') {
      const item = modes[index];
      if (item) onMode(item.id);
    } else {
      const entry = filtered[index];
      if (entry) onModel(entry);
    }
  };

  const onKeyDown = (event: React.KeyboardEvent) => {
    const size = picker.kind === 'mode' ? modes.length : filtered.length;
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      setSelected((value) => (size > 0 ? (value + 1) % size : 0));
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      setSelected((value) => (size > 0 ? (value - 1 + size) % size : 0));
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      choose(selected);
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      onClose();
    }
  };

  const width = Math.min(
    picker.kind === 'model' ? Math.max(picker.anchor.width, 300) : Math.max(picker.anchor.width, 184),
    Math.max(160, window.innerWidth - 16),
  );
  const left = Math.min(
    Math.max(8, picker.anchor.left),
    Math.max(8, window.innerWidth - width - 8),
  );
  const style = {
    left,
    bottom: window.innerHeight - picker.anchor.top + 6,
    width,
  };

  return (
    <div ref={ref} className="composer-picker" style={style} tabIndex={-1} onKeyDown={onKeyDown}>
      {picker.kind === 'model' && (
        <input
          ref={input}
          className="composer-picker-search"
          placeholder="Search models…"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />
      )}
      <div className="composer-picker-title">{picker.kind === 'mode' ? 'Pegg mode' : 'Pegg model'}</div>
      <div className="composer-picker-list">
        {picker.kind === 'mode' &&
          modes.map((item, index) => (
            <button
              key={item.id}
              ref={index === selected ? selectedItem : undefined}
              type="button"
              className={`composer-picker-item ${index === selected ? 'selected' : ''}`}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => choose(index)}
            >
              <span className="composer-picker-label">{item.label}</span>
              <span className="composer-picker-detail">{item.detail}</span>
              {item.id === mode && <span className="composer-picker-check">✓</span>}
            </button>
          ))}
        {picker.kind === 'model' && (
          <>
            {picker.loading && filtered.length === 0 && (
              <div className="composer-picker-empty">Loading models…</div>
            )}
            {!picker.loading && filtered.length === 0 && (
              <div className="composer-picker-empty">No models configured.</div>
            )}
            {filtered.map((entry, index) => {
              const isCurrent = entry.provider === provider && entry.model.id === model;
              return (
                <button
                  key={`${entry.provider}-${entry.model.id}`}
                  ref={index === selected ? selectedItem : undefined}
                  type="button"
                  className={`composer-picker-item ${index === selected ? 'selected' : ''}`}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => choose(index)}
                >
                  <span className="composer-picker-label">{entry.model.name || entry.model.id}</span>
                  <span className="composer-picker-detail">{entry.provider}</span>
                  {isCurrent && <span className="composer-picker-check">✓</span>}
                </button>
              );
            })}
          </>
        )}
      </div>
    </div>
  );
}

function MessageMenu({
  rect,
  supported,
  running,
  onCopy,
  onFork,
  onRevert,
}: {
  rect: DOMRect;
  supported: boolean;
  running: boolean;
  onCopy: () => void;
  onFork: () => void;
  onRevert: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState<{ top: number; left: number } | null>(null);

  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const menuRect = element.getBoundingClientRect();
    const gap = 6;
    const margin = 8;
    const below = rect.bottom + gap;
    const above = rect.top - menuRect.height - gap;
    const fitsBelow = below + menuRect.height <= window.innerHeight - margin;
    const top = fitsBelow || above < margin ? below : above;
    const maxLeft = Math.max(margin, window.innerWidth - menuRect.width - margin);
    const left = Math.min(Math.max(margin, rect.left), maxLeft);
    setPosition({ top, left });
  }, [rect, supported, running]);

  return (
    <div
      ref={ref}
      className="message-menu"
      role="menu"
      aria-label="Message actions"
      style={{ ...position, visibility: position ? 'visible' : 'hidden' }}
    >
      <button type="button" className="message-menu-item" role="menuitem" onClick={onCopy}>
        <CopyIcon />
        <span className="message-menu-text">
          <span className="message-menu-label">Copy</span>
          <span className="message-menu-detail">Copy the message text</span>
        </span>
      </button>
      <div className="message-menu-separator" role="separator" />
      <button
        type="button"
        className="message-menu-item"
        role="menuitem"
        disabled={running || !supported}
        onClick={onFork}
      >
        <ForkIcon />
        <span className="message-menu-text">
          <span className="message-menu-label">Fork from here</span>
          <span className="message-menu-detail">
            {running
              ? 'Wait for Pegg to finish'
              : supported
                ? 'New session with the messages before this one'
                : ''}
          </span>
        </span>
      </button>
      <button
        type="button"
        className="message-menu-item danger"
        role="menuitem"
        disabled={running || !supported}
        onClick={onRevert}
      >
        <RevertIcon />
        <span className="message-menu-text">
          <span className="message-menu-label">Revert to here</span>
          <span className="message-menu-detail">
            {running
              ? 'Wait for Pegg to finish'
              : supported
                ? 'Removes this message and everything after'
                : ''}
          </span>
        </span>
      </button>
    </div>
  );
}

function CopyIcon() {
  return (
    <svg {...iconProps}>
      <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
      <path d="M10.5 3.5H4A1.5 1.5 0 0 0 2.5 5v6.5" />
    </svg>
  );
}

function ForkIcon() {
  return (
    <svg {...iconProps}>
      <circle cx="4.5" cy="4" r="1.5" />
      <circle cx="4.5" cy="12" r="1.5" />
      <circle cx="11.5" cy="8" r="1.5" />
      <path d="M4.5 5.5v5M6 8h4" />
    </svg>
  );
}

function RevertIcon() {
  return (
    <svg {...iconProps}>
      <path d="M3 7.5h7a3 3 0 0 1 0 6H6" />
      <path d="M5.5 5 3 7.5 5.5 10" />
    </svg>
  );
}

function NoticeStack({
  notices,
  onDismiss,
}: {
  notices: UiNotice[];
  onDismiss: (id: number) => void;
}) {
  if (!notices.length) return null;
  return (
    <div className="notice-stack" aria-label="Notifications">
      {notices.map((notice) => (
        <div
          key={notice.id}
          className={`notice-toast ${notice.kind}`}
          role={notice.kind === 'error' ? 'alert' : 'status'}
          style={{ '--toast-duration': `${notice.duration}ms` } as React.CSSProperties}
        >
          <span className="notice-toast-icon" aria-hidden="true">
            <NoticeIcon kind={notice.kind} />
          </span>
          <span className="notice-toast-text">{notice.text}</span>
          <button
            type="button"
            className="notice-toast-close"
            aria-label="Dismiss"
            onClick={() => onDismiss(notice.id)}
          >
            ×
          </button>
          <span className="notice-toast-progress" aria-hidden="true" />
        </div>
      ))}
    </div>
  );
}

function NoticeIcon({ kind }: { kind: NoticeKind }) {
  if (kind === 'success') {
    return (
      <svg {...iconProps} width={13} height={13}>
        <circle cx="8" cy="8" r="5.5" />
        <path d="m5.5 8 1.7 1.7L10.6 6" />
      </svg>
    );
  }
  if (kind === 'error') {
    return (
      <svg {...iconProps} width={13} height={13}>
        <circle cx="8" cy="8" r="5.5" />
        <path d="m6 6 4 4M10 6l-4 4" />
      </svg>
    );
  }
  if (kind === 'warn') {
    return (
      <svg {...iconProps} width={13} height={13}>
        <path d="M8 2.7 13.2 12H2.8L8 2.7Z" />
        <path d="M8 6.3v2.8M8 10.8v.1" />
      </svg>
    );
  }
  return (
    <svg {...iconProps} width={13} height={13}>
      <circle cx="8" cy="8" r="5.5" />
      <path d="M8 7.3v3.2M8 5.3v.1" />
    </svg>
  );
}

function RevertPanel({
  revert,
  running,
  onUndo,
}: {
  revert?: RevertState;
  running?: boolean;
  onUndo: (snapshotId: string) => void;
}) {
  if (!revert) return null;
  const files = revert.files ?? [];
  if (!files.length) return null;
  const revertedFiles = files.filter(
    (file) => !file.status || file.status === 'restored' || file.status === 'deleted',
  );
  if (!revertedFiles.length) return null;
  const totalAdd = revertedFiles.reduce((sum, file) => sum + (file.additions ?? 0), 0);
  const totalDel = revertedFiles.reduce((sum, file) => sum + (file.deletions ?? 0), 0);
  return (
    <section className="revert-panel" aria-label="Reverted changes">
      <div className="revert-head">
        <span className="revert-title">Reverted changes</span>
        <span className="revert-total">
          {totalAdd > 0 ? <span className="diff-add">+{totalAdd}</span> : null}
          {totalDel > 0 ? <span className="diff-del">-{totalDel}</span> : null}
        </span>
        <button
          type="button"
          className="revert-undo"
          disabled={Boolean(running) || !revert.revertId}
          title="Restore the reverted messages and file changes"
          onClick={() => {
            if (revert.revertId) onUndo(revert.revertId);
          }}
        >
          Undo revert
        </button>
      </div>
      <div className="revert-files">
        {revertedFiles.map((file, index) => {
          const additions = file.additions ?? 0;
          const deletions = file.deletions ?? 0;
          return (
            <div className="revert-file" key={`${file.path}-${index}`} title={file.path}>
              <span className="revert-path">{file.path}</span>
              <span className="revert-file-stats">
                {additions > 0 ? <span className="diff-add">+{additions}</span> : null}
                {deletions > 0 ? <span className="diff-del">-{deletions}</span> : null}
              </span>
            </div>
          );
        })}
      </div>
    </section>
  );
}

function activitySummary(counts: ActivityCounts): string {
  const plural = (count: number, one: string, many: string, template: string) =>
    template.replace('{count}', String(count)).replace('{unit}', count === 1 ? one : many);
  const parts: string[] = [];
  if (counts.commands) parts.push(plural(counts.commands, 'command', 'commands', 'Ran {count} {unit}'));
  if (counts.reads) parts.push(plural(counts.reads, 'file', 'files', 'read {count} {unit}'));
  if (counts.edits) parts.push(plural(counts.edits, 'file', 'files', 'edited {count} {unit}'));
  if (counts.searches) parts.push(plural(counts.searches, 'search', 'searches', 'ran {count} {unit}'));
  if (counts.fetches) parts.push(plural(counts.fetches, 'page', 'pages', 'fetched {count} {unit}'));
  if (!parts.length) {
    return counts.thoughts
      ? `${counts.thoughts} ${counts.thoughts === 1 ? 'thought' : 'thoughts'}`
      : 'Thought';
  }
  return parts.join(' · ');
}

function currentLocale(): string {
  return typeof navigator !== 'undefined' && navigator.language ? navigator.language : 'en-US';
}

function ActivityGroup({
  group,
  open,
  active,
  onToggle,
  openRows,
  onToggleRow,
}: {
  group: Extract<HistoryRow, { kind: 'activity' }>;
  open: boolean;
  active?: boolean;
  onToggle: () => void;
  openRows: Set<string>;
  onToggleRow: (id: string) => void;
}) {
  const locale = currentLocale();
  const counts = activityCounts(group.items);
  return (
    <div className={`activity${open ? ' open' : ''}${active ? ' is-active' : ''}`}>
      <button type="button" className="activity-head" onClick={onToggle} aria-expanded={open}>
        <span className="activity-head-icon">
          <WrenchIcon />
        </span>
        <span className="activity-text">
          <span className="activity-summary">{activitySummary(counts)}</span>
          <span className="activity-time">{formatActivityTime(group.createdAt, locale)}</span>
        </span>
        <ChevronRightIcon className="activity-chevron" />
      </button>
      {open ? (
        <div className="activity-rows">
          {group.items.map((item) =>
            item.kind === 'reasoning' ? (
              <ActivityReasoning
                key={item.id}
                item={item}
                open={openRows.has(item.id)}
                onToggle={() => onToggleRow(item.id)}
                locale={locale}
              />
            ) : item.kind === 'tool' ? (
              <ActivityTool
                key={item.id}
                item={item}
                open={openRows.has(item.id)}
                onToggle={() => onToggleRow(item.id)}
                locale={locale}
              />
            ) : null,
          )}
        </div>
      ) : null}
    </div>
  );
}

function ActivityReasoning({
  item,
  open,
  onToggle,
  locale,
}: {
  item: Extract<ChatItem, { kind: 'reasoning' }>;
  open: boolean;
  onToggle: () => void;
  locale: string;
}) {
  return (
    <>
      <button type="button" className="activity-row reasoning" onClick={onToggle} aria-expanded={open}>
        <span className="activity-row-icon">
          <BrainIcon />
        </span>
        <span className="activity-row-text">{item.text}</span>
        <span className="activity-row-time">{formatActivityTime(item.createdAt, locale)}</span>
        <ChevronRightIcon className={`activity-row-chevron${open ? ' open' : ''}`} />
      </button>
      {open ? <div className="activity-detail-reasoning">{item.text}</div> : null}
    </>
  );
}

function ActivityTool({
  item,
  open,
  onToggle,
  locale,
}: {
  item: Extract<ChatItem, { kind: 'tool' }>;
  open: boolean;
  onToggle: () => void;
  locale: string;
}) {
  const tool = item.tool;
  const label =
    (tool.name ?? '').toLowerCase() === 'bash' ||
    tool.kind === 'execute' ||
    /^bash\b/i.test(tool.title)
      ? bashCommand(tool)
      : tool.title || tool.name || 'Tool';
  return (
    <>
      <button type="button" className="activity-row" onClick={onToggle} aria-expanded={open}>
        <span className="activity-row-icon">
          <WrenchIcon />
        </span>
        <span className="activity-row-text" title={label}>
          {label}
        </span>
        <span className="activity-row-time">{formatActivityTime(item.createdAt, locale)}</span>
        <ChevronRightIcon className={`activity-row-chevron${open ? ' open' : ''}`} />
      </button>
      {open ? (
        <div className="activity-detail">
          <ToolCard tool={tool} />
        </div>
      ) : null}
    </>
  );
}

function ItemView({
  item,
  onOpenMenu,
  onOpenSubagent,
}: {
  item: ChatItem;
  onOpenMenu?: (item: ChatItem, rect: DOMRect) => void;
  onOpenSubagent?: (agentId: string, name?: string) => void;
}) {
  if (item.kind === 'user') {
    const owned = Boolean(item.agentId);
    const attachments = item.attachments ?? [];
    const open = (element: HTMLElement) => {
      if (owned) return;
      const selection = window.getSelection();
      if (selection && selection.toString().trim()) return;
      onOpenMenu?.(item, element.getBoundingClientRect());
    };
    return (
      <article className={`message user${owned ? ' subagent-prompt' : ''}`}>
        <div className="message-role">{owned ? 'Task' : 'You'}</div>
        {item.text || !attachments.length ? (
          <div
            className={`message-body plain${owned ? '' : ' clickable'}`}
            role="button"
            tabIndex={0}
            aria-haspopup={owned ? undefined : 'menu'}
            title={owned ? undefined : 'Message actions'}
            onClick={(event) => open(event.currentTarget)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' && event.key !== ' ') return;
              event.preventDefault();
              open(event.currentTarget);
            }}
          >
            {item.text}
            <span className="message-menu-hint" aria-hidden="true">
              ⋯
            </span>
          </div>
        ) : null}
        {attachments.length ? (
          <div
            className={`message-attachments${!item.text && !owned ? ' clickable' : ''}`}
            role={!item.text && !owned ? 'button' : undefined}
            tabIndex={!item.text && !owned ? 0 : undefined}
            onClick={!item.text && !owned ? (event) => open(event.currentTarget) : undefined}
            onKeyDown={
              !item.text && !owned
                ? (event) => {
                    if (event.key !== 'Enter' && event.key !== ' ') return;
                    event.preventDefault();
                    open(event.currentTarget);
                  }
                : undefined
            }
          >
            {attachments.map((attachment, index) => (
              <span
                className="message-attachment"
                key={`${attachment.name}-${index}`}
                title={attachment.path ?? attachment.name}
              >
                <span className="message-attachment-icon" aria-hidden="true">
                  {attachmentIcon(attachment)}
                </span>
                <span className="message-attachment-name">{attachment.name}</span>
              </span>
            ))}
          </div>
        ) : null}
      </article>
    );
  }
  if (item.kind === 'assistant') {
    return (
      <article className="message assistant">
        <div className="message-role">{item.agentName && item.agentName !== 'orchestrator' ? item.agentName : 'Pegg'}</div>
        <AssistantBody text={item.text} />
      </article>
    );
  }
  if (item.kind === 'reasoning') {
    return (
      <details className="reasoning">
        <summary>{item.agentName && item.agentName !== 'orchestrator' ? `${item.agentName} reasoning` : 'Reasoning'}</summary>
        <div className="reasoning-body">{item.text}</div>
      </details>
    );
  }
  if (item.kind === 'subagent') {
    if (item.linkedTaskId) return null;
    return <SubagentCard item={item} onOpen={() => onOpenSubagent?.(item.agentId, item.agentName)} />;
  }
  if (item.kind === 'tool') {
    if (item.tool.task) {
      const task = item.tool.task;
      return (
        <TaskCard
          tool={item.tool}
          onOpen={task.agentId ? () => onOpenSubagent?.(task.agentId as string, task.name) : undefined}
        />
      );
    }
    if (isTodoTool(item.tool)) return <ToolPlanCard tool={item.tool} />;
    return <ToolCard tool={item.tool} />;
  }
  if (item.kind === 'usage') return <UsageCard usage={item.usage} />;
  if (item.kind === 'error') return <div className="notice error">{item.text}</div>;
  return <div className={`notice ${item.level}`}>{item.text}</div>;
}

function AssistantBody({ text }: { text: string }) {
  const html = useMemo(() => renderMarkdown(text), [text]);
  return <div className="message-body markdown" dangerouslySetInnerHTML={{ __html: html }} onClick={handleMarkdownClick} />;
}

function SubagentCard({
  item,
  onOpen,
}: {
  item: Extract<ChatItem, { kind: 'subagent' }>;
  onOpen: () => void;
}) {
  const running = item.status === 'running';
  const label = item.agentName || 'Subagent';
  return (
    <div className={`subagent-card status-${item.status}`}>
      <button className="subagent-head" onClick={onOpen} title="Open this subagent chat">
        <span className={`subagent-dot status-${item.status}`} />
        <span className="subagent-name">{label}</span>
        <span className="subagent-status">
          {running ? 'working…' : item.status === 'error' ? 'failed' : 'done'}
        </span>
        <span className="subagent-open">open chat</span>
      </button>
      {item.task && <div className="subagent-task">{item.task}</div>}
      {item.error && <div className="subagent-error">{stripAnsi(item.error)}</div>}
    </div>
  );
}

function useClampOverflow(expanded: boolean, text: string) {
  const ref = useRef<HTMLDivElement>(null);
  const [overflow, setOverflow] = useState(false);
  useLayoutEffect(() => {
    if (expanded) return;
    const element = ref.current;
    if (!element) return;
    const measure = () => setOverflow(element.scrollHeight > element.clientHeight + 1);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [expanded, text]);
  return { ref, overflow };
}

const TASK_PROMPT_LINES = 4;
const TASK_OUTPUT_LINES = 7;
const TASK_EXPANDED_LINES = 60;

function TaskCard({ tool, onOpen }: { tool: ToolState; onOpen?: () => void }) {
  const task = tool.task;
  const [expanded, setExpanded] = useState(false);
  const prompt = task?.prompt ?? '';
  const promptClamp = useClampOverflow(expanded, prompt);
  if (!task) return null;
  const running = task.status === 'running';
  const output = stripAnsi(task.output ?? '');
  const error = stripAnsi(task.error ?? tool.error ?? '');
  const outputTruncated = output.split('\n').length > TASK_OUTPUT_LINES;
  const errorTruncated = error.split('\n').length > TASK_OUTPUT_LINES;
  const showsOutput = !running && task.status !== 'error' && task.status !== 'background' && task.status !== 'unknown';
  const bodyTruncated = task.status === 'error' ? errorTruncated : showsOutput && outputTruncated;
  const canExpand = promptClamp.overflow || bodyTruncated;
  const visibleOutput = cappedLines(output, expanded ? TASK_EXPANDED_LINES : TASK_OUTPUT_LINES, expanded);
  const visibleError = cappedLines(error, expanded ? TASK_EXPANDED_LINES : TASK_OUTPUT_LINES, expanded);
  return (
    <article className={`task-card status-${task.status}${expanded ? ' expanded' : ''}`}>
      <div className="task-head">
        <span className="task-badge">TASK</span>
        <span className="task-name">{task.name}</span>
        {task.type ? <span className="task-type">· {task.type}</span> : null}
        {task.background ? <span className="task-bg">background</span> : null}
        <span className="task-spacer" />
        <span className={`task-dot status-${task.status}`} />
        <span className="task-status">{taskStatusText(task)}</span>
      </div>
      {task.prompt ? (
        <div
          ref={promptClamp.ref}
          className="task-prompt"
          style={expanded ? undefined : { WebkitLineClamp: TASK_PROMPT_LINES }}
        >
          {task.prompt}
        </div>
      ) : null}
      {!expanded && promptClamp.overflow ? (
        <button className="task-more" onClick={() => setExpanded(true)} title="Expand">
          …
        </button>
      ) : null}
      <div className="task-sep" />
      <div className="task-body">
        {running ? (
          <div className="task-activity">
            <span className="spinner" />
            <span>{task.activity || 'starting subagent…'}</span>
          </div>
        ) : task.status === 'error' ? (
          <pre className="task-error">{visibleError || 'subagent failed'}</pre>
        ) : task.status === 'background' ? (
          <div className="task-note">Background subagent — result was not recorded in this session.</div>
        ) : task.status === 'unknown' ? (
          <div className="task-note">no result recorded</div>
        ) : (
          <pre className="task-output">{visibleOutput}</pre>
        )}
      </div>
      {!expanded && bodyTruncated ? (
        <button className="task-more" onClick={() => setExpanded(true)} title="Expand">
          …
        </button>
      ) : null}
      <div className="task-footer">
        <span className="task-usage">{task.usage ? `${formatTokenCount(task.usage.used)} tokens` : ''}</span>
        {expanded ? (
          <button className="task-action" onClick={() => setExpanded(false)}>
            Collapse
          </button>
        ) : running && onOpen ? (
          <button className="task-action" onClick={onOpen}>
            History
          </button>
        ) : canExpand ? (
          <button className="task-action" onClick={() => setExpanded(true)}>
            Expand
          </button>
        ) : null}
      </div>
    </article>
  );
}

function taskStatusText(task: TaskState): string {
  if (task.status === 'running') return 'running';
  if (task.status === 'error') return 'failed';
  if (task.status === 'background') return 'background';
  if (task.status === 'unknown') return 'no result';
  if (task.durationMs && task.durationMs > 0) return `done · ${formatMs(task.durationMs)}`;
  return 'done';
}

function formatMs(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

function formatTokenCount(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function cappedLines(text: string, limit: number, mark: boolean): string {
  const all = text.split('\n');
  if (all.length <= limit) return text;
  const shown = all.slice(0, limit).join('\n');
  return mark ? `${shown}\n…` : shown;
}

interface BashLine {
  text: string;
  kind: 'stdout' | 'stderr';
}

interface BashOutput {
  lines: BashLine[];
  exitCode?: number;
}

function bashCommand(tool: ToolState): string {
  const input = tool.input;
  if (input && typeof input === 'object' && 'command' in input) {
    const command = (input as { command?: unknown }).command;
    if (typeof command === 'string' && command.trim()) return command.trim();
  }
  const title = (tool.title || '').replace(/^bash\s*:\s*/i, '').trim();
  if (title && title.toLowerCase() !== 'bash') return title;
  return tool.name || 'bash';
}

function parseBashOutput(output: string): BashOutput {
  const lines: BashLine[] = [];
  let section: 'stdout' | 'stderr' = 'stdout';
  let exitCode: number | undefined;
  for (const line of output.split('\n')) {
    const exit = line.match(/^Exit code:\s*(-?\d+)\s*$/);
    if (exit) {
      exitCode = Number(exit[1]);
      continue;
    }
    if (/^stdout:\s*$/.test(line)) {
      section = 'stdout';
      continue;
    }
    if (/^stderr:\s*$/.test(line)) {
      section = 'stderr';
      continue;
    }
    lines.push({ text: line, kind: section });
  }
  while (lines.length && lines[lines.length - 1].text === '') lines.pop();
  return { lines, exitCode };
}

function BashToolCard({ tool }: { tool: ToolState }) {
  const [expanded, setExpanded] = useState(false);
  const bodyRef = useRef<HTMLDivElement>(null);
  const command = bashCommand(tool);
  const output = stripAnsi(tool.output === undefined ? '' : pretty(tool.output));
  const parsed = parseBashOutput(output);
  const running = tool.status === 'in_progress';
  const failed =
    tool.status === 'failed' || Boolean(tool.error) || (parsed.exitCode !== undefined && parsed.exitCode !== 0);
  const statusClass = failed ? 'failed' : running ? 'in_progress' : tool.status;
  const limit = 24;
  const truncated = !running && parsed.lines.length > limit;
  const visible = running
    ? parsed.lines.slice(-limit)
    : expanded
      ? parsed.lines
      : parsed.lines.slice(0, limit);

  useEffect(() => {
    if (!running || !bodyRef.current) return;
    bodyRef.current.scrollTop = bodyRef.current.scrollHeight;
  }, [running, output]);

  return (
    <div className={`bash-card${failed ? ' failed' : ''}`}>
      <div className="bash-head">
        <span className="bash-dots" aria-hidden="true">
          <i />
          <i />
          <i />
        </span>
        <span className="bash-icon" aria-hidden="true">
          &gt;_
        </span>
        <span className="bash-title">bash</span>
        {tool.agentName && tool.agentName !== 'orchestrator' ? (
          <span className="bash-agent">{tool.agentName}</span>
        ) : null}
        <span className="bash-spacer" />
        {running ? <span className="bash-status running">running</span> : null}
        {failed ? <span className="bash-status failed">failed</span> : null}
        <span className={`bash-dot ${statusClass}`} title={statusClass} />
      </div>
      <div className="bash-body" ref={bodyRef}>
        <div className="bash-cmd">
          <span className="bash-prompt">$</span>
          <span>{command}</span>
        </div>
        {parsed.lines.length === 0 && !tool.error ? (
          <div className="bash-line bash-muted">No output</div>
        ) : null}
        {visible.map((line, index) => (
          <div className={`bash-line${line.kind === 'stderr' ? ' bash-stderr' : ''}`} key={index}>
            {line.text || '\u00a0'}
          </div>
        ))}
        {tool.error ? <div className="bash-line bash-error">{stripAnsi(tool.error)}</div> : null}
        {truncated ? (
          <button className="bash-more" onClick={() => setExpanded(true)}>
            Show all {parsed.lines.length} lines
          </button>
        ) : null}
        {expanded && parsed.lines.length > limit ? (
          <button className="bash-more" onClick={() => setExpanded(false)}>
            Collapse
          </button>
        ) : null}
      </div>
      <div className="bash-footer">
        {parsed.exitCode !== undefined ? (
          <span className={`bash-exit ${parsed.exitCode === 0 ? 'ok' : 'bad'}`}>exit {parsed.exitCode}</span>
        ) : null}
        <span className="bash-spacer" />
        {output ? (
          <button className="mini-button" onClick={() => host.postMessage({ type: 'copyText', text: output })}>
            Copy output
          </button>
        ) : null}
      </div>
    </div>
  );
}

function PlanList({ entries }: { entries: PlanEntry[] }) {
  return (
    <section className="plan inline-plan">
      <div className="plan-title">Plan</div>
      <ul>
        {entries.map((entry, index) => (
          <li key={`${entry.content}-${index}`} className={`plan-${entry.status ?? 'pending'}`}>
            <span className="plan-status">{planIcon(entry.status)}</span>
            <span>{entry.content}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function ToolPlanCard({ tool }: { tool: ToolState }) {
  const entries = planEntriesFromInput(tool.input);
  if (!entries.length && !tool.error) return null;
  return (
    <div className="tool-plan">
      {entries.length ? <PlanList entries={entries} /> : null}
      {tool.error ? <pre className="tool-error">{stripAnsi(tool.error)}</pre> : null}
    </div>
  );
}

function ToolCard({ tool }: { tool: ToolState }) {
  const [open, setOpen] = useState(false);
  const name = (tool.name ?? '').toLowerCase();
  const isBash = name === 'bash' || tool.kind === 'execute' || /^bash\b/i.test(tool.title);
  if (isBash) return <BashToolCard tool={tool} />;
  const isWrite = /\bwrite\b/i.test(`${tool.name ?? ''} ${tool.title}`);
  const writeText = isWrite ? writeContent(tool) : '';
  const hasDiff = Boolean(tool.diff);
  const output = stripAnsi(tool.output === undefined ? '' : pretty(tool.output));
  const hasOutput = isBash && output.length > 0;
  const failed = Boolean(tool.error);
  const running = tool.status === 'in_progress';
  const longOutput = hasOutput && output.split('\n').length > 9;
  const canExpand = failed || longOutput;
  const compact = !canExpand && !hasDiff && !isWrite;

  const head = (
    <>
      <span className={`tool-kind kind-${isBash ? 'execute' : tool.kind || 'other'}`}>
        {kindLabel(tool.kind, tool.title)}
      </span>
      <span className="tool-title">{tool.title || name || 'Tool'}</span>
      {tool.agentName && tool.agentName !== 'orchestrator' && <span className="tool-agent">{tool.agentName}</span>}
      <span className="tool-status">{statusLabel(tool.status)}</span>
      {canExpand && <span className="tool-chevron">{open ? '−' : '+'}</span>}
    </>
  );

  return (
    <div className={`tool-card status-${tool.status}${compact ? ' compact' : ''}`}>
      {canExpand ? (
        <button className="tool-head" onClick={() => setOpen((value) => !value)} aria-expanded={open}>
          {head}
        </button>
      ) : (
        <div className="tool-head static">{head}</div>
      )}

      {tool.files?.length ? (
        <div className="tool-files">
          {tool.files.map((file, index) => (
            <div className="tool-file" key={`${file.path ?? file.name}-${index}`}>
              <span className="tool-file-icon" aria-hidden="true">
                {attachmentIcon(file)}
              </span>
              <span className="tool-file-name" title={file.path ?? file.name}>
                {file.name}
              </span>
              {file.size ? <span className="tool-file-size">{formatSize(file.size)}</span> : null}
              <span className="tool-file-actions">
                {file.path ? (
                  <button
                    className="mini-button"
                    onClick={() => host.postMessage({ type: 'openFile', path: file.path })}
                  >
                    Open
                  </button>
                ) : null}
                {file.path ? (
                  <button
                    className="mini-button"
                    onClick={() => host.postMessage({ type: 'saveFile', path: file.path, name: file.name })}
                  >
                    Save a copy
                  </button>
                ) : null}
              </span>
            </div>
          ))}
        </div>
      ) : null}

      {failed && open && <div className="tool-error">{stripAnsi(tool.error ?? '')}</div>}
      {failed && !open && (
        <div className="tool-error-preview">{stripAnsi(tool.error ?? '').split('\n')[0]}</div>
      )}

      {hasOutput && (running || !longOutput || open) && (
        <div className="tool-output-wrap">
          <pre className="tool-output expanded">{output}</pre>
        </div>
      )}

      {isWrite && writeText ? <WriteView path={toolPath(tool)} content={writeText} /> : null}
      {!isWrite && tool.diff ? <DiffView diff={tool.diff} /> : null}

      {(hasDiff || (open && hasOutput)) && (
        <div className="tool-buttons">
          {tool.locations?.map((location, index) => (
            <button
              key={`${location.path}-${index}`}
              className="mini-button"
              onClick={() => host.postMessage({ type: 'openFile', path: location.path, line: location.line ?? 1 })}
            >
              Open {location.path.split('/').pop()}
            </button>
          ))}
          {hasOutput && (
            <button className="mini-button" onClick={() => host.postMessage({ type: 'copyText', text: output })}>
              Copy output
            </button>
          )}
          {!isWrite && tool.diff && (
            <button
              className="mini-button"
              onClick={() =>
                host.postMessage({
                  type: 'openDiff',
                  path: tool.diff?.path,
                  oldText: tool.diff?.oldText ?? '',
                  newText: tool.diff?.newText ?? '',
                })
              }
            >
              View diff
            </button>
          )}
        </div>
      )}
    </div>
  );
}

function toolPath(tool: ToolState): string {
  const input = tool.input;
  if (input && typeof input === 'object' && 'path' in input) {
    const path = (input as { path?: unknown }).path;
    if (typeof path === 'string') return path;
  }
  if (tool.diff?.path) return tool.diff.path;
  return tool.locations?.[0]?.path ?? '';
}

function writeContent(tool: ToolState): string {
  const input = tool.input;
  if (input && typeof input === 'object') {
    const record = input as Record<string, unknown>;
    for (const key of ['content', 'text', 'newText', 'new_string', 'newString']) {
      const value = record[key];
      if (typeof value === 'string') return value;
    }
  }
  if (tool.diff?.newText) return tool.diff.newText;
  return typeof tool.output === 'string' ? tool.output : '';
}

function PermissionCard({ pending }: { pending: PendingPermission }) {
  return (
    <div className="interaction">
      <div className="interaction-title">Permission required</div>
      <pre className="interaction-question">{pending.question}</pre>
      <div className="interaction-actions">
        {pending.options.map((option) => (
          <button
            key={option.optionId}
            className={option.kind.startsWith('reject') ? 'danger' : option.kind === 'allow_always' ? 'primary' : ''}
            onClick={() => host.postMessage({ type: 'permissionResponse', id: pending.id, optionId: option.optionId })}
          >
            {option.name}
          </button>
        ))}
      </div>
    </div>
  );
}

function QuestionCard({ pending }: { pending: PendingQuestion }) {
  const [answers, setAnswers] = useState<Record<string, string>>(pending.answers ?? {});
  return (
    <div className="interaction">
      <div className="interaction-title">{pending.agentName ? `${pending.agentName} asks` : 'Input required'}</div>
      {pending.questions.map((question) => (
        <div className="question" key={question.id}>
          <div className="question-label">{question.question}</div>
          {question.type === 'text' ? (
            <input
              value={answers[question.id] ?? ''}
              onChange={(event) => setAnswers({ ...answers, [question.id]: event.target.value })}
            />
          ) : question.type === 'boolean' ? (
            <div className="interaction-actions">
              {['true', 'false'].map((value) => (
                <button
                  key={value}
                  className={answers[question.id] === value ? 'primary' : ''}
                  onClick={() => setAnswers({ ...answers, [question.id]: value })}
                >
                  {value === 'true' ? 'Yes' : 'No'}
                </button>
              ))}
            </div>
          ) : question.type === 'multiselect' ? (
            <div className="multi-options">
              {(question.options ?? []).map((option) => {
                const selected = (answers[question.id] ?? '').split(', ').filter(Boolean);
                return (
                  <label key={option}>
                    <input
                      type="checkbox"
                      checked={selected.includes(option)}
                      onChange={(event) => {
                        const next = event.target.checked
                          ? [...selected, option]
                          : selected.filter((value) => value !== option);
                        setAnswers({ ...answers, [question.id]: next.join(', ') });
                      }}
                    />
                    {option}
                  </label>
                );
              })}
            </div>
          ) : (
            <select
              value={answers[question.id] ?? ''}
              onChange={(event) => setAnswers({ ...answers, [question.id]: event.target.value })}
            >
              <option value="">Select…</option>
              {(question.options ?? []).map((option) => (
                <option key={option} value={option}>
                  {option}
                </option>
              ))}
            </select>
          )}
        </div>
      ))}
      <div className="interaction-actions">
        <button className="primary" onClick={() => host.postMessage({ type: 'questionResponse', id: pending.id, answers })}>
          Submit
        </button>
      </div>
    </div>
  );
}

function handleMarkdownClick(event: React.MouseEvent) {
  const element = event.target as HTMLElement;
  const copyButton = element.closest('[data-copy-code]') as HTMLElement | null;
  if (copyButton) {
    const block = copyButton.closest('.pg-code');
    const code = block?.querySelector('pre code')?.textContent ?? '';
    host.postMessage({ type: 'copyText', text: code });
    copyButton.textContent = 'Copied';
    window.setTimeout(() => {
      copyButton.textContent = 'Copy';
    }, 1400);
    return;
  }
  const target = element.closest('a');
  if (!target) return;
  event.preventDefault();
  const href = target.getAttribute('data-href') || target.getAttribute('href') || '';
  if (/^https?:\/\//i.test(href)) {
    host.postMessage({ type: 'openExternal', url: href });
  } else if (href.startsWith('file://')) {
    host.postMessage({ type: 'openFile', path: decodeURIComponent(new URL(href).pathname) });
  }
}

function buildSuggestions(
  popup: PopupState | null,
  files: string[],
  commands: { name: string; description?: string; _meta?: Record<string, unknown> }[],
): Suggestion[] {
  if (!popup) return [];
  const query = popup.query.toLowerCase();
  if (popup.kind === 'command') {
    const compare = (a: { name: string }, b: { name: string }) => {
      const ap = a.name.toLowerCase().startsWith(query) ? 1 : 0;
      const bp = b.name.toLowerCase().startsWith(query) ? 1 : 0;
      return bp - ap || a.name.localeCompare(b.name);
    };
    const matching = commands.filter((command) => !query || command.name.toLowerCase().includes(query));
    const commandEntries = matching.filter(isSlashCommand).sort(compare);
    const skillEntries = matching.filter((command) => !isSlashCommand(command)).sort(compare);
    return [...commandEntries, ...skillEntries]
      .slice(0, 50)
      .map((command) => ({
        kind: 'command' as const,
        value: command.name,
        label: `/${command.name}`,
        detail: command.description ?? '',
      }));
  }

  const scored = files
    .map((path) => {
      const base = path.split('/').pop() ?? path;
      const lower = path.toLowerCase();
      const lowerBase = base.toLowerCase();
      let score = 0;
      if (!query) score = 1;
      else if (lowerBase === query) score = 100;
      else if (lowerBase.startsWith(query)) score = 50;
      else if (lower.startsWith(query)) score = 40;
      else if (lower.includes(query)) score = 10;
      return { path, score };
    })
    .filter((item) => item.score > 0)
    .sort((a, b) => b.score - a.score || a.path.length - b.path.length || a.path.localeCompare(b.path))
    .slice(0, 80);

  return scored.map(({ path }) => {
    const base = path.split('/').pop() ?? path;
    return {
      kind: 'file' as const,
      value: path,
      label: base,
      detail: path,
    };
  });
}

function FileBadge({ path }: { path: string }) {
  const ext = (path.split('.').pop() ?? '').toLowerCase();
  const labels: Record<string, string> = {
    ts: 'TS',
    tsx: 'TS',
    js: 'JS',
    jsx: 'JS',
    go: 'GO',
    md: 'MD',
    json: '{}',
    py: 'PY',
    rs: 'RS',
    css: '#',
    html: '<>',
    yml: 'YML',
    yaml: 'YML',
    sh: '$',
    toml: 'TOM',
  };
  const label = labels[ext] ?? (ext ? ext.slice(0, 3).toUpperCase() : '•');
  return <span className={`file-badge ext-${safeClass(ext)}`}>{label}</span>;
}

function CommandBadge() {
  return <span className="file-badge command-badge">&gt;_</span>;
}

function safeClass(value: string): string {
  return /^[a-z0-9]+$/.test(value) ? value : 'file';
}

function firstDifference(a: string, b: string): number {
  let index = 0;
  while (index < a.length && index < b.length && a[index] === b[index]) index++;
  return index;
}

const ANSI_RE = new RegExp(`${String.fromCharCode(27)}\\[[0-9;?]*[ -/]*[@-~]`, 'g');

function stripAnsi(value: string): string {
  return value.replace(ANSI_RE, '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
}

function pretty(value: unknown): string {
  if (typeof value === 'string') return value;
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

function kindLabel(kind?: string, title?: string): string {
  if (kind === 'execute' || (title && /^bash\b/i.test(title))) return 'Bash';
  switch (kind) {
    case 'read':
      return 'Read';
    case 'edit':
      return 'Edit';
    case 'search':
      return 'Search';
    case 'fetch':
      return 'Fetch';
    case 'think':
      return 'Agent';
    case 'delete':
      return 'Delete';
    case 'move':
      return 'Move';
    case 'switch_mode':
      return 'Mode';
    default:
      return 'Tool';
  }
}

function statusLabel(status: string): string {
  if (status === 'completed') return 'done';
  if (status === 'failed') return 'failed';
  if (status === 'cancelled') return 'cancelled';
  if (status === 'in_progress') return 'running';
  return 'running';
}

function modeLabel(mode: string): string {
  if (mode === 'plan') return 'Plan';
  if (mode === 'build') return 'Build';
  return 'Auto';
}

function planIcon(status?: string): string {
  if (status === 'completed') return '✓';
  if (status === 'in_progress') return '•';
  if (status === 'cancelled') return '×';
  return '○';
}

function formatNumber(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}K`;
  return String(value);
}

function formatSize(size: number): string {
  if (!Number.isFinite(size) || size <= 0) return '';
  const unit = 1024;
  if (size < unit) return `${size} B`;
  let value = size;
  let exp = 0;
  while (value >= unit && exp < 4) {
    value /= unit;
    exp += 1;
  }
  return `${value.toFixed(1)} ${'KMGTP'[exp - 1]}B`;
}

function attachmentIcon(attachment: AttachmentInfo): string {
  const mediaType = attachment.mediaType ?? '';
  const kind = attachment.type ?? '';
  if (kind === 'image' || mediaType.startsWith('image/')) return '🖼';
  if (kind === 'audio' || mediaType.startsWith('audio/')) return '🎵';
  return '📎';
}

function blobToBase64(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => {
      const result = String(reader.result ?? '');
      resolve(result.slice(result.indexOf(',') + 1));
    };
    reader.readAsDataURL(blob);
  });
}

function fileToBase64(file: File): Promise<string> {
  return blobToBase64(file);
}

const iconProps = {
  width: 16,
  height: 16,
  viewBox: '0 0 16 16',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.5,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
};

function PlusIcon() {
  return (
    <svg {...iconProps}>
      <path d="M8 3v10M3 8h10" />
    </svg>
  );
}

function MicIcon() {
  return (
    <svg {...iconProps}>
      <rect x="6" y="2" width="4" height="7" rx="2" />
      <path d="M4 8a4 4 0 0 0 8 0M8 12v2" />
    </svg>
  );
}

function AgentIcon() {
  return (
    <svg {...iconProps}>
      <path d="M5.5 4 2 8l3.5 4M10.5 4 14 8l-3.5 4" />
    </svg>
  );
}

function ModelIcon() {
  return (
    <svg {...iconProps}>
      <path d="M8 2.2 13 5v6l-5 2.8L3 11V5l5-2.8Z" />
      <path d="M3 5l5 2.8L13 5M8 7.8v7" />
    </svg>
  );
}

function SlidersIcon() {
  return (
    <svg {...iconProps}>
      <path d="M2.5 4.5h4M9.5 4.5h4M2.5 8h7M12.5 8h1M2.5 11.5h2M7.5 11.5h6" />
      <circle cx="8" cy="4.5" r="1.4" />
      <circle cx="11" cy="8" r="1.4" />
      <circle cx="5.5" cy="11.5" r="1.4" />
    </svg>
  );
}

function ArrowUpIcon() {
  return (
    <svg {...iconProps}>
      <path d="M8 13V3M4 7l4-4 4 4" />
    </svg>
  );
}

function ArrowDownIcon() {
  return (
    <svg {...iconProps}>
      <path d="M8 3v10M4 9l4 4 4-4" />
    </svg>
  );
}

function StopIcon() {
  return (
    <svg {...iconProps} fill="currentColor" stroke="none">
      <rect x="4" y="4" width="8" height="8" rx="1.5" />
    </svg>
  );
}

function WrenchIcon() {
  return (
    <svg {...iconProps} width={13} height={13}>
      <path d="M9.8 2.5a3 3 0 0 0-3.6 3.7L3 9.4a1.5 1.5 0 0 0 2.1 2.1l3.2-3.2a3 3 0 0 0 3.7-3.6l-1.8 1.8-1.9-.3-.3-1.9 1.8-1.8Z" />
    </svg>
  );
}

function BrainIcon() {
  return (
    <svg {...iconProps} width={13} height={13}>
      <path d="M6.2 3.2A2.2 2.2 0 0 0 2.5 4.5a2.3 2.3 0 0 0 .5 3.7 2.2 2.2 0 0 0 3.2 2.8V3.2ZM9.8 3.2a2.2 2.2 0 0 1 3.7 1.3 2.3 2.3 0 0 1-.5 3.7 2.2 2.2 0 0 1-3.2 2.8V3.2Z" />
      <path d="M8 2.5v11" />
    </svg>
  );
}

function ChevronRightIcon({ className }: { className?: string }) {
  return (
    <svg {...iconProps} width={12} height={12} className={className}>
      <path d="m6 3.5 4.5 4.5L6 12.5" />
    </svg>
  );
}

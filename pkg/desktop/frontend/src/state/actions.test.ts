import { beforeEach, describe, expect, it, vi } from 'vitest';

const {
  loadHistory,
  searchCatalog,
  installCatalogMCP,
  installCatalogPlugin,
  updateCatalogPlugin,
  runCommand,
  newSession,
  sendPromptBridge,
  queueAdd,
} = vi.hoisted(() => ({
  loadHistory: vi.fn(),
  searchCatalog: vi.fn(),
  installCatalogMCP: vi.fn(),
  installCatalogPlugin: vi.fn(),
  updateCatalogPlugin: vi.fn(),
  runCommand: vi.fn(),
  newSession: vi.fn(),
  sendPromptBridge: vi.fn(),
  queueAdd: vi.fn(),
}));

vi.mock('../lib/bridge', () => ({
  api: {
    LoadHistory: loadHistory,
    SearchCatalog: searchCatalog,
    InstallCatalogMCP: installCatalogMCP,
    InstallCatalogPlugin: installCatalogPlugin,
    UpdateCatalogPlugin: updateCatalogPlugin,
    RunCommand: runCommand,
    NewSession: newSession,
    SendPrompt: sendPromptBridge,
    QueueAdd: queueAdd,
  },
}));

import {
  closeSubagent,
  handleUpdates,
  installCatalogMCP as installMCP,
  installCatalogPlugin as installPlugin,
  loadOlderMessages,
  openSubagent,
  searchCatalog as runSearch,
  sendPrompt,
  updateCatalogPlugin as updatePlugin,
} from './actions';
import { MAX_CHAT_ITEMS, emptyChat, type ChatItem, type ChatState } from './chat';
import { store } from './store';
import type { SessionUpdate, SlashCommand } from '../types';

function seed(overrides: Partial<ChatState> = {}): void {
  store.set({
    chat: {
      ...emptyChat(),
      acpId: 'acp-1',
      peggId: 'pegg-1',
      historyHasMore: true,
      historyOldestSeq: 10,
      ...overrides,
    },
  });
}

function deferred<T>(): { promise: Promise<T>; resolve: (value: T) => void } {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

const historyPage = (text: string, seq: number): SessionUpdate => ({
  sessionUpdate: 'user_message_chunk',
  content: { type: 'text', text },
  _meta: { 'com.pegg/historyPage': true, 'com.pegg/seq': seq },
});

beforeEach(() => {
  vi.clearAllMocks();
  seed();
});

describe('loadOlderMessages', () => {
  it('keeps loading until the history page notifications arrive', async () => {
    loadHistory.mockResolvedValue({ oldestSeq: 5, hasMore: true });

    await loadOlderMessages();

    expect(loadHistory).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId: 'acp-1', beforeSeq: 10, limit: 200 }),
    );
    expect(store.get().chat.historyLoading).toBe(true);

    handleUpdates('acp-1', [historyPage('older', 4)]);

    const chat = store.get().chat;
    expect(chat.historyLoading).toBe(false);
    expect(chat.historyOldestSeq).toBe(5);
    expect(chat.items).toHaveLength(1);
    expect(chat.items[0]).toMatchObject({ kind: 'user', text: 'older', seq: 4 });
  });

  it('clears loading immediately when there are no more pages', async () => {
    loadHistory.mockResolvedValue({ oldestSeq: 0, hasMore: false });

    await loadOlderMessages();

    expect(store.get().chat.historyLoading).toBe(false);
    expect(store.get().chat.historyHasMore).toBe(false);
  });

  it('ignores a response from a superseded request', async () => {
    const pending = deferred<{ oldestSeq: number; hasMore: boolean }>();
    loadHistory.mockReturnValue(pending.promise);

    const request = loadOlderMessages();
    expect(store.get().chat.historyRequestId).toBe(1);

    store.set({ chat: { ...store.get().chat, historyRequestId: 99 } });
    pending.resolve({ oldestSeq: 1, hasMore: true });
    await request;

    expect(store.get().chat.historyOldestSeq).toBe(10);
    expect(store.get().chat.historyRequestId).toBe(99);
  });

  it('does nothing when no older pages are available', async () => {
    seed({ historyHasMore: false });
    await loadOlderMessages();
    expect(loadHistory).not.toHaveBeenCalled();
  });
});

describe('handleUpdates', () => {
  it('prunes live-only updates while pinned to the bottom', () => {
    const items: ChatItem[] = Array.from({ length: MAX_CHAT_ITEMS + 5 }, (_, index) => ({
      kind: 'notice' as const,
      id: `notice-${index}`,
      text: 'note',
      level: 'info' as const,
      createdAt: index,
      seq: index + 1,
    }));
    seed({ items, historyOldestSeq: 1, stickToBottom: true });

    handleUpdates('acp-1', [
      { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'new' } },
    ]);

    const chat = store.get().chat;
    expect(chat.items.length).toBeLessThanOrEqual(MAX_CHAT_ITEMS);
    expect(chat.historyHasMore).toBe(true);
  });

  it('applies command updates before the session id is known', () => {
    seed({ acpId: '', peggId: '', commands: [] });
    const meta = {
      'com.pegg/command': true,
      'com.pegg/source': 'builtin',
      'com.pegg/requiresSession': true,
      'com.pegg/allowIdle': true,
      'com.pegg/allowRunning': true,
    };

    handleUpdates('unknown', [
      {
        sessionUpdate: 'available_commands_update',
        availableCommands: [
          { name: 'plugin-skill', description: 'from plugin' },
          { name: 'rename', description: 'Rename session', _meta: meta },
        ],
      },
    ]);

    expect(store.get().chat.commands).toEqual([
      { name: 'plugin-skill', description: 'from plugin' },
      { name: 'rename', description: 'Rename session', _meta: meta },
    ]);
  });

  it('ignores other updates before the session id is known', () => {
    seed({ acpId: '', peggId: '', items: [] });

    handleUpdates('unknown', [
      { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'hello' } },
    ]);

    expect(store.get().chat.items).toEqual([]);
  });

  it('applies revert changes while a session is loading', () => {
    seed({ loading: true, items: [] });

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'revert_changes',
        revert: {
          action: 'reverted',
          revertId: 'snap-1',
          files: [{ path: 'main.go', op: 'modify', status: 'restored', additions: 2, deletions: 1 }],
        },
      },
    ]);

    expect(store.get().chat.revert?.revertId).toBe('snap-1');
  });

  it('updates one retry warning toast and transcript notice', () => {
    seed({ items: [] });

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'notice',
        severity: 'warning',
        title: 'Agent warning',
        description: 'Request failed (attempt 1): connection reset — retrying in 1s',
      },
      {
        sessionUpdate: 'notice',
        severity: 'warning',
        title: 'Agent warning',
        description: 'Request failed (attempt 2): connection reset — retrying in 3s',
      },
    ]);

    expect(store.get().chat.items).toHaveLength(1);
    expect(store.get().chat.items[0]).toMatchObject({
      kind: 'notice',
      level: 'warn',
      key: 'agent-retry',
      text: 'Agent warning: Request failed (attempt 2): connection reset — retrying in 3s',
    });
    const warnings = store.get().toasts.filter((item) => item.key === 'agent-retry');
    expect(warnings).toHaveLength(1);
    expect(warnings[0].text).toContain('attempt 2');

    handleUpdates('acp-1', [{ sessionUpdate: 'agent_warning_clear' }]);

    expect(store.get().chat.items).toHaveLength(1);
    expect(store.get().toasts.some((item) => item.key === 'agent-retry')).toBe(true);
  });

  it('shows ACP notices as toast notifications with readable durations', () => {
    seed({ items: [] });

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'notice',
        severity: 'warning',
        title: 'Agent warning',
        description: 'Request failed (attempt 1): connection reset — retrying in 1s',
      },
    ]);

    const toast = store.get().toasts.find((item) => item.text.includes('connection reset'));
    expect(toast).toBeDefined();
    expect(toast?.kind).toBe('warn');
    expect(toast?.duration).toBeGreaterThanOrEqual(6500);
  });
});

describe('slash commands', () => {
  const commandMeta = (
    overrides: Record<string, unknown> = {},
  ): Record<string, unknown> => ({
    'com.pegg/command': true,
    'com.pegg/source': 'builtin',
    'com.pegg/requiresSession': true,
    'com.pegg/allowIdle': true,
    'com.pegg/allowRunning': true,
    ...overrides,
  });
  const renameCommand: SlashCommand = {
    name: 'rename',
    description: 'Rename current session',
    _meta: commandMeta(),
  };

  beforeEach(() => {
    store.set({ workspace: '/project', commandsCatalog: [], toasts: [] });
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      items: [],
      running: false,
      queue: [{ id: 'q1', text: 'queued' }],
      commands: [renameCommand],
    });
  });

  it('runs /rename without appending a user item or touching running/queue', async () => {
    runCommand.mockResolvedValue({
      output: 'Session renamed to New title',
      title: 'New title',
    });

    await sendPrompt({ text: '/rename New title' });

    expect(runCommand).toHaveBeenCalledWith({
      sessionId: 'acp-1',
      name: 'rename',
      args: 'New title',
    });
    const chat = store.get().chat;
    expect(chat.items).toEqual([]);
    expect(chat.running).toBe(false);
    expect(chat.queue).toEqual([{ id: 'q1', text: 'queued' }]);
    expect(newSession).not.toHaveBeenCalled();
    expect(sendPromptBridge).not.toHaveBeenCalled();
    expect(queueAdd).not.toHaveBeenCalled();
    expect(
      store.get().toasts.some(
        (toast) =>
          toast.kind === 'info' &&
          toast.text === 'Session renamed to New title',
      ),
    ).toBe(true);
  });

  it('adds a usage card without a toast when a command returns usage', async () => {
    const usageCommand: SlashCommand = {
      name: 'usage',
      description: 'Show session usage',
      _meta: commandMeta(),
    };
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      items: [],
      running: false,
      commands: [usageCommand],
    });
    store.set({ workspace: '/project', commandsCatalog: [], toasts: [] });
    runCommand.mockResolvedValue({
      output: 'Usage',
      usage: {
        provider: 'anthropic',
        model: 'claude-sonnet',
        inputTokens: 8100,
        outputTokens: 4400,
        totalTokens: 12500,
        cost: 0.0123,
        contextUsed: 12500,
        contextWindow: 200000,
        contextPercent: 6.25,
      },
    });

    await sendPrompt({ text: '/usage' });

    const chat = store.get().chat;
    expect(chat.items).toHaveLength(1);
    expect(chat.items[0]).toMatchObject({
      kind: 'usage',
      id: 'usage-1',
      usage: {
        provider: 'anthropic',
        model: 'claude-sonnet',
        inputTokens: 8100,
        outputTokens: 4400,
        totalTokens: 12500,
        cost: 0.0123,
        contextUsed: 12500,
        contextWindow: 200000,
        contextPercent: 6.25,
      },
    });
    expect(store.get().toasts.some((toast) => toast.kind === 'info')).toBe(false);
  });

  it('finds commands from the commands catalog metadata', async () => {
    seed({ acpId: 'acp-1', commands: [] });
    store.set({
      commandsCatalog: [
        { name: 'rename', description: 'Catalog rename', _meta: commandMeta() },
      ],
    });
    runCommand.mockResolvedValue({ output: '' });

    await sendPrompt({ text: '/rename Catalog title' });

    expect(runCommand).toHaveBeenCalledWith({
      sessionId: 'acp-1',
      name: 'rename',
      args: 'Catalog title',
    });
  });

  it('warns when a session command runs without an active session', async () => {
    seed({ acpId: '', peggId: '', commands: [renameCommand], items: [] });

    await sendPrompt({ text: '/rename New title' });

    expect(runCommand).not.toHaveBeenCalled();
    expect(newSession).not.toHaveBeenCalled();
    const toast = store.get().toasts.find((item) => item.kind === 'warn');
    expect(toast?.text).toMatch(/no active session/i);
  });

  it('warns when a running-only command is idle', async () => {
    seed({
      acpId: 'acp-1',
      running: false,
      commands: [
        {
          name: 'btw',
          description: 'Ask a side question',
          _meta: commandMeta({
            'com.pegg/allowIdle': false,
            'com.pegg/allowRunning': true,
          }),
        },
      ],
      items: [],
    });

    await sendPrompt({ text: '/btw why?' });

    expect(runCommand).not.toHaveBeenCalled();
    const toast = store.get().toasts.find((item) => item.kind === 'warn');
    expect(toast?.text).toMatch(/only available while the agent is running/i);
  });

  it('warns when an idle-only command runs while the agent is running', async () => {
    seed({
      acpId: 'acp-1',
      running: true,
      commands: [
        {
          name: 'idlecmd',
          description: 'Idle only',
          _meta: commandMeta({ 'com.pegg/allowRunning': false }),
        },
      ],
      items: [],
    });

    await sendPrompt({ text: '/idlecmd now' });

    expect(runCommand).not.toHaveBeenCalled();
    expect(queueAdd).not.toHaveBeenCalled();
    const toast = store.get().toasts.find((item) => item.kind === 'warn');
    expect(toast?.text).toMatch(/not available while the agent is running/i);
  });

  it('toasts command failures as errors without touching chat', async () => {
    runCommand.mockRejectedValue(new Error('boom'));

    await sendPrompt({ text: '/rename New title' });

    const chat = store.get().chat;
    expect(chat.items).toEqual([]);
    expect(chat.running).toBe(false);
    const toast = store.get().toasts.find((item) => item.kind === 'error');
    expect(toast?.text).toBe('boom');
  });

  it('toasts server availability failures as warnings', async () => {
    runCommand.mockRejectedValue(
      new Error('only available while the agent is running'),
    );

    await sendPrompt({ text: '/rename New title' });

    const toast = store.get().toasts.find((item) => item.kind === 'warn');
    expect(toast?.text).toMatch(/only available while the agent is running/i);
  });

  describe('/copy', () => {
    const copyCommand: SlashCommand = {
      name: 'copy',
      description: 'Copy the last assistant outputs to the clipboard',
      _meta: commandMeta(),
    };

    function stubClipboard(writeText: (text: string) => Promise<void>) {
      const descriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
      Object.defineProperty(navigator, 'clipboard', {
        value: { writeText },
        configurable: true,
      });
      return () => {
        if (descriptor) Object.defineProperty(navigator, 'clipboard', descriptor);
        else delete (navigator as { clipboard?: unknown }).clipboard;
      };
    }

    it('writes the copy payload to the clipboard and shows the confirmation', async () => {
      seed({
        acpId: 'acp-1',
        peggId: 'pegg-1',
        items: [],
        running: false,
        commands: [copyCommand],
      });
      store.set({ workspace: '/project', commandsCatalog: [], toasts: [] });
      const writeText = vi.fn().mockResolvedValue(undefined);
      const restore = stubClipboard(writeText);
      runCommand.mockResolvedValue({
        output: 'Copied 2 assistant messages',
        copy: 'first\nsecond',
      });

      try {
        await sendPrompt({ text: '/copy 2' });
      } finally {
        restore();
      }

      expect(runCommand).toHaveBeenCalledWith({
        sessionId: 'acp-1',
        name: 'copy',
        args: '2',
      });
      expect(writeText).toHaveBeenCalledWith('first\nsecond');
      expect(
        store
          .get()
          .toasts.some(
            (toast) =>
              toast.kind === 'info' &&
              toast.text === 'Copied 2 assistant messages',
          ),
      ).toBe(true);
    });

    it('warns and skips the success toast when the clipboard rejects', async () => {
      seed({
        acpId: 'acp-1',
        peggId: 'pegg-1',
        items: [],
        running: false,
        commands: [copyCommand],
      });
      store.set({ workspace: '/project', commandsCatalog: [], toasts: [] });
      const writeText = vi.fn().mockRejectedValue(new Error('denied'));
      const restore = stubClipboard(writeText);
      runCommand.mockResolvedValue({
        output: 'Copied 2 assistant messages',
        copy: 'first\nsecond',
      });

      try {
        await sendPrompt({ text: '/copy 2' });
      } finally {
        restore();
      }

      const toasts = store.get().toasts;
      expect(toasts.some((toast) => toast.kind === 'warn' && toast.text === 'Clipboard is unavailable')).toBe(true);
      expect(toasts.some((toast) => toast.kind === 'info')).toBe(false);
    });
  });
});

describe('btw subagent auto-open', () => {
  const btwUpdate = (
    agentId: string,
    overrides: Partial<SessionUpdate> = {},
  ): SessionUpdate => ({
    sessionUpdate: 'subagent',
    _meta: {
      'com.pegg/agentId': agentId,
      'com.pegg/agentName': 'btw',
      'com.pegg/taskName': 'btw',
    },
    status: 'running',
    ...overrides,
  });

  beforeEach(() => {
    store.set({ subagentView: null });
    seed({ acpId: 'acp-1', peggId: 'pegg-1', items: [], subagents: {} });
  });

  it('opens the subagent view once and stays closed after going back', () => {
    handleUpdates('acp-1', [btwUpdate('btw-1')]);

    expect(store.get().subagentView).toBe('btw-1');
    expect(store.get().chat.subagents['btw-1']?.autoOpened).toBe(true);

    closeSubagent();
    expect(store.get().subagentView).toBeNull();

    handleUpdates('acp-1', [
      btwUpdate('btw-1', { title: 'second' }),
      btwUpdate('btw-1', { status: 'finished', rawOutput: 'answer' }),
    ]);
    expect(store.get().subagentView).toBeNull();

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: { 'com.pegg/agentId': 'btw-1', 'com.pegg/agentName': 'btw' },
        content: { type: 'text', text: 'streamed' },
      },
    ]);
    expect(store.get().subagentView).toBeNull();
  });

  it('does not disrupt explicit navigation to another subagent', () => {
    openSubagent('other-1');

    handleUpdates('acp-1', [btwUpdate('btw-2')]);

    expect(store.get().subagentView).toBe('other-1');
    closeSubagent();
    handleUpdates('acp-1', [btwUpdate('btw-2')]);
    expect(store.get().subagentView).toBeNull();
  });

  it('detects btw by update name and opens on first sight even when finished', () => {
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'subagent',
        _meta: { 'com.pegg/agentId': 'btw-3' },
        name: 'btw',
        status: 'finished',
        rawOutput: 'answer',
      },
    ]);

    expect(store.get().subagentView).toBe('btw-3');
  });

  it('ignores non-btw subagents', () => {
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'subagent',
        _meta: { 'com.pegg/agentId': 'sub-1', 'com.pegg/agentName': 'explorer' },
        status: 'running',
      },
    ]);

    expect(store.get().subagentView).toBeNull();
  });
});

describe('btw history replay', () => {
  const replayMeta = (agentId: string) => ({
    'com.pegg/agentId': agentId,
    'com.pegg/agentName': 'btw',
    'com.pegg/taskName': 'btw',
    'com.pegg/historyReplay': true,
  });

  beforeEach(() => {
    store.set({ subagentView: null });
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      loading: true,
      items: [],
      subagents: {},
    });
  });

  it('rehydrates a replayed /btw transcript without auto-opening', () => {
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'subagent',
        _meta: replayMeta('btw-hist'),
        status: 'running',
        title: 'why is the sky blue?',
      },
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: replayMeta('btw-hist'),
        content: { type: 'text', text: 'Rayleigh' },
      },
      {
        sessionUpdate: 'subagent',
        _meta: replayMeta('btw-hist'),
        status: 'finished',
        title: 'why is the sky blue?',
        rawOutput: 'Rayleigh scattering',
      },
    ]);

    const chat = store.get().chat;
    const cards = chat.items.filter(
      (item) => item.kind === 'subagent' && item.agentId === 'btw-hist',
    );
    expect(cards).toHaveLength(1);
    const run = chat.subagents['btw-hist'];
    expect(run).toBeDefined();
    expect(run.status).toBe('finished');
    expect(run.output).toBe('Rayleigh scattering');
    expect(run.items).toHaveLength(1);
    expect(run.items[0]).toMatchObject({ kind: 'assistant', text: 'Rayleigh' });
    expect(store.get().subagentView).toBeNull();

    store.set({ subagentView: 'btw-hist' });
    expect(store.get().subagentView).toBe('btw-hist');
    closeSubagent();

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: { 'com.pegg/agentId': 'btw-hist', 'com.pegg/agentName': 'btw' },
        content: { type: 'text', text: ' scattering' },
      },
    ]);

    expect(store.get().chat.subagents['btw-hist'].items[0]).toMatchObject({
      kind: 'assistant',
      text: 'Rayleigh scattering',
    });
    expect(
      store
        .get()
        .chat.items.filter(
          (item) => item.kind === 'subagent' && item.agentId === 'btw-hist',
        ),
    ).toHaveLength(1);
    expect(store.get().subagentView).toBeNull();
  });

  it('treats historyReplay as history even when the chat is not loading', () => {
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      loading: false,
      items: [],
      subagents: {},
    });

    handleUpdates('acp-1', [
      {
        sessionUpdate: 'subagent',
        _meta: replayMeta('btw-page'),
        status: 'running',
        title: 'older question',
      },
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: replayMeta('btw-page'),
        content: { type: 'text', text: 'older answer' },
      },
    ]);

    const run = store.get().chat.subagents['btw-page'];
    expect(run.items[0]).toMatchObject({
      kind: 'assistant',
      text: 'older answer',
    });
    expect(store.get().subagentView).toBeNull();
  });

  it('keeps a replayed btw card between historyLoad messages', () => {
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      loading: false,
      items: [],
      subagents: {},
    });
    const loadMeta = (seq: number) => ({
      'com.pegg/seq': seq,
      'com.pegg/historyLoad': true,
    });
    const replayWithLoad = (agentId: string) => ({
      ...replayMeta(agentId),
      'com.pegg/historyLoad': true,
    });
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'user_message_chunk',
        content: { type: 'text', text: 'before' },
        _meta: loadMeta(1),
      },
      {
        sessionUpdate: 'subagent',
        _meta: replayWithLoad('btw-mid'),
        status: 'running',
        title: 'mid question',
      },
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: replayWithLoad('btw-mid'),
        content: { type: 'text', text: 'mid answer' },
      },
      {
        sessionUpdate: 'subagent',
        _meta: replayWithLoad('btw-mid'),
        status: 'finished',
        title: 'mid question',
        rawOutput: 'mid answer',
      },
      {
        sessionUpdate: 'user_message_chunk',
        content: { type: 'text', text: 'after' },
        _meta: loadMeta(2),
      },
    ]);

    const items = store.get().chat.items;
    expect(items).toHaveLength(3);
    expect(items[0]).toMatchObject({ kind: 'user', text: 'before' });
    expect(items[1]).toMatchObject({ kind: 'subagent', agentId: 'btw-mid' });
    expect(items[2]).toMatchObject({ kind: 'user', text: 'after' });
    expect(store.get().subagentView).toBeNull();
  });

  it('preserves order when historyLoad and btw replay arrive in separate batches', () => {
    seed({
      acpId: 'acp-1',
      peggId: 'pegg-1',
      loading: false,
      items: [],
      subagents: {},
    });
    const loadMeta = (seq: number) => ({
      'com.pegg/seq': seq,
      'com.pegg/historyLoad': true,
    });
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'user_message_chunk',
        content: { type: 'text', text: 'before' },
        _meta: loadMeta(1),
      },
    ]);
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'subagent',
        _meta: { ...replayMeta('btw-split'), 'com.pegg/historyLoad': true },
        status: 'running',
        title: 'split question',
      },
      {
        sessionUpdate: 'agent_message_chunk',
        _meta: { ...replayMeta('btw-split'), 'com.pegg/historyLoad': true },
        content: { type: 'text', text: 'split answer' },
      },
      {
        sessionUpdate: 'subagent',
        _meta: { ...replayMeta('btw-split'), 'com.pegg/historyLoad': true },
        status: 'finished',
        title: 'split question',
        rawOutput: 'split answer',
      },
    ]);
    handleUpdates('acp-1', [
      {
        sessionUpdate: 'user_message_chunk',
        content: { type: 'text', text: 'after' },
        _meta: loadMeta(2),
      },
    ]);

    const items = store.get().chat.items;
    expect(items).toHaveLength(3);
    expect(items[0]).toMatchObject({ kind: 'user', text: 'before' });
    expect(items[1]).toMatchObject({ kind: 'subagent', agentId: 'btw-split' });
    expect(items[2]).toMatchObject({ kind: 'user', text: 'after' });
  });
});

describe('catalog actions', () => {
  it('delegates search parameters to the bridge', async () => {
    searchCatalog.mockResolvedValue({ items: [], nextCursor: 2 });

    const result = await runSearch('mcp', 'git', 'official,stdio', 10, 0);

    expect(searchCatalog).toHaveBeenCalledWith('mcp', 'git', 'official,stdio', 10, 0);
    expect(result.nextCursor).toBe(2);
  });

  it('toasts a restart notice when MCP install requests one', async () => {
    installCatalogMCP.mockResolvedValue({ name: 'github', restartRequired: true });

    const result = await installMCP('github', { GITHUB_TOKEN: 'x' }, {}, 'global');

    expect(installCatalogMCP).toHaveBeenCalledWith('github', { GITHUB_TOKEN: 'x' }, {}, 'global');
    expect(result.restartRequired).toBe(true);
    expect(store.get().toasts.some((toast) => toast.kind === 'warn')).toBe(true);
  });

  it('installs plugins and applies returned commands', async () => {
    installCatalogPlugin.mockResolvedValue({
      name: 'browser-use',
      commands: [{ name: 'browse', description: 'Open a browser' }],
    });

    await installPlugin('peggco/pegg-browser-use', 'browser-use');

    expect(installCatalogPlugin).toHaveBeenCalledWith('peggco/pegg-browser-use', 'browser-use');
    expect(store.get().chat.commands).toContainEqual({ name: 'browse', description: 'Open a browser' });
  });

  it('updates plugins and returns the new installed version', async () => {
    updateCatalogPlugin.mockResolvedValue({
      name: 'browser-use',
      installedVersion: '1.3.0',
    });

    const result = await updatePlugin('peggco/pegg-browser-use', 'browser-use');

    expect(updateCatalogPlugin).toHaveBeenCalledWith('peggco/pegg-browser-use', 'browser-use');
    expect(result.installedVersion).toBe('1.3.0');
  });
});

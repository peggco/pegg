import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { emptyChat } from '../state/chat';
import { initialState, store } from '../state/store';
import type {
  AskRequest,
  BootstrapInfo,
  PermissionRequest,
  Prefs,
  SelfUpdateStatus,
  SessionInfo,
  SessionListItem,
  SessionUpdate,
} from '../types';

type MethodHandler = (...args: any[]) => any;

const bridge = vi.hoisted(() => {
  type Listener = (payload: any) => void;

  const listeners = new Map<string, Set<Listener>>();
  const calls: Array<{ method: string; args: unknown[] }> = [];
  const handlers: Record<string, (...args: any[]) => any> = {};

  const on = (event: string, cb: Listener) => {
    let set = listeners.get(event);
    if (!set) {
      set = new Set<Listener>();
      listeners.set(event, set);
    }
    set.add(cb);
    return () => {
      set?.delete(cb);
    };
  };

  const onUpdate = (cb: (sessionId: string, updates: unknown[]) => void) =>
    on('acp:update', (raw) => {
      try {
        const payload = JSON.parse(String(raw)) as { sessionId: string; updates?: unknown[] };
        cb(payload.sessionId, payload.updates ?? []);
      } catch {
        return;
      }
    });

  const listen = {
    update: onUpdate,
    permission: on.bind(null, 'acp:permission'),
    ask: on.bind(null, 'acp:ask'),
    status: on.bind(null, 'acp:status'),
    loading: on.bind(null, 'acp:loading'),
    pendingClear: on.bind(null, 'acp:pending-clear'),
    sessionsChanged: on.bind(null, 'sessions:changed'),
    binaryProgress: on.bind(null, 'binary:progress'),
    desktopUpdate: on.bind(null, 'desktop:update'),
    fileDrop: on.bind(null, 'wails:file-drop'),
    desktopView: on.bind(null, 'desktop:view'),
    connectStatus: on.bind(null, 'connect:status'),
    teamStatus: on.bind(null, 'team:status'),
    peggStatus: on.bind(null, 'pegg:status'),
    peggLog: on.bind(null, 'pegg:log'),
  };

  const api = new Proxy(
    {},
    {
      get(_target, property) {
        if (typeof property !== 'string' || property === 'then') return undefined;
        return (...args: unknown[]) => {
          calls.push({ method: property, args });
          const handler = handlers[property];
          try {
            return Promise.resolve(handler ? handler(...args) : undefined);
          } catch (error) {
            return Promise.reject(error);
          }
        };
      },
    },
  );

  const emit = (event: string, payload: unknown) => {
    for (const listener of [...(listeners.get(event) ?? [])]) listener(payload);
  };

  return {
    api,
    calls,
    handlers,
    listen,
    emitUpdate(sessionId: string, updates: SessionUpdate[]) {
      emit('acp:update', JSON.stringify({ sessionId, updates }));
    },
    emitPermission(request: PermissionRequest) {
      emit('acp:permission', request);
    },
    emitAsk(request: AskRequest) {
      emit('acp:ask', request);
    },
    emitStatus(status: unknown) {
      emit('acp:status', status);
    },
    methodCalls(method: string) {
      return calls.filter((call) => call.method === method).map((call) => call.args);
    },
    reset() {
      calls.length = 0;
      for (const set of listeners.values()) set.clear();
      for (const key of Object.keys(handlers)) delete handlers[key];
    },
  };
});

vi.mock('../lib/bridge', () => ({
  api: bridge.api,
  hasWails: false,
  onUpdate: bridge.listen.update,
  onPermission: bridge.listen.permission,
  onAsk: bridge.listen.ask,
  onStatus: bridge.listen.status,
  onLoading: bridge.listen.loading,
  onPendingClear: bridge.listen.pendingClear,
  onSessionsChanged: bridge.listen.sessionsChanged,
  onBinaryProgress: bridge.listen.binaryProgress,
  onDesktopUpdate: bridge.listen.desktopUpdate,
  onFileDrop: bridge.listen.fileDrop,
  onDesktopView: bridge.listen.desktopView,
  onConnectStatus: bridge.listen.connectStatus,
  onTeamStatus: bridge.listen.teamStatus,
  onPeggStatus: bridge.listen.peggStatus,
  onPeggLog: bridge.listen.peggLog,
  offAll: () => undefined,
}));

const originalScrollIntoView = Element.prototype.scrollIntoView;
const originalScrollTo = Element.prototype.scrollTo;
const originalGetBoundingClientRect = Element.prototype.getBoundingClientRect;
const originalClientWidth = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientWidth');
const originalClientHeight = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientHeight');

beforeAll(() => {
  Element.prototype.getBoundingClientRect = function getBoundingClientRect() {
    return {
      x: 0,
      y: 0,
      top: 0,
      left: 0,
      right: 800,
      bottom: 600,
      width: 800,
      height: 600,
      toJSON: () => ({}),
    } as DOMRect;
  };
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true,
    get: () => 800,
  });
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    get: () => 600,
  });
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query.includes('prefers-color-scheme: dark') || query.includes('prefers-reduced-motion: reduce'),
    media: query,
    onchange: null,
    addListener: () => undefined,
    removeListener: () => undefined,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => false,
  }));
  vi.stubGlobal(
    'ResizeObserver',
    class ResizeObserverStub {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  vi.stubGlobal(
    'IntersectionObserver',
    class IntersectionObserverStub {
      root = null;
      rootMargin = '';
      thresholds = [];
      observe() {}
      unobserve() {}
      disconnect() {}
      takeRecords() {
        return [];
      }
    },
  );
  Element.prototype.scrollIntoView = () => undefined;
  (Element.prototype as unknown as { scrollTo: () => void }).scrollTo = () => undefined;
});

afterAll(() => {
  vi.unstubAllGlobals();
  Element.prototype.scrollIntoView = originalScrollIntoView;
  Element.prototype.scrollTo = originalScrollTo;
  Element.prototype.getBoundingClientRect = originalGetBoundingClientRect;
  if (originalClientWidth) {
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', originalClientWidth);
  }
  if (originalClientHeight) {
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', originalClientHeight);
  }
});

function idleUpdate(): SelfUpdateStatus {
  return {
    currentVersion: 'test',
    state: 'idle',
    available: false,
    supported: false,
    desktopAvailable: false,
    desktopReady: false,
    ready: false,
    progress: 0,
    agentAvailable: false,
    agentSupported: false,
    agentReady: false,
  };
}

function basePrefs(overrides: Partial<Prefs> = {}): Prefs {
  return {
    theme: 'dark',
    themeMode: 'dark',
    workspace: '/tmp/project',
    recents: [],
    binaryPath: '/usr/local/bin/pegg',
    autoDownload: true,
    sendOnEnter: true,
    fontScale: 1,
    sidebarCollapsed: false,
    sidebarWidth: 280,
    sidebarMode: 'sidebar',
    layoutMode: 'default',
    direction: 'ltr',
    chatHistoryMode: 'detailed',
    lastSession: '',
    window: {},
    ...overrides,
  };
}

function makeBoot(prefsOverrides: Partial<Prefs> = {}, overrides: Partial<BootstrapInfo> = {}): BootstrapInfo {
  return {
    platform: 'linux',
    arch: 'amd64',
    version: 'test',
    home: '/tmp/home',
    prefs: basePrefs(prefsOverrides),
    themes: [],
    binary: { found: true, path: '/usr/local/bin/pegg', version: 'test' },
    selfUpdate: idleUpdate(),
    defaultWorkspace: '/tmp/project',
    workspace: '/tmp/project',
    logPath: '/tmp/pegg.log',
    language: 'en',
    nativeTitlebar: false,
    ...overrides,
  };
}

function sessionItem(id: string, title: string): SessionListItem {
  const now = new Date().toISOString();
  return {
    id,
    title,
    projectDir: '/tmp/project',
    provider: 'openai',
    model: 'e2e-echo',
    mode: 'auto',
    createdAt: now,
    updatedAt: now,
  };
}

function sessionInfo(item: SessionListItem): SessionInfo {
  return {
    acpId: item.id,
    peggId: item.id,
    cwd: item.projectDir ?? '/tmp/project',
    title: item.title,
    mode: 'auto',
    provider: item.provider ?? 'openai',
    model: item.model ?? 'e2e-echo',
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function configureBridge(sessions: SessionListItem[]): void {
  const boot = makeBoot();
  bridge.handlers.Bootstrap = () => boot;
  bridge.handlers.ViewState = () => ({});
  bridge.handlers.SelfUpdateStatus = () => boot.selfUpdate;
  bridge.handlers.LoadSessionsPage = () => ({ sessions });
  bridge.handlers.SlashCommands = () => [];
  bridge.handlers.ListModels = () => ({
    models: [{ provider: 'openai', model: { id: 'e2e-echo', name: 'E2E Echo' } }],
    decisionModels: [],
  });
  bridge.handlers.LoadSession = (input: unknown) => {
    const { peggId } = input as { peggId: string };
    const item = sessions.find((session) => session.id === peggId) ?? sessions[0];
    return sessionInfo(item);
  };
  bridge.handlers.Log = () => undefined;
  bridge.handlers.ApplyWindowTheme = () => undefined;
  bridge.handlers.SendPrompt = () => ({ stopReason: 'end_turn' });
  bridge.handlers.RespondPermission = () => undefined;
  bridge.handlers.RespondAsk = () => undefined;
}

async function mountSession(
  options: {
    sessions?: SessionListItem[];
    sessionTitle?: string;
    handlers?: Record<string, MethodHandler>;
  } = {},
) {
  const sessions = options.sessions ?? [sessionItem('session-1', 'Demo session')];
  configureBridge(sessions);
  Object.assign(bridge.handlers, options.handlers ?? {});
  const view = render(<App />);
  const title = options.sessionTitle ?? sessions[0].title;
  await waitFor(() => expect(view.container.querySelector('.sidebar')).not.toBeNull());
  const sidebar = view.container.querySelector('.sidebar') as HTMLElement;
  const row = await within(sidebar).findByText(title);
  fireEvent.click(row);
  await waitFor(() => expect(view.container.querySelector('.thread-area')).not.toBeNull());
  await waitFor(() => expect(view.container.querySelector('.thread-status')).toBeNull());
  act(() => {
    bridge.emitStatus({ state: 'connected' });
  });
  return view;
}

function submitPrompt(container: HTMLElement, text: string): void {
  const editor = container.querySelector('.composer-input') as HTMLElement | null;
  expect(editor).not.toBeNull();
  editor!.textContent = text;
  fireEvent.input(editor!);
  fireEvent.keyDown(editor!, { key: 'Enter' });
}

function emitUpdates(sessionId: string, updates: SessionUpdate[]): void {
  act(() => {
    bridge.emitUpdate(sessionId, updates);
  });
}

function emitPermission(request: PermissionRequest): void {
  act(() => {
    bridge.emitPermission(request);
  });
}

function emitAsk(request: AskRequest): void {
  act(() => {
    bridge.emitAsk(request);
  });
}

beforeEach(() => {
  bridge.reset();
  window.localStorage.clear();
  store.set({
    ...initialState,
    chat: emptyChat(),
    prefs: { ...initialState.prefs },
    themes: [],
    sessions: [],
    models: [],
    decisionModels: [],
    toasts: [],
    boot: undefined,
    theme: undefined,
    desktopView: undefined,
    providerSetup: undefined,
    error: undefined,
  });
});

afterEach(() => {
  cleanup();
});

describe('desktop frontend E2E', () => {
  it('sends a prompt and streams markdown, plan/todo, bash and edit tool updates', async () => {
    const pendingSend = deferred<{ stopReason: string }>();
    const { container } = await mountSession({
      handlers: {
        SendPrompt: () => pendingSend.promise,
      },
    });

    submitPrompt(container, 'Explain this project');
    await waitFor(() => expect(bridge.methodCalls('SendPrompt')).toHaveLength(1));
    expect(bridge.methodCalls('SendPrompt')[0][0]).toEqual({
      sessionId: 'session-1',
      text: 'Explain this project',
      attachments: [],
    });
    await waitFor(() => expect(container.textContent).toContain('Explain this project'));

    emitUpdates('session-1', [
      {
        sessionUpdate: 'agent_message_chunk',
        messageId: 'msg-1',
        content: { type: 'text', text: 'Here is ' },
      },
    ]);
    await waitFor(() => expect(container.querySelector('.assistant-text')?.textContent).toContain('Here is'));

    emitUpdates('session-1', [
      {
        sessionUpdate: 'agent_message_chunk',
        messageId: 'msg-1',
        content: { type: 'text', text: '**the answer**.' },
      },
    ]);
    await waitFor(() => {
      const answer = container.querySelector('.assistant-text');
      expect(answer?.textContent?.trim()).toBe('Here is the answer.');
      expect(answer?.querySelector('strong')?.textContent).toBe('the answer');
    });
    expect(container.querySelectorAll('.msg-assistant')).toHaveLength(1);

    emitUpdates('session-1', [
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'todo-1',
        name: 'todowrite',
        title: 'todowrite',
        kind: 'think',
        status: 'in_progress',
        rawInput: {
          todos: [
            { title: 'Inspect code', status: 'completed' },
            { title: 'Write tests', status: 'in_progress' },
          ],
        },
      },
      {
        sessionUpdate: 'plan',
        entries: [
          { content: 'Inspect code', status: 'completed' },
          { content: 'Write tests', status: 'in_progress' },
        ],
      },
    ]);
    await waitFor(() => {
      const plan = container.querySelector('.plan-card');
      expect(plan?.textContent).toContain('Inspect code');
      expect(plan?.textContent).toContain('Write tests');
    });

    emitUpdates('session-1', [
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'bash-1',
        name: 'bash',
        title: 'bash: go test ./...',
        kind: 'execute',
        status: 'in_progress',
        rawInput: { command: 'go test ./...' },
      },
    ]);
    await waitFor(() => {
      const card = container.querySelector('.terminal-card');
      expect(card?.textContent).toContain('go test ./...');
    });

    emitUpdates('session-1', [
      {
        sessionUpdate: 'tool_call_update',
        toolCallId: 'bash-1',
        status: 'completed',
        rawOutput: 'stdout:\nok  example.com/demo\nExit code: 0\n',
      },
    ]);
    await waitFor(() => {
      const card = container.querySelector('.terminal-card');
      expect(card?.textContent).toContain('ok  example.com/demo');
      expect(card?.textContent).toContain('Exit code: 0');
    });

    emitUpdates('session-1', [
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'edit-1',
        name: 'edit',
        title: 'Edit main.go',
        kind: 'edit',
        status: 'pending',
        rawInput: { path: 'main.go' },
      },
      {
        sessionUpdate: 'tool_call_update',
        toolCallId: 'edit-1',
        status: 'completed',
        content: [
          {
            type: 'diff',
            diff: {
              path: 'main.go',
              oldText: 'old line\n',
              newText: 'new line\n',
            },
          },
        ],
      },
    ]);
    await waitFor(() => {
      const card = container.querySelector('.edit-card');
      expect(card?.textContent).toContain('Edit main.go');
      expect(card?.textContent).toContain('new line');
      expect(card?.querySelector('.diff-path')?.textContent).toContain('main.go');
    });

    emitUpdates('session-1', [{ sessionUpdate: 'run_state_update', _meta: { 'com.pegg/runState': 'finished' } }]);
    await act(async () => {
      pendingSend.resolve({ stopReason: 'end_turn' });
      await pendingSend.promise;
    });
    await waitFor(() => expect(container.querySelector('.send-btn.stop')).toBeNull());
    expect(container.querySelector('.assistant-text')?.textContent?.trim()).toBe('Here is the answer.');
  });

  it('handles permission approve/reject and ask-user answers', async () => {
    const { container } = await mountSession();

    emitPermission({
      requestId: 'perm-1',
      params: {
        sessionId: 'session-1',
        _meta: { 'com.pegg/question': 'Run go test?' },
        toolCall: { toolCallId: 'bash-1', title: 'bash: go test ./...', rawInput: { command: 'go test ./...' } },
        options: [
          { optionId: 'allow_once', name: 'Allow', kind: 'allow_once' },
          { optionId: 'reject_once', name: 'Reject', kind: 'reject_once' },
        ],
      },
    });
    await waitFor(() => expect(container.querySelector('.permission-card')).not.toBeNull());
    const allowCard = container.querySelector('.permission-card') as HTMLElement;
    expect(allowCard.textContent).toContain('Run go test?');
    fireEvent.click(within(allowCard).getByRole('button', { name: /Allow/ }));
    await waitFor(() =>
      expect(bridge.methodCalls('RespondPermission')).toEqual([['perm-1', 'allow_once']]),
    );
    await waitFor(() => expect(container.querySelector('.permission-card')).toBeNull());

    emitPermission({
      requestId: 'perm-2',
      params: {
        sessionId: 'session-1',
        _meta: { 'com.pegg/question': 'Delete temp files?' },
        toolCall: { toolCallId: 'bash-2', title: 'bash: rm -rf tmp', rawInput: { command: 'rm -rf tmp' } },
        options: [
          { optionId: 'allow_once', name: 'Allow', kind: 'allow_once' },
          { optionId: 'reject_once', name: 'Reject', kind: 'reject_once' },
        ],
      },
    });
    await waitFor(() => expect(container.querySelector('.permission-card')).not.toBeNull());
    const rejectCard = container.querySelector('.permission-card') as HTMLElement;
    fireEvent.click(within(rejectCard).getByRole('button', { name: /Reject/ }));
    await waitFor(() =>
      expect(bridge.methodCalls('RespondPermission')).toEqual([
        ['perm-1', 'allow_once'],
        ['perm-2', 'reject_once'],
      ]),
    );
    await waitFor(() => expect(container.querySelector('.permission-card')).toBeNull());

    emitAsk({
      requestId: 'ask-1',
      params: {
        sessionId: 'session-1',
        agentName: 'Explorer',
        questions: [
          { id: 'q1', question: 'Name this change?', type: 'text', required: true },
        ],
      },
    });
    await waitFor(() => expect(container.querySelector('.ask-panel')).not.toBeNull());
    expect(container.querySelector('.ask-panel')?.textContent).toContain('Name this change?');
    const input = container.querySelector('.ask-textarea') as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: 'Add E2E tests' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() =>
      expect(bridge.methodCalls('RespondAsk')).toEqual([['ask-1', { q1: 'Add E2E tests' }]]),
    );
    await waitFor(() => expect(container.querySelector('.ask-panel')).toBeNull());
    expect(container.querySelector('.composer-input')).not.toBeNull();
  });

  it('queues a follow-up while running, switches sessions, and opens the command palette', async () => {
    const pendingSend = deferred<{ stopReason: string }>();
    const sessions = [
      sessionItem('session-1', 'First session'),
      sessionItem('session-2', 'Second session'),
    ];
    const { container } = await mountSession({
      sessions,
      sessionTitle: 'First session',
      handlers: {
        SendPrompt: () => pendingSend.promise,
        QueueAdd: (input: unknown) => {
          const { text } = input as { text: string };
          return { queue: [{ id: 'q-1', text }] };
        },
        QueueSendNow: () => ({ queue: [] }),
      },
    });

    submitPrompt(container, 'Start a long task');
    await waitFor(() => expect(bridge.methodCalls('SendPrompt')).toHaveLength(1));
    expect(bridge.methodCalls('SendPrompt')[0][0]).toMatchObject({
      sessionId: 'session-1',
      text: 'Start a long task',
      attachments: [],
    });

    submitPrompt(container, 'Follow-up task');
    await waitFor(() => expect(bridge.methodCalls('QueueAdd')).toHaveLength(1));
    expect(bridge.methodCalls('QueueAdd')[0][0]).toEqual({
      sessionId: 'session-1',
      text: 'Follow-up task',
      attachments: [],
    });
    await waitFor(() => {
      const strip = container.querySelector('.queue-strip');
      expect(strip?.textContent).toContain('Queued (1)');
      expect(strip?.textContent).toContain('Follow-up task');
    });

    const queueMain = container.querySelector('.queue-item-main') as HTMLButtonElement;
    fireEvent.click(queueMain);
    await waitFor(() => expect(container.querySelector('.queue-action')).not.toBeNull());
    const sendNow = Array.from(container.querySelectorAll<HTMLButtonElement>('.queue-action')).find((button) =>
      button.textContent?.includes('Send now'),
    );
    expect(sendNow).toBeTruthy();
    fireEvent.click(sendNow as HTMLButtonElement);
    await waitFor(() =>
      expect(bridge.methodCalls('QueueSendNow')).toEqual([[{ sessionId: 'session-1', id: 'q-1' }]]),
    );
    await waitFor(() => expect(container.querySelector('.queue-strip')).toBeNull());

    await act(async () => {
      pendingSend.resolve({ stopReason: 'end_turn' });
      await pendingSend.promise;
    });
    await waitFor(() => expect(container.querySelector('.send-btn.stop')).toBeNull());

    const sidebar = container.querySelector('.sidebar') as HTMLElement;
    fireEvent.click(within(sidebar).getByText('Second session'));
    await waitFor(() => expect(bridge.methodCalls('LoadSession')).toHaveLength(2));
    expect(bridge.methodCalls('LoadSession')[1][0]).toMatchObject({ peggId: 'session-2' });

    fireEvent.keyDown(window, { key: 'k', ctrlKey: true });
    const palette = await screen.findByRole('dialog', { name: 'Command palette' });
    expect(palette).not.toBeNull();
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Command palette' })).toBeNull());
  });
});

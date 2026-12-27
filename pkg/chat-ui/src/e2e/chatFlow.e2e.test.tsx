import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { applyUpdate, appendUser, initialState, type ChatState, type PendingPermission, type PendingQuestion } from '../state';
import type { SessionUpdate } from '../types';
import { App } from '../webview/App';
import { setHost } from '../webview/host';

const postMessage = vi.fn();

function baseState(overrides: Partial<ChatState> = {}): ChatState {
  return {
    ...initialState(),
    acpSessionId: 'session-1',
    peggSessionId: 'pegg-1',
    title: 'E2E session',
    mode: 'auto',
    provider: 'e2e',
    model: 'e2e-echo',
    connected: true,
    historySupported: true,
    commands: [{ name: 'review', description: 'Review changes' }],
    ...overrides,
  };
}

function apply(state: ChatState, updates: SessionUpdate[]): ChatState {
  return updates.reduce((next, update) => applyUpdate(next, update), state);
}

function pushState(state: ChatState, historyMode: 'compact' | 'detailed' = 'detailed'): void {
  act(() => {
    window.dispatchEvent(
      new MessageEvent('message', {
        data: {
          type: 'state',
          state,
          settings: { sendOnEnter: 'enter', defaultMode: 'auto', historyMode },
        },
      }),
    );
  });
}

beforeEach(() => {
  postMessage.mockReset();
  setHost({ postMessage });
  Element.prototype.scrollIntoView = () => undefined;
});

afterEach(() => {
  cleanup();
});

describe('shared chat-ui E2E', () => {
  it('streams markdown, renders tool/diff/plan updates, and sends prompts', () => {
    const { container } = render(<App />);
    expect(postMessage).toHaveBeenCalledWith({ type: 'ready' });

    let state = appendUser(baseState(), 'Explain the project');
    state = apply(state, [
      {
        sessionUpdate: 'agent_message_chunk',
        messageId: 'assistant-1',
        content: { type: 'text', text: 'Answer: ' },
      },
      {
        sessionUpdate: 'agent_message_chunk',
        messageId: 'assistant-1',
        content: { type: 'text', text: '**bold**' },
      },
      {
        sessionUpdate: 'agent_message_chunk',
        messageId: 'assistant-1',
        content: { type: 'text', text: ' done' },
      },
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'edit-1',
        name: 'edit',
        title: 'Edit main.go',
        kind: 'edit',
        status: 'in_progress',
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
              oldText: 'const a = 1\n',
              newText: 'const a = 2\n',
            },
          },
        ],
      },
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'bash-1',
        name: 'bash',
        title: 'bash: go test ./...',
        kind: 'execute',
        status: 'in_progress',
        rawInput: { command: 'go test ./...' },
      },
      {
        sessionUpdate: 'tool_call_update',
        toolCallId: 'bash-1',
        status: 'completed',
        rawOutput: 'stdout:\nok  github.com/peggco/pegg\nExit code: 0\n',
      },
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'todo-1',
        name: 'todowrite',
        title: 'todowrite',
        status: 'in_progress',
        rawInput: {
          todos: [
            { title: 'Inspect', status: 'completed' },
            { title: 'Write tests', status: 'in_progress' },
          ],
        },
      },
      {
        sessionUpdate: 'tool_call_update',
        toolCallId: 'todo-1',
        status: 'completed',
      },
      {
        sessionUpdate: 'plan',
        entries: [
          { content: 'Inspect', status: 'completed' },
          { content: 'Write tests', status: 'in_progress' },
        ],
      },
    ]);

    pushState(state);

    const markdown = container.querySelector('.message-body.markdown');
    expect(markdown?.textContent?.trim()).toBe('Answer: bold done');
    expect(markdown?.querySelector('strong')?.textContent).toBe('bold');

    const diff = container.querySelector('.diff');
    expect(diff?.querySelector('.diff-path')?.textContent).toContain('main.go');
    expect(diff?.textContent).toContain('const a = 2');

    const bash = container.querySelector('.bash-card');
    expect(bash?.textContent).toContain('go test ./...');
    expect(bash?.textContent).toContain('ok  github.com/peggco/pegg');

    const plan = container.querySelector('.inline-plan');
    expect(plan?.textContent).toContain('Inspect');
    expect(plan?.textContent).toContain('Write tests');

    postMessage.mockClear();
    const textarea = container.querySelector('textarea') as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: 'Run tests' } });
    fireEvent.keyDown(textarea, { key: 'Enter' });
    expect(postMessage).toHaveBeenCalledWith({ type: 'send', text: 'Run tests' });
  });

  it('shows active work and streams shell output until completion', () => {
    const { container } = render(<App />);

    let state = apply(baseState({ running: true }), [
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'shell-1',
        name: 'bash',
        title: 'bash: go test ./...',
        kind: 'execute',
        status: 'in_progress',
        rawInput: { command: 'go test ./...' },
        rawOutput: 'starting\n',
      },
    ]);
    pushState(state);

    const pill = container.querySelector('.active-work-pill');
    expect(pill?.textContent).toContain('1 shell');
    fireEvent.click(pill as HTMLButtonElement);
    expect(container.querySelector('.active-work-modal')).not.toBeNull();

    const shellRow = Array.from(container.querySelectorAll<HTMLButtonElement>('.active-work-row')).find((button) =>
      button.textContent?.includes('go test ./...'),
    );
    expect(shellRow).toBeTruthy();
    fireEvent.click(shellRow as HTMLButtonElement);

    const detail = container.querySelector('.active-work-shell-modal');
    expect(detail?.textContent).toContain('go test ./...');
    expect(detail?.textContent).toContain('starting');

    state = apply(state, [
      {
        sessionUpdate: 'tool_call',
        toolCallId: 'shell-1',
        name: 'bash',
        title: 'bash: go test ./...',
        kind: 'execute',
        status: 'in_progress',
        rawOutput: 'starting\nstreamed line\n',
      },
    ]);
    pushState(state);
    expect(container.querySelector('.active-work-output')?.textContent).toContain('streamed line');

    state = apply(state, [
      {
        sessionUpdate: 'tool_call_update',
        toolCallId: 'shell-1',
        status: 'completed',
        rawOutput: 'done\n',
      },
    ]);
    pushState({ ...state, running: false });
    expect(container.querySelector('.active-work-pill')).toBeNull();
  });

  it('handles permission replies and ask-user answers', () => {
    const { container } = render(<App />);

    const allowPermission: PendingPermission = {
      kind: 'permission',
      id: 'perm-1',
      question: 'Allow running go test?',
      options: [
        { optionId: 'allow_once', name: 'Allow', kind: 'allow_once' },
        { optionId: 'reject_once', name: 'Reject', kind: 'reject_once' },
      ],
    };
    pushState(baseState({ pending: [allowPermission] }));
    expect(container.querySelector('.interaction-title')?.textContent).toBe('Permission required');
    expect(container.querySelector('.interaction-question')?.textContent).toBe('Allow running go test?');

    postMessage.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'Allow' }));
    expect(postMessage).toHaveBeenCalledWith({
      type: 'permissionResponse',
      id: 'perm-1',
      optionId: 'allow_once',
    });

    const rejectPermission: PendingPermission = {
      kind: 'permission',
      id: 'perm-2',
      question: 'Allow deleting files?',
      options: [
        { optionId: 'allow_once', name: 'Allow', kind: 'allow_once' },
        { optionId: 'reject_once', name: 'Reject', kind: 'reject_once' },
      ],
    };
    pushState(baseState({ pending: [rejectPermission] }));
    postMessage.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
    expect(postMessage).toHaveBeenCalledWith({
      type: 'permissionResponse',
      id: 'perm-2',
      optionId: 'reject_once',
    });

    const ask: PendingQuestion = {
      kind: 'question',
      id: 'ask-1',
      agentName: 'Explorer',
      questions: [
        { id: 'q1', question: 'Your name?', type: 'text' },
        { id: 'q2', question: 'Pick one', type: 'select', options: ['A', 'B'] },
      ],
      answers: {},
    };
    pushState(baseState({ pending: [ask] }));
    expect(container.querySelector('.interaction-title')?.textContent).toBe('Explorer asks');
    expect(container.textContent).toContain('Your name?');
    expect(container.textContent).toContain('Pick one');

    const input = container.querySelector('.question input') as HTMLInputElement;
    fireEvent.change(input, { target: { value: 'Pegg' } });
    const select = container.querySelector('.question select') as HTMLSelectElement;
    fireEvent.change(select, { target: { value: 'A' } });
    postMessage.mockClear();
    fireEvent.click(container.querySelector('.interaction-actions button.primary') as HTMLButtonElement);
    expect(postMessage).toHaveBeenCalledWith({
      type: 'questionResponse',
      id: 'ask-1',
      answers: { q1: 'Pegg', q2: 'A' },
    });
  });

  it('handles stop, queue actions, revert panel, and message actions', () => {
    const { container } = render(<App />);

    pushState(
      baseState({
        running: true,
        queue: [
          { id: 'q1', text: 'Later one' },
          { id: 'q2', text: 'Later two' },
        ],
      }),
    );
    postMessage.mockClear();
    expect(container.querySelectorAll('.queue-item')).toHaveLength(2);
    expect(container.querySelector('.queue-strip')?.textContent).toContain('Later one');

    fireEvent.click(container.querySelector('button[title="Stop"]') as HTMLButtonElement);
    expect(postMessage).toHaveBeenCalledWith({ type: 'stop' });

    fireEvent.click(container.querySelectorAll<HTMLButtonElement>('.queue-item-main')[0]);
    let actions = Array.from(container.querySelectorAll<HTMLButtonElement>('.queue-action'));
    expect(actions.map((button) => button.textContent)).toEqual(['Send now', 'Cancel & edit']);
    fireEvent.click(actions[0]);
    expect(postMessage).toHaveBeenCalledWith({ type: 'queueSendNow', id: 'q1' });

    fireEvent.click(container.querySelectorAll<HTMLButtonElement>('.queue-item-main')[1]);
    actions = Array.from(container.querySelectorAll<HTMLButtonElement>('.queue-action'));
    expect(actions.map((button) => button.textContent)).toEqual(['Send now', 'Cancel & edit']);
    fireEvent.click(actions[1]);
    expect(postMessage).toHaveBeenCalledWith({ type: 'queueCancel', id: 'q2' });

    pushState(
      baseState({
        historySupported: true,
        revert: {
          action: 'reverted',
          revertId: 'snap-1',
          files: [{ path: 'main.go', op: 'modify', status: 'restored', additions: 2, deletions: 1 }],
        },
      }),
    );
    const panel = container.querySelector('.revert-panel');
    expect(panel?.textContent).toContain('main.go');
    expect(panel?.textContent).toContain('+2');
    expect(panel?.textContent).toContain('-1');
    postMessage.mockClear();
    fireEvent.click(container.querySelector('.revert-undo') as HTMLButtonElement);
    expect(postMessage).toHaveBeenCalledWith({ type: 'undoRevert', snapshotId: 'snap-1' });

    pushState(appendUser(baseState({ historySupported: true }), 'Please revert me'));
    const body = container.querySelector('.message-body.clickable') as HTMLElement;
    fireEvent.click(body);
    expect(container.querySelector('.message-menu')).not.toBeNull();
    let menuButtons = Array.from(container.querySelectorAll<HTMLButtonElement>('.message-menu-item'));
    const forkButton = menuButtons.find((button) => button.textContent?.includes('Fork from here'));
    expect(forkButton).toBeTruthy();
    fireEvent.click(forkButton as HTMLButtonElement);
    expect(postMessage).toHaveBeenCalledWith({ type: 'forkMessage', id: 'user-1' });

    postMessage.mockClear();
    fireEvent.click(container.querySelector('.message-body.clickable') as HTMLElement);
    menuButtons = Array.from(container.querySelectorAll<HTMLButtonElement>('.message-menu-item'));
    const revertButton = menuButtons.find((button) => button.textContent?.includes('Revert to here'));
    expect(revertButton).toBeTruthy();
    fireEvent.click(revertButton as HTMLButtonElement);
    expect(postMessage).toHaveBeenCalledWith({ type: 'revertMessage', id: 'user-1' });
  });
});

import { act, fireEvent, render } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { setHost } from './host';
import { appendUser, initialState, type ChatState } from '../state';

const postMessage = vi.fn();

function session(...prompts: string[]): ChatState {
  let state: ChatState = { ...initialState(), acpSessionId: 'session-1', peggSessionId: 'pegg-1' };
  for (const prompt of prompts) state = appendUser(state, prompt);
  return state;
}

function historyState(): ChatState {
  const state = session();
  return {
    ...state,
    items: [
      { kind: 'user', id: 'u1', text: 'run it', createdAt: 1 },
      { kind: 'reasoning', id: 'r1', text: 'thinking about it', createdAt: 2 },
      {
        kind: 'tool',
        id: 't1',
        createdAt: 3,
        tool: {
          id: 't1',
          name: 'bash',
          title: 'bash: echo hi',
          kind: 'execute',
          status: 'completed',
          input: { command: 'echo hi' },
          output: 'stdout:\nhi\nExit code: 0\n',
        },
      },
      { kind: 'assistant', id: 'a1', text: 'done', createdAt: 4 },
    ],
  };
}

function pushState(state: ChatState, historyMode: 'compact' | 'detailed' = 'compact') {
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

function mount() {
  const { container } = render(<App />);
  return { container, textarea: container.querySelector('textarea') as HTMLTextAreaElement };
}

describe('chat-ui prompt history', () => {
  beforeEach(() => {
    postMessage.mockClear();
    setHost({ postMessage });
    Element.prototype.scrollIntoView = () => undefined;
  });

  it('recalls and walks prompts with the arrow keys', () => {
    const { textarea } = mount();
    pushState(session('first', 'second'));

    fireEvent.keyDown(textarea, { key: 'ArrowUp' });
    expect(textarea.value).toBe('second');

    fireEvent.keyDown(textarea, { key: 'ArrowUp' });
    expect(textarea.value).toBe('first');

    fireEvent.keyDown(textarea, { key: 'ArrowDown' });
    expect(textarea.value).toBe('second');

    fireEvent.keyDown(textarea, { key: 'ArrowDown' });
    expect(textarea.value).toBe('');
  });

  it('adds sent prompts to the history', () => {
    const { textarea } = mount();
    pushState(session('first'));

    fireEvent.change(textarea, { target: { value: 'second' } });
    fireEvent.keyDown(textarea, { key: 'Enter' });

    expect(postMessage).toHaveBeenCalledWith({ type: 'send', text: 'second' });

    fireEvent.keyDown(textarea, { key: 'ArrowUp' });
    expect(textarea.value).toBe('second');
    fireEvent.keyDown(textarea, { key: 'ArrowUp' });
    expect(textarea.value).toBe('first');
  });

  it('leaves suggestion navigation in control of the arrows', () => {
    const { container, textarea } = mount();
    pushState(session('previous'));

    fireEvent.change(textarea, { target: { value: '/' } });
    fireEvent.change(textarea, { target: { value: '/r' } });
    fireEvent.change(textarea, { target: { value: '/re' } });
    fireEvent.change(textarea, { target: { value: '/rev' } });
    expect(container.querySelector('.suggestions-popup')).not.toBeNull();

    fireEvent.keyDown(textarea, { key: 'ArrowUp' });
    expect(textarea.value).toBe('/rev');
  });

  it('groups activity rows in compact mode and expands them', () => {
    const { container } = mount();
    pushState(historyState(), 'compact');

    expect(container.querySelectorAll('.activity')).toHaveLength(1);
    expect(container.querySelector('.activity-summary')?.textContent).toBe('Ran 1 command');
    expect(container.querySelector('.activity-row')).toBeNull();

    fireEvent.click(container.querySelector('.activity-head')!);
    const rows = container.querySelectorAll('.activity-row');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('thinking about it');
    expect(rows[1].textContent).toContain('echo hi');

    fireEvent.click(rows[0]);
    expect(container.querySelector('.activity-detail-reasoning')?.textContent).toBe('thinking about it');
    fireEvent.click(rows[1]);
    expect(container.querySelector('.activity-detail .bash-card')).not.toBeNull();
  });

  it('renders inline reasoning and tool cards in detailed mode', () => {
    const { container } = mount();
    pushState(historyState(), 'detailed');

    expect(container.querySelector('.activity')).toBeNull();
    expect(container.querySelector('.reasoning')).not.toBeNull();
    expect(container.querySelector('.bash-card')).not.toBeNull();
  });

  it('shows warning notices inline and as toast notifications', () => {
    const { container } = mount();
    const state: ChatState = {
      ...session('hi'),
      items: [
        ...session('hi').items,
        {
          kind: 'notice',
          id: 'notice-1',
          text: 'Agent warning: Request failed (attempt 1) — retrying in 1s',
          level: 'warn',
          createdAt: 2,
          key: 'agent-retry',
        },
      ],
    };
    pushState(state, 'detailed');

    const toast = container.querySelector('.notice-toast.warn');
    expect(toast).not.toBeNull();
    expect(toast?.textContent).toContain('retrying in 1s');
    const inline = container.querySelector('.messages .notice.warn');
    expect(inline?.textContent).toContain('retrying in 1s');
    expect(container.querySelector('.composer-error')).toBeNull();
  });

  it('shows notice items as dismissible toast notifications', () => {
    const { container } = mount();
    const state: ChatState = {
      ...session('change files'),
      items: [
        ...session('change files').items,
        {
          kind: 'notice',
          id: 'notice-1',
          text: 'Request failed: connection reset — retrying in 10s',
          level: 'error',
          createdAt: Date.now(),
        },
      ],
    };
    pushState(state, 'detailed');

    const toast = container.querySelector('.notice-toast.error');
    expect(toast).not.toBeNull();
    expect(toast?.textContent).toContain('connection reset');
    expect(container.querySelector('.composer-error')).toBeNull();

    fireEvent.click(container.querySelector('.notice-toast-close')!);
    expect(container.querySelector('.notice-toast')).toBeNull();
  });

  it('shows reverted changes above the composer and requests undo revert', () => {
    const { container } = mount();
    const state: ChatState = {
      ...session('change files'),
      revert: {
        action: 'reverted',
        revertId: 'snap-1',
        files: [
          { path: 'main.go', op: 'modify', status: 'restored', additions: 3, deletions: 1 },
          { path: 'old.txt', op: 'delete', status: 'restored', additions: 0, deletions: 2 },
        ],
      },
    };
    postMessage.mockClear();
    pushState(state, 'detailed');

    const panel = container.querySelector('.revert-panel');
    expect(panel).not.toBeNull();
    expect(panel?.textContent).toContain('main.go');
    expect(panel?.textContent).toContain('+3');
    expect(panel?.textContent).toContain('-1');
    expect(container.querySelector('.revert-total')?.textContent).toBe('+3-3');

    fireEvent.click(container.querySelector('.revert-undo')!);
    expect(postMessage).toHaveBeenCalledWith({ type: 'undoRevert', snapshotId: 'snap-1' });
  });

  it('pins slash commands above skills in the command picker', () => {
    const { container, textarea } = mount();
    const commandMeta = {
      'com.pegg/command': true,
      'com.pegg/source': 'builtin',
      'com.pegg/requiresSession': true,
      'com.pegg/allowIdle': true,
      'com.pegg/allowRunning': true,
    };
    pushState({
      ...session(),
      commands: [
        { name: 'alpha-skill', description: 'Skill' },
        { name: 'zeta', description: 'Built-in command', _meta: commandMeta },
      ],
    });

    fireEvent.change(textarea, { target: { value: '/' } });
    const labels = Array.from(container.querySelectorAll('.suggestion-name')).map(
      (node) => node.textContent,
    );
    expect(labels).toEqual(['/zeta', '/alpha-skill']);
  });

  it('dispatches marked slash commands without sending a normal prompt', () => {
    const { textarea } = mount();
    const commandMeta = {
      'com.pegg/command': true,
      'com.pegg/source': 'builtin',
      'com.pegg/requiresSession': true,
      'com.pegg/allowIdle': true,
      'com.pegg/allowRunning': true,
    };
    pushState({
      ...session(),
      commands: [
        { name: 'rename', description: 'Rename session', _meta: commandMeta },
        { name: 'review', description: 'Review skill' },
      ],
    });

    fireEvent.change(textarea, { target: { value: '/rename New title' } });
    fireEvent.keyDown(textarea, { key: 'Enter' });

    expect(postMessage).toHaveBeenCalledWith({
      type: 'runCommand',
      name: 'rename',
      args: 'New title',
    });
    expect(postMessage).not.toHaveBeenCalledWith(expect.objectContaining({ type: 'send' }));
    expect(textarea.value).toBe('');
  });

  it('keeps unmarked skill commands on the normal prompt path', () => {
    const { textarea } = mount();
    pushState({
      ...session(),
      commands: [{ name: 'review', description: 'Review skill' }],
    });

    fireEvent.change(textarea, { target: { value: '/review fix this' } });
    fireEvent.keyDown(textarea, { key: 'Enter' });

    expect(postMessage).toHaveBeenCalledWith({ type: 'send', text: '/review fix this' });
  });

  it('auto-opens a btw subagent transcript once and returns to main on back', () => {
    const { container } = mount();
    const btwState: ChatState = {
      ...session(),
      items: [
        { kind: 'user', id: 'u1', text: 'main question', createdAt: 1 },
        {
          kind: 'subagent',
          id: 'subagent-btw-1',
          agentId: 'btw-1',
          agentName: 'btw',
          status: 'running',
          task: 'side question',
          createdAt: 2,
        },
        {
          kind: 'assistant',
          id: 'a-btw-1',
          text: 'btw answer',
          agentId: 'btw-1',
          agentName: 'btw',
          createdAt: 3,
        },
      ],
    };

    pushState(btwState, 'detailed');

    expect(container.querySelector('.agent-view-bar')).not.toBeNull();
    expect(container.querySelector('.agent-view-name')?.textContent).toBe('btw');
    expect(container.querySelector('.messages')?.textContent).toContain('btw answer');
    expect(container.querySelector('.messages')?.textContent).not.toContain('main question');

    fireEvent.click(container.querySelector('.agent-back')!);

    expect(container.querySelector('.agent-view-bar')).toBeNull();
    expect(container.querySelector('.messages')?.textContent).toContain('main question');
  });

  it('does not auto-open the same btw subagent again on later updates', () => {
    const { container } = mount();
    const btwState: ChatState = {
      ...session(),
      items: [
        { kind: 'user', id: 'u1', text: 'main question', createdAt: 1 },
        {
          kind: 'subagent',
          id: 'subagent-btw-1',
          agentId: 'btw-1',
          agentName: 'btw',
          status: 'running',
          task: 'side question',
          createdAt: 2,
        },
      ],
    };
    pushState(btwState, 'detailed');
    expect(container.querySelector('.agent-view-bar')).not.toBeNull();

    fireEvent.click(container.querySelector('.agent-back')!);
    expect(container.querySelector('.agent-view-bar')).toBeNull();

    pushState(
      {
        ...btwState,
        items: btwState.items.map((item) =>
          item.kind === 'subagent' ? { ...item, status: 'finished' } : item,
        ),
      },
      'detailed',
    );
    expect(container.querySelector('.agent-view-bar')).toBeNull();

    pushState(
      {
        ...btwState,
        items: [
          ...btwState.items,
          {
            kind: 'subagent',
            id: 'subagent-btw-2',
            agentId: 'btw-2',
            agentName: 'btw',
            status: 'running',
            task: 'second side question',
            createdAt: 4,
          },
        ],
      },
      'detailed',
    );
    expect(container.querySelector('.agent-view-bar')).not.toBeNull();
    expect(container.querySelector('.agent-view-task')?.textContent).toBe('second side question');
  });

  it('does not auto-open replayed btw cards but still opens them on click', () => {
    const { container } = mount();
    pushState(
      {
        ...session(),
        items: [
          { kind: 'user', id: 'u1', text: 'main question', createdAt: 1 },
          {
            kind: 'subagent',
            id: 'subagent-btw-history',
            agentId: 'btw-history',
            agentName: 'btw',
            status: 'finished',
            task: 'past side question',
            output: 'past side answer',
            historyReplay: true,
            createdAt: 2,
          },
          {
            kind: 'assistant',
            id: 'a-history',
            text: 'past side answer',
            agentId: 'btw-history',
            agentName: 'btw',
            createdAt: 3,
          },
        ],
      },
      'detailed',
    );

    expect(container.querySelector('.agent-view-bar')).toBeNull();
    expect(container.querySelector('.messages')?.textContent).toContain('main question');

    const card = container.querySelector('.subagent-card .subagent-head');
    expect(card).not.toBeNull();
    fireEvent.click(card!);

    expect(container.querySelector('.agent-view-bar')).not.toBeNull();
    expect(container.querySelector('.agent-view-name')?.textContent).toBe('btw');
    expect(container.querySelector('.messages')?.textContent).toContain('past side answer');
    expect(container.querySelector('.messages')?.textContent).not.toContain('main question');
  });

  it('still auto-opens a later live btw after replayed history', () => {
    const { container } = mount();
    const replayState: ChatState = {
      ...session(),
      items: [
        { kind: 'user', id: 'u1', text: 'main question', createdAt: 1 },
        {
          kind: 'subagent',
          id: 'subagent-btw-history',
          agentId: 'btw-history',
          agentName: 'btw',
          status: 'finished',
          task: 'past side question',
          output: 'past side answer',
          historyReplay: true,
          createdAt: 2,
        },
      ],
    };
    pushState(replayState, 'detailed');
    expect(container.querySelector('.agent-view-bar')).toBeNull();

    pushState(
      {
        ...replayState,
        items: [
          ...replayState.items,
          {
            kind: 'subagent',
            id: 'subagent-btw-live',
            agentId: 'btw-live',
            agentName: 'btw',
            status: 'running',
            task: 'live side question',
            createdAt: 4,
          },
        ],
      },
      'detailed',
    );

    expect(container.querySelector('.agent-view-bar')).not.toBeNull();
    expect(container.querySelector('.agent-view-task')?.textContent).toBe('live side question');
  });
});

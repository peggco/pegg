import { act, fireEvent, render } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { ActiveWork } from './ActiveWork';
import { emptyChat, type ChatItem, type ChatState } from '../state/chat';
import { store } from '../state/store';

function shell(id: string, title: string, command: string): Extract<ChatItem, { kind: 'tool' }> {
  return {
    kind: 'tool',
    id,
    createdAt: 1,
    tool: {
      id,
      name: 'bash',
      title,
      kind: 'execute',
      status: 'in_progress',
      input: { command },
      output: 'hello\n',
    },
  };
}

function task(): Extract<ChatItem, { kind: 'tool' }> {
  return {
    kind: 'tool',
    id: 't1',
    createdAt: 2,
    tool: {
      id: 't1',
      name: 'task',
      title: 'task: explorer',
      kind: 'think',
      status: 'in_progress',
      task: {
        name: 'explorer',
        type: 'explorer',
        prompt: 'find it',
        background: false,
        status: 'running',
        agentId: 'sub-1',
        activity: 'Reading auth.go',
      },
    },
  };
}

function seed(chat: Partial<ChatState> = {}): void {
  store.set({ language: 'en', subagentView: null, chat: { ...emptyChat(), ...chat } });
}

beforeEach(() => {
  seed();
});

describe('ActiveWork', () => {
  it('shows counts, streams shell output, and opens the task transcript', () => {
    seed({
      running: true,
      items: [shell('s1', 'bash: echo hello', 'echo hello'), task()],
      subagents: {
        'sub-1': { agentId: 'sub-1', agentName: 'explorer', status: 'running', items: [], counter: 0 },
      },
    });
    const { container, getByText } = render(<ActiveWork />);
    expect(getByText('1 subagent · 1 shell')).toBeTruthy();

    fireEvent.click(getByText('1 subagent · 1 shell'));
    expect(getByText('Active work')).toBeTruthy();
    expect(getByText(/Reading auth\.go/)).toBeTruthy();

    fireEvent.click(getByText('echo hello'));
    expect(container.querySelector('.active-work-shell-modal.terminal-card')).toBeTruthy();
    expect(getByText('running')).toBeTruthy();
    expect(container.querySelector('.active-work-output')?.textContent).toContain('hello');

    act(() => {
      store.set((state) => ({
        chat: {
          ...state.chat,
          items: [
            {
              ...shell('s1', 'bash: echo hello', 'echo hello'),
              tool: { ...shell('s1', 'bash: echo hello', 'echo hello').tool, output: 'hello\nsecond line\n' },
            },
            task(),
          ],
        },
      }));
    });
    expect(container.querySelector('.active-work-output')?.textContent).toContain('second line');

    fireEvent.click(getByText('← Back'));
    fireEvent.click(getByText('explorer'));
    expect(store.get().subagentView).toBe('sub-1');
    expect(container.querySelector('.active-work-modal')).toBeNull();
  });

  it('hides when nothing is running', () => {
    const done = shell('s1', 'bash: echo hi', 'echo hi');
    done.tool.status = 'completed';
    seed({ items: [done] });
    const { container } = render(<ActiveWork />);
    expect(container.querySelector('.active-work-pill')).toBeNull();
  });
});

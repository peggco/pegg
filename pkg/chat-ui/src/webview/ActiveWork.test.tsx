import { fireEvent, render } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ActiveWorkControl } from './ActiveWork';
import { initialState, type ChatItem, type ChatState } from '../state';

function workState(items: ChatItem[]): ChatState {
  return { ...initialState(), items };
}

function shellItem(): Extract<ChatItem, { kind: 'tool' }> {
  return {
    kind: 'tool',
    id: 's1',
    createdAt: 1,
    tool: {
      id: 's1',
      name: 'bash',
      title: 'bash: echo hello',
      kind: 'execute',
      status: 'in_progress',
      input: { command: 'echo hello' },
      output: 'hello\n',
    },
  };
}

function taskItem(): Extract<ChatItem, { kind: 'tool' }> {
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

describe('ActiveWorkControl', () => {
  it('shows counts, opens the shell detail with streaming output, and opens task chats', () => {
    const onOpenTask = vi.fn();
    const { container, getByText, rerender } = render(
      <ActiveWorkControl state={workState([shellItem(), taskItem()])} onOpenTask={onOpenTask} />,
    );
    const pill = getByText('1 subagent · 1 shell');
    fireEvent.click(pill);
    expect(getByText('Active work')).toBeTruthy();
    expect(getByText('echo hello')).toBeTruthy();
    expect(getByText('explorer')).toBeTruthy();

    fireEvent.click(getByText('echo hello'));
    expect(container.querySelector('.active-work-shell-modal.bash-card')).toBeTruthy();
    expect(getByText('echo hello')).toBeTruthy();
    expect(getByText('running')).toBeTruthy();
    expect(container.querySelector('.active-work-output')?.textContent).toContain('hello');

    const next = shellItem();
    next.tool.output = 'hello\nstreamed line\n';
    rerender(<ActiveWorkControl state={workState([next, taskItem()])} onOpenTask={onOpenTask} />);
    expect(container.querySelector('.active-work-output')?.textContent).toContain('streamed line');

    fireEvent.click(getByText('← Back'));
    fireEvent.click(getByText('explorer'));
    expect(onOpenTask).toHaveBeenCalledWith('sub-1', 'explorer');
    expect(container.querySelector('.active-work-modal')).toBeNull();
  });

  it('hides the indicator when there is no active work and ignores finished items', () => {
    const finished = shellItem();
    finished.tool.status = 'completed';
    const { container } = render(
      <ActiveWorkControl state={workState([finished])} onOpenTask={vi.fn()} />,
    );
    expect(container.querySelector('.active-work-pill')).toBeNull();
  });
});

import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { setHost } from './host';
import { applyUpdate, initialState } from '../state';

const postMessage = vi.fn();

function pushState(state: ReturnType<typeof initialState>) {
  act(() => {
    window.dispatchEvent(
      new MessageEvent('message', {
        data: {
          type: 'state',
          state,
          settings: { sendOnEnter: 'enter', defaultMode: 'auto' },
        },
      }),
    );
  });
}

describe('chat-ui queue', () => {
  afterEach(cleanup);

  beforeEach(() => {
    postMessage.mockReset();
    setHost({ postMessage });
  });

  it('applies queue_update', () => {
    const next = applyUpdate(initialState(), {
      sessionUpdate: 'queue_update',
      queue: [{ id: 'q1', text: 'later' }],
    });
    expect(next.queue).toHaveLength(1);
    expect(next.queue[0].text).toBe('later');
  });

  it('shows queued messages and sends actions', () => {
    render(<App />);
    pushState({
      ...initialState(),
      acpSessionId: 'session-1',
      running: true,
      queue: [
        { id: 'q1', text: 'second' },
        { id: 'q2', text: 'third' },
      ],
    });

    expect(document.querySelectorAll('.queue-item')).toHaveLength(2);

    const item = document.querySelector('.queue-item-main') as HTMLButtonElement;
    fireEvent.click(item);
    let buttons = Array.from(document.querySelectorAll('.queue-action')) as HTMLButtonElement[];
    expect(buttons.map((b) => b.textContent)).toEqual(['Send now', 'Cancel & edit']);
    fireEvent.click(buttons[0]);
    expect(postMessage).toHaveBeenCalledWith({ type: 'queueSendNow', id: 'q1' });

    fireEvent.click(item);
    buttons = Array.from(document.querySelectorAll('.queue-action')) as HTMLButtonElement[];
    fireEvent.click(buttons[1]);
    expect(postMessage).toHaveBeenCalledWith({ type: 'queueCancel', id: 'q1' });
  });

  it('opens actions for all queued items with Alt+Q and closes with Escape', () => {
    render(<App />);
    pushState({
      ...initialState(),
      acpSessionId: 'session-1',
      running: true,
      queue: [
        { id: 'q1', text: 'second' },
        { id: 'q2', text: 'third' },
      ],
    });

    act(() => {
      window.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'q', code: 'KeyQ', altKey: true, bubbles: true }),
      );
    });
    let buttons = Array.from(document.querySelectorAll('.queue-action')) as HTMLButtonElement[];
    expect(buttons).toHaveLength(4);
    expect(document.querySelectorAll('.queue-item.open')).toHaveLength(2);
    expect(document.activeElement).toBe(buttons[0]);

    fireEvent.keyDown(buttons[0], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(buttons[1]);
    fireEvent.keyDown(buttons[1], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(buttons[0]);
    fireEvent.keyDown(buttons[0], { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(buttons[1]);
    fireEvent.keyDown(buttons[1], { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(buttons[0]);

    fireEvent.click(buttons[0]);
    expect(postMessage).toHaveBeenCalledWith({ type: 'queueSendNow', id: 'q1' });
    expect(document.querySelectorAll('.queue-action')).toHaveLength(0);

    act(() => {
      window.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'q', code: 'KeyQ', altKey: true, bubbles: true }),
      );
    });
    expect(document.querySelectorAll('.queue-action')).toHaveLength(4);

    act(() => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(document.querySelectorAll('.queue-action')).toHaveLength(0);

    act(() => {
      window.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'q', code: 'KeyQ', altKey: true, bubbles: true }),
      );
    });
    fireEvent.click(document.querySelector('.queue-item-main') as HTMLButtonElement);
    expect(document.querySelectorAll('.queue-action')).toHaveLength(0);
  });

  it('sends while running so the host can queue it', () => {
    render(<App />);
    pushState({ ...initialState(), acpSessionId: 'session-1', running: true });
    const textarea = document.querySelector('textarea') as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: 'queued message' } });
    fireEvent.keyDown(textarea, { key: 'Enter' });
    expect(postMessage).toHaveBeenCalledWith({ type: 'send', text: 'queued message' });
  });
});

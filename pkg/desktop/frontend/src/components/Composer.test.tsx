import { act, fireEvent, render, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Composer } from './Composer';
import { api } from '../lib/bridge';
import { editorText, focusRange } from '../lib/editor';
import { changeModel, changeReasoning, installHubSkill, queueSendNow, sendPrompt } from '../state/actions';
import { emptyChat, appendUser } from '../state/chat';
import { store } from '../state/store';
import type { HubSkill, SlashCommand } from '../types';

vi.mock('../lib/bridge', () => ({
  api: {
    SearchHubSkills: vi.fn(async () => []),
    SearchFiles: vi.fn(async () => []),
    ReadAttachment: vi.fn(),
    SetReasoningEffort: vi.fn(),
  },
  hasWails: false,
}));

vi.mock('../state/actions', () => ({
  attachFiles: vi.fn(async () => []),
  cancelPrompt: vi.fn(),
  cancelQueued: vi.fn(),
  changeMode: vi.fn(),
  changeModel: vi.fn(),
  changeReasoning: vi.fn(),
  errorText: (err: unknown) => String(err),
  installHubSkill: vi.fn(async () => ({})),
  loadModels: vi.fn(),
  queueSendNow: vi.fn(),
  sendPrompt: vi.fn(async () => undefined),
  toggleRecording: vi.fn(),
}));

const submitPrompt = vi.mocked(sendPrompt);
const install = vi.mocked(installHubSkill);
const searchHub = vi.mocked(api.SearchHubSkills);
const sendQueuedNow = vi.mocked(queueSendNow);
const changeModelMock = vi.mocked(changeModel);
const changeReasoningMock = vi.mocked(changeReasoning);

Element.prototype.scrollIntoView = () => undefined;

const HUB_SKILL: HubSkill = {
  name: 'remotion',
  skillId: 'remotion',
  source: 'pegg/skills',
  url: '',
  official: true,
};

function setup(commands: SlashCommand[] = [{ name: 'remotion', description: 'Make videos' }]) {
  store.set({
    workspace: '/tmp/project',
    language: 'en',
    commandsCatalog: [],
    models: [],
    modelsLoading: false,
    prefs: { ...store.get().prefs, sendOnEnter: true },
  });
  store.setChat(() => ({ ...emptyChat(), commands }));
}

function mount() {
  const { container } = render(<Composer />);
  const editor = container.querySelector('.composer-input') as HTMLElement;
  return { container, editor };
}

function type(editor: HTMLElement, value: string) {
  editor.textContent = value;
  fireEvent.input(editor);
}

function appendText(editor: HTMLElement, value: string) {
  editor.append(document.createTextNode(value));
  fireEvent.input(editor);
}

describe('Composer slash skills', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    searchHub.mockResolvedValue([]);
    submitPrompt.mockResolvedValue(undefined);
    install.mockResolvedValue({});
    setup();
  });

  it('turns a picked skill into a chip and closes the menu', () => {
    const { container, editor } = mount();

    act(() => type(editor, '/rem'));
    expect(container.querySelector('.slash-menu')).not.toBeNull();
    expect(container.textContent).toContain('/remotion');

    fireEvent.keyDown(editor, { key: 'Enter' });

    expect(editor.querySelector('[data-chip="remotion"]')).not.toBeNull();
    expect(editorText(editor)).toBe('  ');
    expect(container.querySelector('.slash-menu')).toBeNull();
  });

  it('stops searching the hub once the skill is a chip', async () => {
    const { container, editor } = mount();

    act(() => type(editor, '/rem'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    act(() => appendText(editor, 'make a video'));

    await new Promise((resolve) => setTimeout(resolve, 400));

    expect(searchHub).not.toHaveBeenCalled();
    expect(container.querySelector('.slash-menu')).toBeNull();
    expect(editorText(editor)).toBe('  make a video');
  });

  it('sends the chip back as a slash command on Enter', () => {
    const { editor } = mount();

    act(() => type(editor, '/rem'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    act(() => appendText(editor, 'make a video'));
    fireEvent.keyDown(editor, { key: 'Enter' });

    expect(submitPrompt).toHaveBeenCalledWith({
      text: '/remotion make a video',
      attachments: [],
    });
    expect(editor.querySelector('[data-chip]')).toBeNull();
  });

  it('installs a hub skill and chips the installed name', async () => {
    setup([]);
    searchHub.mockResolvedValue([HUB_SKILL]);
    install.mockResolvedValue({ name: 'remotion-video' });
    const { container, editor } = mount();

    act(() => type(editor, '/remo'));
    await waitFor(() => expect(container.querySelector('.slash-item.hub')).not.toBeNull());

    fireEvent.keyDown(editor, { key: 'Enter' });
    await waitFor(() => expect(editor.querySelector('[data-chip="remotion-video"]')).not.toBeNull());

    expect(install).toHaveBeenCalledWith('pegg/skills', 'remotion', 'global');
    expect(editorText(editor)).toBe('  ');
  });

  it('removes a chip from its close button', () => {
    const { editor } = mount();

    act(() => type(editor, '/rem'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    const close = editor.querySelector('[data-chip-remove]') as HTMLElement;

    fireEvent.mouseDown(close);

    expect(editor.querySelector('[data-chip]')).toBeNull();
    expect(editorText(editor)).toBe('');
  });

  it('removes a chip with Backspace', () => {
    const { editor } = mount();

    act(() => type(editor, '/rem'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    const space = editor.querySelector('[data-chip]')?.nextSibling as Text;
    focusRange(
      (() => {
        const range = document.createRange();
        range.setStart(space, 1);
        range.collapse(true);
        return range;
      })(),
    );

    fireEvent.keyDown(editor, { key: 'Backspace' });

    expect(editor.querySelector('[data-chip]')).toBeNull();
  });

  it('keeps Shift+Enter as a newline and Escape as a menu dismissal', () => {
    const { container, editor } = mount();

    act(() => type(editor, 'hello'));
    fireEvent.keyDown(editor, { key: 'Enter', shiftKey: true });
    expect(submitPrompt).not.toHaveBeenCalled();
    expect(editorText(editor)).toBe('hello\n');

    act(() => type(editor, '/rem'));
    fireEvent.keyDown(editor, { key: 'Escape' });
    expect(container.querySelector('.slash-menu')).toBeNull();
  });

  it('pins marked slash commands above skills', () => {
    setup([
      { name: 'remotion', description: 'Make videos' },
      {
        name: 'rename',
        description: 'Rename current session',
        _meta: { 'com.pegg/command': true },
      },
    ]);
    const { container, editor } = mount();

    act(() => type(editor, '/'));
    const names = Array.from(
      container.querySelectorAll('.slash-menu .slash-item .cmd'),
    ).map((node) => node.textContent);

    expect(names[0]).toBe('/rename');
    expect(names.indexOf('/rename')).toBeLessThan(names.indexOf('/remotion'));
  });

  it('submits a picked command chip with its arguments', () => {
    setup([
      {
        name: 'rename',
        description: 'Rename current session',
        _meta: { 'com.pegg/command': true },
      },
    ]);
    const { editor } = mount();

    act(() => type(editor, '/ren'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    expect(editor.querySelector('[data-chip="rename"]')).not.toBeNull();
    act(() => appendText(editor, 'My new title'));
    fireEvent.keyDown(editor, { key: 'Enter' });

    expect(submitPrompt).toHaveBeenCalledWith({
      text: '/rename My new title',
      attachments: [],
    });
  });
});

function seedHistory(...prompts: string[]) {
  setup();
  store.setChat((chat) => prompts.reduce((next, prompt) => appendUser(next, prompt), chat));
}

describe('Composer prompt history', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    searchHub.mockResolvedValue([]);
    submitPrompt.mockResolvedValue(undefined);
    install.mockResolvedValue({});
  });

  it('recalls history from an empty composer and walks Up/Down', () => {
    seedHistory('first', 'second');
    const { editor } = mount();

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('second');

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('first');

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('first');

    fireEvent.keyDown(editor, { key: 'ArrowDown' });
    expect(editorText(editor)).toBe('second');

    fireEvent.keyDown(editor, { key: 'ArrowDown' });
    expect(editorText(editor)).toBe('');
  });

  it('seeds prompts that finish loading after mount', () => {
    setup();
    const { editor } = mount();

    act(() => {
      store.setChat((chat) => appendUser(chat, 'loaded later'));
    });

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('loaded later');
  });

  it('keeps multiline prompts intact', () => {
    seedHistory('line one\nline two\nline three');
    const { editor } = mount();

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('line one\nline two\nline three');
  });

  it('stops browsing after an edit and keeps the text', () => {
    seedHistory('previous');
    const { editor } = mount();

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('previous');

    act(() => type(editor, 'edited'));
    fireEvent.keyDown(editor, { key: 'ArrowDown' });
    expect(editorText(editor)).toBe('edited');
  });

  it('adds submitted prompts to the session history', () => {
    seedHistory('first');
    const { editor } = mount();

    act(() => type(editor, 'second'));
    fireEvent.keyDown(editor, { key: 'Enter' });
    expect(submitPrompt).toHaveBeenCalledWith({ text: 'second', attachments: [] });
    expect(editorText(editor)).toBe('');

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('second');
    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('first');
  });

  it('leaves slash-menu navigation in control of the arrows', () => {
    seedHistory('previous');
    const { container, editor } = mount();

    act(() => type(editor, '/rem'));
    expect(container.querySelector('.slash-menu')).not.toBeNull();

    fireEvent.keyDown(editor, { key: 'ArrowUp' });
    expect(editorText(editor)).toBe('/rem');
    expect(container.querySelector('.slash-menu')).not.toBeNull();
  });
});

describe('Composer queue shortcut', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    searchHub.mockResolvedValue([]);
    submitPrompt.mockResolvedValue(undefined);
    install.mockResolvedValue({});
    sendQueuedNow.mockResolvedValue(undefined);
    setup();
  });

  function seedQueue(...texts: string[]) {
    store.setChat((chat) => ({
      ...chat,
      running: true,
      queue: texts.map((text, index) => ({ id: `q${index + 1}`, text })),
    }));
  }

  function pressAltQ() {
    act(() => {
      window.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'q', code: 'KeyQ', altKey: true, bubbles: true }),
      );
    });
  }

  it('opens actions for all queued messages with Alt+Q and closes with Escape', () => {
    seedQueue('second', 'third');
    const { container } = mount();

    expect(container.querySelectorAll('.queue-action')).toHaveLength(0);
    pressAltQ();
    const actions = Array.from(container.querySelectorAll('.queue-action')) as HTMLButtonElement[];
    expect(actions).toHaveLength(4);
    expect(container.querySelectorAll('.queue-item.open')).toHaveLength(2);
    expect(document.activeElement).toBe(actions[0]);

    fireEvent.keyDown(actions[0], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(actions[1]);
    fireEvent.keyDown(actions[1], { key: 'ArrowRight' });
    expect(document.activeElement).toBe(actions[0]);
    fireEvent.keyDown(actions[0], { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(actions[1]);
    fireEvent.keyDown(actions[1], { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(actions[0]);

    fireEvent.click(actions[0]);
    expect(sendQueuedNow).toHaveBeenCalledWith('q1');
    expect(container.querySelectorAll('.queue-action')).toHaveLength(0);

    pressAltQ();
    expect(container.querySelectorAll('.queue-action')).toHaveLength(4);
    act(() => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(container.querySelectorAll('.queue-action')).toHaveLength(0);
  });
});

describe('Composer model picker', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    searchHub.mockResolvedValue([]);
    submitPrompt.mockResolvedValue(undefined);
    install.mockResolvedValue({});
    sendQueuedNow.mockResolvedValue(undefined);
    setup();
  });

  function seedModels(
    entries: { provider: string; id: string; name?: string; reasoningEfforts?: string[] }[],
  ) {
    store.set({
      models: entries.map((entry) => ({
        provider: entry.provider,
        model: { id: entry.id, name: entry.name },
        reasoningEfforts: entry.reasoningEfforts,
      })),
      modelsLoading: false,
    });
  }

  function modelButton(container: HTMLElement): HTMLButtonElement {
    const buttons = Array.from(container.querySelectorAll<HTMLButtonElement>('.pill-btn'));
    return buttons[buttons.length - 1];
  }

  function popoverItems(popover: Element): HTMLButtonElement[] {
    return Array.from(popover.querySelectorAll<HTMLButtonElement>('.popover-item'));
  }

  it('lists providers first and returns with the back button', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      { provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' },
      { provider: 'anthropic', id: 'claude-sonnet', name: 'Claude Sonnet' },
    ]);
    const { container } = mount();

    expect(container.querySelector('.pill-provider')?.textContent).toBe('/openai');

    fireEvent.click(modelButton(container));
    const popover = container.querySelector('.popover') as HTMLElement;
    expect(popover.textContent).toContain('Providers');
    expect(popover.textContent).toContain('openai');
    expect(popover.textContent).toContain('anthropic');
    expect(popover.textContent).not.toContain('GPT-4o');

    const anthropic = popoverItems(popover).find((button) => button.textContent?.includes('anthropic'));
    expect(anthropic).toBeTruthy();
    fireEvent.click(anthropic as HTMLButtonElement);

    expect(popover.querySelector('.popover-back')).not.toBeNull();
    expect(popover.textContent).toContain('Claude Sonnet');
    expect(popover.textContent).not.toContain('GPT-4o');
    expect(popover.textContent).not.toContain('openai');

    fireEvent.click(popover.querySelector('.popover-back') as HTMLButtonElement);
    expect(popover.textContent).toContain('Providers');
    expect(popover.textContent).not.toContain('Claude Sonnet');

    const openai = popoverItems(popover).find((button) => button.textContent?.includes('openai'));
    fireEvent.click(openai as HTMLButtonElement);
    const gpt = popoverItems(popover).find((button) => button.textContent?.includes('GPT-4o'));
    fireEvent.click(gpt as HTMLButtonElement);

    expect(changeModelMock).toHaveBeenCalledWith('openai', 'gpt-4o');
    expect(container.querySelector('.popover')).toBeNull();
  });

  it('skips the provider list and suffix when only one provider exists', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      { provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' },
      { provider: 'openai', id: 'gpt-4o-mini', name: 'GPT-4o mini' },
    ]);
    const { container } = mount();

    expect(container.querySelector('.pill-provider')).toBeNull();

    fireEvent.click(modelButton(container));
    const popover = container.querySelector('.popover') as HTMLElement;
    expect(popover.textContent).toContain('GPT-4o');
    expect(popover.textContent).toContain('GPT-4o mini');
    expect(popover.textContent).not.toContain('Providers');
    expect(popover.querySelector('.popover-back')).toBeNull();
  });

  it('searches models across providers from the header button', async () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      { provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' },
      { provider: 'anthropic', id: 'claude-sonnet', name: 'Claude Sonnet' },
    ]);
    const { container } = mount();

    fireEvent.click(modelButton(container));
    const popover = container.querySelector('.popover') as HTMLElement;
    fireEvent.click(popover.querySelector('.popover-search-btn') as HTMLButtonElement);

    const input = popover.querySelector('.popover-search input') as HTMLInputElement;
    expect(input).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(input));

    let items = popoverItems(popover);
    expect(items.map((item) => item.textContent)).toEqual(['Claude Sonnetanthropic', 'GPT-4oopenai']);

    fireEvent.change(input, { target: { value: 'claude' } });
    items = popoverItems(popover);
    expect(items).toHaveLength(1);
    expect(items[0].textContent).toContain('Claude Sonnet');
    expect(items[0].querySelector('.model-id')?.textContent).toBe('anthropic');

    fireEvent.change(input, { target: { value: 'gpt' } });
    items = popoverItems(popover);
    expect(items).toHaveLength(1);
    expect(items[0].querySelector('.model-id')?.textContent).toBe('openai');

    fireEvent.keyDown(input, { key: 'Enter' });
    expect(changeModelMock).toHaveBeenCalledWith('openai', 'gpt-4o');
    expect(container.querySelector('.popover')).toBeNull();
  });

  it('opens search by typing and clears it with escape', async () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      { provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' },
      { provider: 'anthropic', id: 'claude-sonnet', name: 'Claude Sonnet' },
    ]);
    const { container } = mount();

    fireEvent.click(modelButton(container));
    const popover = container.querySelector('.popover') as HTMLElement;
    expect(popover.textContent).toContain('Providers');

    act(() => {
      fireEvent.keyDown(window, { key: 'c' });
    });
    const input = popover.querySelector('.popover-search input') as HTMLInputElement;
    expect(input).toBeTruthy();
    expect(input.value).toBe('c');
    await waitFor(() => expect(document.activeElement).toBe(input));
    expect(popoverItems(popover).map((item) => item.textContent)).toEqual(['Claude Sonnetanthropic']);

    fireEvent.keyDown(input, { key: 'Escape' });
    expect(input.value).toBe('');
    expect(popover.querySelector('.popover-search')).not.toBeNull();
    expect(popoverItems(popover).map((item) => item.textContent)).toEqual([
      'Claude Sonnetanthropic',
      'GPT-4oopenai',
    ]);

    fireEvent.keyDown(input, { key: 'Escape' });
    expect(container.querySelector('.popover')).toBeNull();
  });

  it('closes mode, reasoning, and model popovers when the editor is clicked', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      {
        provider: 'openai',
        id: 'gpt-4o',
        name: 'GPT-4o',
        reasoningEfforts: ['low', 'high'],
      },
    ]);
    const { container, editor } = mount();
    const pills = Array.from(container.querySelectorAll<HTMLButtonElement>('.pill-btn'));
    expect(pills).toHaveLength(3);

    for (const pill of pills) {
      fireEvent.click(pill);
      expect(container.querySelector('.popover')).not.toBeNull();
      fireEvent.mouseDown(editor);
      expect(container.querySelector('.popover')).toBeNull();
    }
  });

  it('keeps a popover open when clicking inside it and closes on editor typing', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      { provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' },
      { provider: 'anthropic', id: 'claude-sonnet', name: 'Claude Sonnet' },
    ]);
    const { container, editor } = mount();

    fireEvent.click(modelButton(container));
    const popover = container.querySelector('.popover') as HTMLElement;
    fireEvent.mouseDown(popover);
    expect(container.querySelector('.popover')).not.toBeNull();

    fireEvent.mouseDown(editor);
    expect(container.querySelector('.popover')).toBeNull();
    fireEvent.keyDown(editor, { key: 'a' });
    expect(container.querySelector('.popover-search')).toBeNull();
  });

  it('shows the reasoning pill only for models with effort options', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([
      {
        provider: 'openai',
        id: 'gpt-4o',
        name: 'GPT-4o',
        reasoningEfforts: ['low', 'medium', 'high'],
      },
      { provider: 'anthropic', id: 'claude-sonnet', name: 'Claude Sonnet' },
    ]);
    const { container } = mount();

    const reasoningButton = Array.from(container.querySelectorAll<HTMLButtonElement>('.pill-btn')).find(
      (button) => button.textContent?.includes('Reasoning'),
    );
    expect(reasoningButton).toBeTruthy();

    fireEvent.click(reasoningButton as HTMLButtonElement);
    const popover = container.querySelector('.popover') as HTMLElement;
    const items = popoverItems(popover).map((item) => item.textContent);
    expect(items[0]).toContain('Default');
    expect(items).toEqual(expect.arrayContaining(['Default✓', 'low', 'medium', 'high']));

    const high = popoverItems(popover).find((item) => item.textContent === 'high');
    fireEvent.click(high as HTMLButtonElement);
    expect(changeReasoningMock).toHaveBeenCalledWith('high');
    expect(container.querySelector('.popover')).toBeNull();
  });

  it('hides the reasoning pill when the model has no effort options', () => {
    store.setChat((chat) => ({ ...chat, provider: 'openai', model: 'gpt-4o' }));
    seedModels([{ provider: 'openai', id: 'gpt-4o', name: 'GPT-4o' }]);
    const { container } = mount();

    const reasoningButton = Array.from(container.querySelectorAll<HTMLButtonElement>('.pill-btn')).find(
      (button) => button.textContent?.includes('Reasoning'),
    );
    expect(reasoningButton).toBeUndefined();
  });
});

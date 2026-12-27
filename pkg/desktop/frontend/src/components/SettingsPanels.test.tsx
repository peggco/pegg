import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const savePermissionSettings = vi.hoisted(() => vi.fn());
const saveMemorySettings = vi.hoisted(() => vi.fn());

vi.mock('../lib/bridge', () => ({
  api: {
    SavePermissionSettings: savePermissionSettings,
    SaveMemorySettings: saveMemorySettings,
  },
}));

import {
  buildJudgeModelOptions,
  buildMemoryObserverOptions,
  buildMemoryRelevanceOptions,
  MemoryPanel,
  PermissionsPanel,
  splitToolColumns,
} from './SettingsPanels';
import { store } from '../state/store';
import type {
  MemorySettings,
  ModelEntry,
  PermissionsSettings,
  SettingsSnapshot,
} from '../types';

function permissions(overrides: Partial<PermissionsSettings> = {}): PermissionsSettings {
  return {
    default: 'semi-ask',
    modes: ['allow', 'semi-ask', 'ask', 'semi-judge', 'judge'],
    tools: [],
    judgeProvider: '',
    judgeModel: '',
    judgeThreshold: 0.6,
    defaults: {},
    ...overrides,
  };
}

function memory(overrides: Partial<MemorySettings> = {}): MemorySettings {
  return {
    enabled: true,
    gate: 'auto',
    threshold: 0.6,
    contextBudget: 8000,
    maxResults: 5,
    consolidate: true,
    entries: 0,
    lastEntry: '',
    ...overrides,
  };
}

beforeEach(() => {
  savePermissionSettings.mockReset();
  savePermissionSettings.mockResolvedValue(undefined);
  saveMemorySettings.mockReset();
  saveMemorySettings.mockResolvedValue(undefined);
  store.set({ decisionModels: [], models: [], modelsLoading: false });
});

afterEach(() => {
  cleanup();
});

describe('permission judge model picker', () => {
  it('lists decision models before LLM models and dedupes provider/model pairs', () => {
    const decisionModels: ModelEntry[] = [
      { provider: 'opencode-go', model: { id: 'jev-1.16', name: 'Jev 1.16' } },
    ];
    const models: ModelEntry[] = [
      { provider: 'opencode-go', model: { id: 'jev-1.16', name: 'Jev 1.16' } },
      { provider: 'openai', model: { id: 'gpt-5', name: 'GPT-5' } },
    ];
    const options = buildJudgeModelOptions(decisionModels, models, '', '');
    expect(options.map((entry) => `${entry.provider}/${entry.model.id}`)).toEqual([
      'opencode-go/jev-1.16',
      'openai/gpt-5',
    ]);
  });

  it('keeps a configured model that is not in the discovered list', () => {
    const options = buildJudgeModelOptions(
      [],
      [{ provider: 'openai', model: { id: 'gpt-5', name: 'GPT-5' } }],
      'custom-provider',
      'custom-model',
    );
    expect(options[0]).toMatchObject({ provider: 'custom-provider', model: { id: 'custom-model' } });
  });

  it('splits tool groups into balanced columns', () => {
    const groups: Array<[string, number[]]> = [
      ['Files', [1, 2, 3, 4, 5, 6, 7]],
      ['Execution', [1]],
      ['Web', [1, 2, 3]],
      ['Agent', [1, 2, 3, 4, 5, 6, 7, 8]],
    ];
    const [left, right] = splitToolColumns(groups);
    expect(left.map(([name]) => name)).toEqual(['Files', 'Execution']);
    expect(right.map(([name]) => name)).toEqual(['Web', 'Agent']);
  });

  it('renders one judge model select with muted providers and saves the selected pair', async () => {
    store.set({
      decisionModels: [{ provider: 'opencode-go', model: { id: 'jev-1.16', name: 'Jev 1.16' } }],
      models: [{ provider: 'openai', model: { id: 'gpt-5', name: 'GPT-5' } }],
      modelsLoading: false,
    });
    const snap = {
      permissions: permissions({ judgeProvider: 'opencode-go', judgeModel: 'jev-1.16' }),
    } as unknown as SettingsSnapshot;

    render(<PermissionsPanel snap={snap} refresh={vi.fn(async () => undefined)} />);

    expect(screen.queryByText('Judge provider')).toBeNull();
    const trigger = screen.getByRole('button', { name: /Jev 1\.16/ });
    expect(trigger.textContent).toContain('opencode-go');

    fireEvent.click(trigger);
    expect(screen.getByText('GPT-5')).toBeTruthy();
    expect(screen.getAllByText('openai').length).toBeGreaterThan(0);
    expect(screen.getAllByText('opencode-go').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByText('GPT-5'));
    expect(screen.getByRole('button', { name: /GPT-5/ }).textContent).toContain('openai');

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(savePermissionSettings).toHaveBeenCalled());
    expect(savePermissionSettings.mock.calls[0][0]).toMatchObject({
      judgeProvider: 'openai',
      judgeModel: 'gpt-5',
    });
  });
});

describe('memory model pickers', () => {
  const decisions: ModelEntry[] = [
    { provider: 'opencode-go', model: { id: 'jev-1.16', name: 'Jev 1.16' } },
  ];
  const llms: ModelEntry[] = [{ provider: 'openai', model: { id: 'gpt-5', name: 'GPT-5' } }];

  it('builds observer and relevance options in TUI order', () => {
    const observer = buildMemoryObserverOptions(llms);
    expect(observer.map((option) => option.label)).toEqual(['Default (agent model)', 'GPT-5']);
    expect(observer[0].active).toBe(true);

    const relevance = buildMemoryRelevanceOptions(decisions, llms, 'decision', {
      provider: 'opencode-go',
      model: 'jev-1.16',
    });
    expect(relevance.map((option) => option.label)).toEqual([
      'Score-based',
      'Off',
      'Jev 1.16',
      'GPT-5',
    ]);
    expect(relevance.map((option) => option.group)).toEqual([
      'Relevance gating',
      'Relevance gating',
      'Decisions',
      'LLM models',
    ]);
    expect(relevance[2].active).toBe(true);
  });

  it('shows Observer and Relevance selectors without provider/model/gate inputs', () => {
    store.set({ decisionModels: decisions, models: llms, modelsLoading: false });
    const snap = {
      memory: memory({
        observer: { provider: 'openai', model: 'gpt-5' },
        relevance: { provider: 'opencode-go', model: 'jev-1.16' },
        gate: 'decision',
      }),
      system: { memoryDir: '/tmp/memory' },
    } as unknown as SettingsSnapshot;

    const { container } = render(<MemoryPanel snap={snap} refresh={vi.fn(async () => undefined)} />);
    expect(screen.queryByText('Gate')).toBeNull();
    expect(screen.queryByText('Provider')).toBeNull();
    expect(screen.queryByText('Model')).toBeNull();
    const triggers = container.querySelectorAll<HTMLButtonElement>('.model-select-trigger');
    expect(triggers).toHaveLength(2);
    expect(triggers[0].textContent).toContain('GPT-5');
    expect(triggers[0].textContent).toContain('openai');
    expect(triggers[1].textContent).toContain('Jev 1.16');
    expect(triggers[1].textContent).toContain('opencode-go');
  });

  it('derives gate and relevance from the selected option and saves observer', async () => {
    store.set({ decisionModels: decisions, models: llms, modelsLoading: false });
    const snap = {
      memory: memory({
        observer: { provider: 'openai', model: 'gpt-5' },
        relevance: { provider: 'opencode-go', model: 'jev-1.16' },
        gate: 'decision',
      }),
      system: { memoryDir: '/tmp/memory' },
    } as unknown as SettingsSnapshot;

    const { container } = render(<MemoryPanel snap={snap} refresh={vi.fn(async () => undefined)} />);
    const triggers = container.querySelectorAll<HTMLButtonElement>('.model-select-trigger');

    fireEvent.click(triggers[0]);
    const observerOption = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.model-select-popover .popover-item'),
    ).find((button) => button.textContent?.includes('Default (agent model)'));
    fireEvent.click(observerOption as HTMLButtonElement);
    expect(triggers[0].textContent).toContain('Default (agent model)');

    fireEvent.click(triggers[1]);
    const llmOption = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.model-select-popover .popover-item'),
    ).find((button) => button.textContent?.includes('GPT-5'));
    fireEvent.click(llmOption as HTMLButtonElement);
    expect(triggers[1].textContent).toContain('GPT-5');
    expect(triggers[1].textContent).toContain('openai');

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(saveMemorySettings).toHaveBeenCalled());
    const saved = saveMemorySettings.mock.calls[0][0] as MemorySettings;
    expect(saved.gate).toBe('llm');
    expect(saved.relevance).toEqual({ provider: 'openai', model: 'gpt-5' });
    expect(saved.observer).toBeUndefined();
  });

  it('clears relevance when score or off is selected', async () => {
    store.set({ decisionModels: decisions, models: llms, modelsLoading: false });
    const snap = {
      memory: memory({
        relevance: { provider: 'opencode-go', model: 'jev-1.16' },
        gate: 'decision',
      }),
      system: { memoryDir: '/tmp/memory' },
    } as unknown as SettingsSnapshot;

    const { container } = render(<MemoryPanel snap={snap} refresh={vi.fn(async () => undefined)} />);
    const relevanceTrigger = container.querySelectorAll<HTMLButtonElement>('.model-select-trigger')[1];
    fireEvent.click(relevanceTrigger);
    const scoreOption = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.model-select-popover .popover-item'),
    ).find((button) => button.textContent?.includes('Score-based'));
    fireEvent.click(scoreOption as HTMLButtonElement);
    expect(relevanceTrigger.textContent).toContain('Score-based');

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(saveMemorySettings).toHaveBeenCalled());
    const saved = saveMemorySettings.mock.calls[0][0] as MemorySettings;
    expect(saved.gate).toBe('score');
    expect(saved.relevance).toBeUndefined();
  });
});

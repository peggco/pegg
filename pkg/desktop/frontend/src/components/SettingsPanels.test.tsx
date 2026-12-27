import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const savePermissionSettings = vi.hoisted(() => vi.fn());

vi.mock('../lib/bridge', () => ({
  api: {
    SavePermissionSettings: savePermissionSettings,
  },
}));

import {
  buildJudgeModelOptions,
  PermissionsPanel,
  splitToolColumns,
} from './SettingsPanels';
import { store } from '../state/store';
import type { ModelEntry, PermissionsSettings, SettingsSnapshot } from '../types';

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

beforeEach(() => {
  savePermissionSettings.mockReset();
  savePermissionSettings.mockResolvedValue(undefined);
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

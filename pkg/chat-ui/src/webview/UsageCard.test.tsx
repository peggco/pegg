import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { UsageCard } from './UsageCard';
import type { UsageCardData } from '../types';

const base: UsageCardData = {
  provider: 'anthropic',
  model: 'claude-sonnet',
  inputTokens: 8100,
  outputTokens: 4400,
  totalTokens: 12500,
  cost: 0.0123,
  contextUsed: 12500,
  contextWindow: 200000,
  contextPercent: 6.25,
};

describe('UsageCard', () => {
  it('renders model, formatted metrics, and context percent', () => {
    const { container } = render(<UsageCard usage={base} />);
    expect(container.querySelector('.usage-model')?.textContent).toBe('anthropic / claude-sonnet');
    expect(container.querySelector('.usage-context-value')?.textContent).toBe('12.5K / 200.0K · 6%');

    const values = Array.from(container.querySelectorAll('.usage-metric-value')).map((el) => el.textContent);
    expect(values).toEqual(['8.1K', '4.4K', '12.5K', '$0.0123']);

    const bar = container.querySelector('.usage-bar');
    expect(bar?.getAttribute('role')).toBe('progressbar');
    expect(bar?.getAttribute('aria-label')).toBe('Context usage');
    expect(bar?.getAttribute('aria-valuenow')).toBe('6');
  });

  it('applies threshold classes at 60, 75, and 95 percent', () => {
    const cases: Array<[number, boolean, boolean]> = [
      [60, false, false],
      [75, true, false],
      [95, false, true],
    ];
    for (const [percent, warn, high] of cases) {
      const { container, unmount } = render(
        <UsageCard usage={{ ...base, contextPercent: percent }} />,
      );
      const fill = container.querySelector('.usage-bar-fill');
      expect(fill).not.toBeNull();
      expect(fill?.classList.contains('warn')).toBe(warn);
      expect(fill?.classList.contains('high')).toBe(high);
      unmount();
    }
  });

  it('hides the bar when the context window is unknown', () => {
    const { container } = render(
      <UsageCard usage={{ ...base, contextWindow: 0, contextPercent: 0 }} />,
    );
    expect(container.querySelector('.usage-bar')).toBeNull();
    expect(container.querySelector('.usage-context-value')?.textContent).toBe('12.5K');
  });
});

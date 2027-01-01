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

describe('UsageCard Pegg limits', () => {
  it('renders 5h, weekly, and monthly limit bars when limits are present', () => {
    const { container } = render(
      <UsageCard
        usage={{
          ...base,
          limits: {
            windows: [
              { window: '5h', percent: 50 },
              { window: '1w', percent: 12.5 },
              { window: '1m', percent: 95 },
            ],
          },
        }}
      />,
    );
    expect(container.querySelector('.usage-limits-title')?.textContent).toBe('Pegg limits');
    const labels = Array.from(container.querySelectorAll('.usage-limit-label')).map((el) => el.textContent);
    expect(labels).toEqual(['5h', 'Weekly', 'Monthly']);
    const values = Array.from(container.querySelectorAll('.usage-limit-value')).map((el) => el.textContent);
    expect(values).toEqual(['50%', '12.5%', '95%']);
    const bars = Array.from(container.querySelectorAll('.usage-limit-bar'));
    expect(bars).toHaveLength(3);
    expect(bars[0].getAttribute('aria-label')).toBe('5h usage');
    expect(bars[2].querySelector('.usage-bar-fill')?.classList.contains('high')).toBe(true);
    expect(bars[1].querySelector('.usage-bar-fill')?.classList.contains('warn')).toBe(false);
  });

  it('omits the limits section without windows', () => {
    const { container, rerender } = render(<UsageCard usage={{ ...base, limits: { windows: [] } }} />);
    expect(container.querySelector('.usage-limits')).toBeNull();
    rerender(<UsageCard usage={{ ...base, limits: { windows: [{ window: '5h', percent: 70 }] } }} />);
    expect(container.querySelectorAll('.usage-limit')).toHaveLength(1);
    expect(container.querySelector('.usage-limit-bar .usage-bar-fill')?.classList.contains('warn')).toBe(true);
  });
});

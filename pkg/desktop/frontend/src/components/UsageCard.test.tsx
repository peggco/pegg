import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { UsageCard } from './UsageCard';
import { store } from '../state/store';
import type { UsageCardData } from '../types';

function usage(overrides: Partial<UsageCardData> = {}): UsageCardData {
  return {
    provider: 'anthropic',
    model: 'claude-sonnet',
    inputTokens: 8100,
    outputTokens: 4400,
    totalTokens: 12500,
    cost: 0.0123,
    contextUsed: 12500,
    contextWindow: 200000,
    contextPercent: 6.25,
    ...overrides,
  };
}

beforeEach(() => {
  store.set({ language: 'en' });
});

afterEach(() => {
  cleanup();
});

describe('UsageCard', () => {
  it('renders header, context, metrics, and cost', () => {
    render(<UsageCard usage={usage()} />);

    expect(screen.getByText('Usage')).toBeTruthy();
    expect(screen.getByText('anthropic / claude-sonnet')).toBeTruthy();
    expect(screen.getByText('Context')).toBeTruthy();
    expect(screen.getByText('12.5K / 200.0K · 6%')).toBeTruthy();
    expect(screen.getByText('Input')).toBeTruthy();
    expect(screen.getByText('8.1K')).toBeTruthy();
    expect(screen.getByText('Output')).toBeTruthy();
    expect(screen.getByText('4.4K')).toBeTruthy();
    expect(screen.getByText('Total')).toBeTruthy();
    expect(screen.getByText('12.5K')).toBeTruthy();
    expect(screen.getByText('Cost')).toBeTruthy();
    expect(screen.getByText('$0.0123')).toBeTruthy();
  });

  it('applies threshold classes and clamps bar width', () => {
    const { container, rerender } = render(
      <UsageCard usage={usage({ contextPercent: 60 })} />,
    );
    let fill = container.querySelector('.usage-bar-fill');
    expect(fill?.className).toContain('accent');
    expect((fill as HTMLElement).style.getPropertyValue('--usage-pct')).toBe('60%');

    rerender(<UsageCard usage={usage({ contextPercent: 75 })} />);
    fill = container.querySelector('.usage-bar-fill');
    expect(fill?.className).toContain('warning');

    rerender(<UsageCard usage={usage({ contextPercent: 95 })} />);
    fill = container.querySelector('.usage-bar-fill');
    expect(fill?.className).toContain('danger');

    rerender(<UsageCard usage={usage({ contextPercent: 130 })} />);
    fill = container.querySelector('.usage-bar-fill');
    expect((fill as HTMLElement).style.getPropertyValue('--usage-pct')).toBe('100%');
  });

  it('hides the bar and shows used tokens when the window is unknown', () => {
    render(
      <UsageCard usage={usage({ contextWindow: 0, contextPercent: 0 })} />,
    );
    expect(screen.queryByRole('progressbar')).toBeNull();
    expect(screen.getAllByText('12.5K').length).toBeGreaterThan(0);
  });
});

describe('UsageCard Pegg limits', () => {
  it('renders weighted window percentages with threshold bars', () => {
    render(
      <UsageCard
        usage={usage({
          limits: {
            windows: [
              { window: '5h', percent: 50 },
              { window: '1w', percent: 12.5 },
              { window: '1m', percent: 95 },
            ],
          },
        })}
      />,
    );
    expect(screen.getByText('Pegg limits')).toBeTruthy();
    expect(screen.getByText('5h')).toBeTruthy();
    expect(screen.getByText('Weekly')).toBeTruthy();
    expect(screen.getByText('Monthly')).toBeTruthy();
    expect(screen.getByText('50%')).toBeTruthy();
    expect(screen.getByText('12.5%')).toBeTruthy();
    expect(screen.getByText('95%')).toBeTruthy();
    const bars = screen.getAllByRole('progressbar');
    expect(bars).toHaveLength(4);
    const limitBars = bars.slice(1);
    expect(limitBars[0].className).toContain('usage-limit-bar');
    expect(limitBars[2].querySelector('.usage-bar-fill')?.className).toContain('danger');
    expect(limitBars[1].querySelector('.usage-bar-fill')?.className).toContain('accent');
  });

  it('hides the limits section when windows are empty', () => {
    render(<UsageCard usage={usage({ limits: { windows: [] } })} />);
    expect(screen.queryByText('Pegg limits')).toBeNull();
  });
});

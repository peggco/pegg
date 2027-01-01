import type { CSSProperties } from 'react';
import type { UsageCardData } from '../types';

function formatTokens(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0';
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}K`;
  return String(Math.round(value));
}

function formatCost(value: number): string {
  const cost = Number.isFinite(value) && value > 0 ? value : 0;
  return `$${cost.toFixed(4)}`;
}

const LIMIT_LABELS: Record<string, string> = {
  '5h': '5h',
  '1w': 'Weekly',
  '1m': 'Monthly',
};

function formatLimitPercent(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0%';
  return `${Math.round(value * 10) / 10}%`;
}

export function UsageCard({ usage }: { usage: UsageCardData }) {
  const hasWindow = Number.isFinite(usage.contextWindow) && usage.contextWindow > 0;
  const clamped = hasWindow ? Math.min(100, Math.max(0, usage.contextPercent)) : 0;
  const percent = Math.round(clamped);
  const fillClass = `usage-bar-fill${clamped >= 90 ? ' high' : clamped >= 70 ? ' warn' : ''}`;
  const modelLabel = [usage.provider, usage.model].filter(Boolean).join(' / ');
  const metrics: Array<[string, string]> = [
    ['Input', formatTokens(usage.inputTokens)],
    ['Output', formatTokens(usage.outputTokens)],
    ['Total', formatTokens(usage.totalTokens)],
    ['Cost', formatCost(usage.cost)],
  ];
  const limitWindows = usage.limits?.windows ?? [];

  return (
    <section className="usage-card" aria-label="Usage">
      <div className="usage-head">
        <span className="usage-title">
          <span className="usage-icon" aria-hidden="true">
            ▁▃▅
          </span>
          <span>Usage</span>
        </span>
        {modelLabel ? (
          <span className="usage-model" title={modelLabel}>
            {modelLabel}
          </span>
        ) : null}
      </div>
      <div className="usage-context">
        <span className="usage-context-label">Context</span>
        <span className="usage-context-value">
          {hasWindow
            ? `${formatTokens(usage.contextUsed)} / ${formatTokens(usage.contextWindow)} · ${percent}%`
            : formatTokens(usage.contextUsed)}
        </span>
      </div>
      {hasWindow ? (
        <div
          className="usage-bar"
          role="progressbar"
          aria-label="Context usage"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent}
          style={{ '--usage-pct': `${clamped}%` } as CSSProperties}
        >
          <div className={fillClass} />
        </div>
      ) : null}
      <div className="usage-metrics">
        {metrics.map(([label, value]) => (
          <div className="usage-metric" key={label}>
            <span className="usage-metric-label">{label}</span>
            <span className="usage-metric-value">{value}</span>
          </div>
        ))}
      </div>
      {limitWindows.length > 0 ? (
        <div className="usage-limits">
          <div className="usage-limits-title">Pegg limits</div>
          {limitWindows.map((limit) => {
            const pct = Number.isFinite(limit.percent) ? limit.percent : 0;
            const width = Math.max(0, Math.min(100, pct));
            const limitFill = `usage-bar-fill${pct >= 90 ? ' high' : pct >= 70 ? ' warn' : ''}`;
            const label = LIMIT_LABELS[limit.window] ?? limit.window;
            return (
              <div className="usage-limit" key={limit.window}>
                <div className="usage-limit-head">
                  <span className="usage-limit-label">{label}</span>
                  <span className="usage-limit-value">{formatLimitPercent(pct)}</span>
                </div>
                <div
                  className="usage-bar usage-limit-bar"
                  role="progressbar"
                  aria-label={`${label} usage`}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={Math.round(width)}
                  style={{ '--usage-pct': `${width}%` } as CSSProperties}
                >
                  <div className={limitFill} />
                </div>
              </div>
            );
          })}
        </div>
      ) : null}
    </section>
  );
}

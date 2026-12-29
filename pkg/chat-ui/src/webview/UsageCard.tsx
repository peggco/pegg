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
    </section>
  );
}

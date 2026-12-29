import { Gauge } from 'lucide-react';
import type { CSSProperties } from 'react';
import type { UsageCardData } from '../types';
import { useT } from '../lib/i18n';

export function formatTokens(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0';
  if (value < 1000) return String(Math.round(value));
  if (value < 1_000_000) return `${(value / 1000).toFixed(1)}K`;
  return `${(value / 1_000_000).toFixed(1)}M`;
}

export function formatUsageCost(value: number): string {
  const amount = Number.isFinite(value) && value > 0 ? value : 0;
  return `$${amount.toFixed(4)}`;
}

export type UsageThreshold = 'accent' | 'warning' | 'danger';

export function usageThreshold(percent: number): UsageThreshold {
  if (!Number.isFinite(percent)) return 'accent';
  if (percent >= 90) return 'danger';
  if (percent >= 70) return 'warning';
  return 'accent';
}

export function UsageCard({ usage }: { usage: UsageCardData }) {
  const t = useT();
  const hasWindow = usage.contextWindow > 0;
  const percent = Number.isFinite(usage.contextPercent) ? usage.contextPercent : 0;
  const width = Math.max(0, Math.min(100, percent));
  const threshold = usageThreshold(percent);
  const modelLabel = [usage.provider, usage.model].filter(Boolean).join(' / ');
  const style = { '--usage-pct': `${width}%` } as CSSProperties;
  const metrics = [
    { label: t('usage.input'), value: formatTokens(usage.inputTokens) },
    { label: t('usage.output'), value: formatTokens(usage.outputTokens) },
    { label: t('usage.total'), value: formatTokens(usage.totalTokens) },
    { label: t('usage.cost'), value: formatUsageCost(usage.cost) },
  ];
  return (
    <section className="usage-card" aria-label={t('usage.title')}>
      <div className="usage-head">
        <span className="usage-title">
          <Gauge size={14} />
          {t('usage.title')}
        </span>
        {modelLabel ? <span className="usage-model">{modelLabel}</span> : null}
      </div>
      <div className="usage-context">
        <div className="usage-context-row">
          <span className="usage-context-label">{t('usage.context')}</span>
          <span className="usage-context-value">
            {hasWindow
              ? `${formatTokens(usage.contextUsed)} / ${formatTokens(usage.contextWindow)} · ${Math.round(percent)}%`
              : formatTokens(usage.contextUsed)}
          </span>
        </div>
        {hasWindow ? (
          <div
            className="usage-bar"
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(width)}
          >
            <div className={`usage-bar-fill ${threshold}`} style={style} />
          </div>
        ) : null}
      </div>
      <div className="usage-metrics">
        {metrics.map((metric) => (
          <div className="usage-metric" key={metric.label}>
            <span className="usage-metric-label">{metric.label}</span>
            <span className="usage-metric-value">{metric.value}</span>
          </div>
        ))}
      </div>
    </section>
  );
}

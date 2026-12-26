import { useEffect, useRef, useState } from 'react';
import type { QueueItem } from '../types';

function queueLabel(item: QueueItem): string {
  const text = item.text.trim();
  if (text) return text;
  const names = (item.attachments ?? []).map((att) => att.name).filter(Boolean);
  return names.length ? names.join(', ') : 'Attachment';
}

function moveActionFocus(event: React.KeyboardEvent<HTMLDivElement>) {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
  const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('.queue-action'));
  if (!buttons.length) return;
  const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
  if (index < 0) return;
  const delta = event.key === 'ArrowRight' ? 1 : -1;
  const next = (index + delta + buttons.length) % buttons.length;
  event.preventDefault();
  event.stopPropagation();
  buttons[next]?.focus();
}

export function QueueStrip({
  items,
  showActions = false,
  onCloseActions,
  onSendNow,
  onCancel,
}: {
  items: QueueItem[];
  showActions?: boolean;
  onCloseActions?: () => void;
  onSendNow: (id: string) => void;
  onCancel: (id: string) => void;
}) {
  const [openId, setOpenId] = useState<string | null>(null);
  const stripRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (showActions) {
      stripRef.current?.querySelector<HTMLButtonElement>('.queue-action')?.focus();
    }
  }, [showActions]);

  if (!items.length) return null;

  return (
    <div className="queue-strip" role="list" aria-label="Queued messages" ref={stripRef}>
      <div className="queue-head" role="presentation">
        <span className="queue-title">Queued ({items.length})</span>
        <span className="queue-hint">Alt+Q</span>
      </div>
      {items.map((item, index) => {
        const open = showActions || openId === item.id;
        const label = queueLabel(item);
        const files = item.attachments?.length ?? 0;
        return (
          <div className={`queue-item${open ? ' open' : ''}`} key={item.id} role="listitem">
            <button
              className="queue-item-main"
              title={label}
              aria-expanded={open}
              onClick={() => {
                if (showActions) {
                  onCloseActions?.();
                  return;
                }
                setOpenId(open ? null : item.id);
              }}
            >
              <span className="queue-index">{index + 1}</span>
              <span className="queue-text">{label}</span>
              {files > 0 ? (
                <span className="queue-attachments">
                  {files} file{files > 1 ? 's' : ''}
                </span>
              ) : null}
            </button>
            {open ? (
              <div className="queue-actions" onKeyDown={moveActionFocus}>
                <button
                  className="queue-action"
                  onClick={() => {
                    setOpenId(null);
                    onSendNow(item.id);
                  }}
                >
                  Send now
                </button>
                <button
                  className="queue-action danger"
                  onClick={() => {
                    setOpenId(null);
                    onCancel(item.id);
                  }}
                >
                  Cancel &amp; edit
                </button>
              </div>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

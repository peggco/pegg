import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { Search } from 'lucide-react';

export interface ModelSelectOption {
  key: string;
  label: string;
  provider?: string;
  group?: string;
  active?: boolean;
  data?: unknown;
}

interface ModelSelectProps {
  selectedLabel: string;
  selectedProvider?: string;
  options: ModelSelectOption[];
  onSelect: (option: ModelSelectOption) => void;
  onOpen?: () => void;
  searchPlaceholder?: string;
  emptyLabel?: string;
  loading?: boolean;
}

export function ModelSelect({
  selectedLabel,
  selectedProvider,
  options,
  onSelect,
  onOpen,
  searchPlaceholder,
  emptyLabel,
  loading,
}: ModelSelectProps) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const boxRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointer = (event: MouseEvent) => {
      if (!boxRef.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    window.addEventListener('mousedown', onPointer);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onPointer);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter((option) =>
      `${option.label} ${option.provider ?? ''}`.toLowerCase().includes(q),
    );
  }, [options, query]);

  const toggle = () => {
    setOpen((current) => {
      const next = !current;
      if (next) {
        setQuery('');
        onOpen?.();
      }
      return next;
    });
  };

  return (
    <div className="model-select" ref={boxRef}>
      <button
        type="button"
        className="select model-select-trigger"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={toggle}
      >
        <span className="model-select-label">{selectedLabel}</span>
        {selectedProvider ? <span className="model-id">{selectedProvider}</span> : null}
      </button>
      {open ? (
        <div className="popover model-select-popover" role="listbox">
          <div className="popover-search">
            <Search size={13} />
            <input
              autoFocus
              value={query}
              placeholder={searchPlaceholder ?? 'Search models'}
              onChange={(event) => setQuery(event.target.value)}
            />
          </div>
          {filtered.map((option, index) => {
            const showGroup = Boolean(
              option.group && (index === 0 || filtered[index - 1].group !== option.group),
            );
            return (
              <Fragment key={option.key}>
                {showGroup ? <div className="popover-label">{option.group}</div> : null}
                <button
                  type="button"
                  className={`popover-item${option.active ? ' active' : ''}`}
                  data-key={option.key}
                  onClick={() => {
                    onSelect(option);
                    setOpen(false);
                    setQuery('');
                  }}
                >
                  <span>{option.label}</span>
                  {option.provider ? <span className="model-id">{option.provider}</span> : null}
                  {option.active ? <span className="check">✓</span> : null}
                </button>
              </Fragment>
            );
          })}
          {!filtered.length ? (
            <div className="settings-footnote model-select-empty">
              {loading ? 'Loading models…' : emptyLabel ?? 'No models found'}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

import { useEffect, useMemo, useRef, useState } from 'react';
import {
  activeWorkLabel,
  collectActiveWork,
  findActiveShellTool,
  shellCommand,
  shellOutput,
  type ActiveShellWork,
  type ActiveSubagentWork,
} from '../activeWork';
import type { ChatState } from '../state';

type Entry =
  | { kind: 'shell'; shell: ActiveShellWork }
  | { kind: 'subagent'; subagent: ActiveSubagentWork };

function cleanOutput(text: string): string {
  return text
    .replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/g, '')
    .replace(/\r\n/g, '\n')
    .replace(/\r/g, '\n');
}

interface ShellOutputLine {
  text: string;
  kind: 'stdout' | 'stderr';
}

function parseShellOutput(text: string): { lines: ShellOutputLine[]; exitCode?: number } {
  const lines: ShellOutputLine[] = [];
  let section: 'stdout' | 'stderr' = 'stdout';
  let exitCode: number | undefined;
  for (const line of text.split('\n')) {
    const exit = line.match(/^Exit code:\s*(-?\d+)\s*$/);
    if (exit) {
      exitCode = Number(exit[1]);
      continue;
    }
    if (/^stdout:\s*$/.test(line)) {
      section = 'stdout';
      continue;
    }
    if (/^stderr:\s*$/.test(line)) {
      section = 'stderr';
      continue;
    }
    lines.push({ text: line, kind: section });
  }
  while (lines.length && lines[lines.length - 1].text === '') lines.pop();
  return { lines, exitCode };
}

export function ActiveWorkControl({
  state,
  onOpenTask,
}: {
  state: ChatState;
  onOpenTask: (agentId: string, name?: string) => void;
}) {
  const work = useMemo(() => collectActiveWork(state.items), [state.items]);
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState(0);
  const [detailId, setDetailId] = useState<string | null>(null);
  const outputRef = useRef<HTMLDivElement>(null);
  const followOutput = useRef(true);

  const entries = useMemo<Entry[]>(
    () => [
      ...work.shells.map((shell) => ({ kind: 'shell' as const, shell })),
      ...work.subagents.map((subagent) => ({ kind: 'subagent' as const, subagent })),
    ],
    [work],
  );
  const detailTool = detailId ? findActiveShellTool(state.items, detailId) : undefined;
  const detailShell = detailId ? work.shells.find((shell) => shell.id === detailId) : undefined;

  useEffect(() => {
    if (!open || detailId || entries.length > 0) return;
    setOpen(false);
  }, [open, detailId, entries.length]);

  useEffect(() => {
    if (selected >= entries.length) setSelected(Math.max(entries.length - 1, 0));
  }, [entries.length, selected]);

  const activate = (entry: Entry | undefined) => {
    if (!entry) return;
    if (entry.kind === 'shell') {
      setDetailId(entry.shell.id);
      return;
    }
    if (entry.subagent.agentId) {
      setOpen(false);
      setDetailId(null);
      onOpenTask(entry.subagent.agentId, entry.subagent.name);
    }
  };

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopImmediatePropagation();
        if (detailId) {
          setDetailId(null);
        } else {
          setOpen(false);
        }
        return;
      }
      if (detailId) return;
      if (event.key === 'ArrowDown') {
        event.preventDefault();
        event.stopImmediatePropagation();
        setSelected((index) => Math.min(index + 1, Math.max(entries.length - 1, 0)));
      } else if (event.key === 'ArrowUp') {
        event.preventDefault();
        event.stopImmediatePropagation();
        setSelected((index) => Math.max(index - 1, 0));
      } else if (event.key === 'Enter' && entries[selected]) {
        event.preventDefault();
        event.stopImmediatePropagation();
        activate(entries[selected]);
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  });

  const outputText = detailTool ? cleanOutput(shellOutput(detailTool)) : '';
  const output = outputText;
  const parsedOutput = useMemo(() => parseShellOutput(outputText), [outputText]);
  const streaming = detailTool?.status === 'pending' || detailTool?.status === 'in_progress';
  const failed = detailTool?.status === 'failed' || detailTool?.status === 'cancelled' || Boolean(detailTool?.error);
  const running = streaming || detailTool?.status === 'running';
  const dotStatus = failed ? 'failed' : running ? 'in_progress' : 'completed';
  useEffect(() => {
    if (detailId) followOutput.current = true;
  }, [detailId]);
  useEffect(() => {
    if (!open || !detailId || !streaming || !followOutput.current || !outputRef.current) return;
    outputRef.current.scrollTop = outputRef.current.scrollHeight;
  }, [open, detailId, streaming, output]);

  const label = activeWorkLabel(work.shells.length, work.subagents.length);
  if (!label && !open) return null;

  return (
    <>
      {label ? (
        <button
          className="composer-pill active-work-pill"
          title="Active shells and subagents"
          onClick={() => {
            setOpen(true);
            setDetailId(null);
            setSelected(0);
          }}
        >
          <span className="active-work-shimmer">{label}</span>
        </button>
      ) : null}

      {open && (
        <div
          className="active-work-overlay"
          onMouseDown={(event) => {
            if (event.target !== event.currentTarget) return;
            if (detailId) setDetailId(null);
            else setOpen(false);
          }}
        >
          <section
            className={`active-work-modal${detailId && detailTool ? ' active-work-shell-modal bash-card' : ''}`}
            role="dialog"
            aria-label="Active work"
          >
            {detailId && detailTool ? (
              <>
                <div className="bash-head">
                  <button
                    className="active-work-back"
                    onClick={() => setDetailId(null)}
                    title="Back to active work"
                  >
                    ← Back
                  </button>
                  <span className="bash-dots" aria-hidden="true">
                    <i />
                    <i />
                    <i />
                  </span>
                  <span className="bash-icon" aria-hidden="true">
                    &gt;_
                  </span>
                  <span className="bash-title">bash</span>
                  {detailShell?.source || detailTool.agentName ? (
                    <span className="bash-agent">{detailShell?.source || detailTool.agentName}</span>
                  ) : null}
                  <span className="bash-spacer" />
                  {running ? <span className="bash-status running">running</span> : null}
                  {failed ? <span className="bash-status failed">failed</span> : null}
                  <span className={`bash-dot ${dotStatus}`} />
                  <button
                    className="active-work-close"
                    onClick={() => {
                      setOpen(false);
                      setDetailId(null);
                    }}
                    title="Close"
                  >
                    ×
                  </button>
                </div>
                <div
                  className="bash-body active-work-output active-work-shell-body"
                  ref={outputRef}
                  onScroll={(event) => {
                    const el = event.currentTarget;
                    followOutput.current = el.scrollTop + el.clientHeight >= el.scrollHeight - 6;
                  }}
                >
                  <div className="bash-cmd">
                    <span className="bash-prompt">$</span>
                    <span>{shellCommand(detailTool)}</span>
                  </div>
                  {parsedOutput.lines.length > 0 ? (
                    parsedOutput.lines.map((line, index) => (
                      <div
                        className={`bash-line${line.kind === 'stderr' ? ' bash-stderr' : ''}`}
                        key={index}
                      >
                        {line.text || '\u00a0'}
                      </div>
                    ))
                  ) : (
                    <div className="bash-line bash-muted">
                      {detailTool.error
                        ? cleanOutput(detailTool.error)
                        : running
                          ? 'Waiting for output…'
                          : 'No output'}
                    </div>
                  )}
                  {detailTool.error && parsedOutput.lines.length > 0 ? (
                    <div className="bash-line bash-error">{cleanOutput(detailTool.error)}</div>
                  ) : null}
                </div>
                <div className="bash-footer active-work-shell-foot">
                  {parsedOutput.exitCode !== undefined ? (
                    <span className={`bash-exit ${parsedOutput.exitCode === 0 ? 'ok' : 'bad'}`}>
                      exit {parsedOutput.exitCode}
                    </span>
                  ) : null}
                  <span className="bash-spacer" />
                  <span className="active-work-shell-hint">↑/↓ scroll · Esc back</span>
                </div>
              </>
            ) : (
              <>
                <div className="active-work-head">
                  <span className="active-work-title">Active work</span>
                  <span className="active-work-spacer" />
                  <button
                    className="active-work-close"
                    onClick={() => setOpen(false)}
                    title="Close"
                  >
                    ×
                  </button>
                </div>
                <div className="active-work-list">
                  {entries.length === 0 ? (
                    <div className="active-work-empty">No active work</div>
                  ) : null}
                  {work.shells.length > 0 ? <div className="active-work-section">Shells</div> : null}
                  {work.shells.map((shell) => {
                    const index = entries.findIndex(
                      (entry) => entry.kind === 'shell' && entry.shell.id === shell.id,
                    );
                    return (
                      <button
                        key={shell.key}
                        className={`active-work-row${selected === index ? ' selected' : ''}`}
                        onMouseEnter={() => setSelected(index)}
                        onClick={() => activate({ kind: 'shell', shell })}
                      >
                        <span className="active-work-row-mark">$</span>
                        <span className="active-work-row-main">{shell.command}</span>
                        {shell.source ? (
                          <span className="active-work-row-meta">{shell.source}</span>
                        ) : null}
                      </button>
                    );
                  })}
                  {work.subagents.length > 0 ? (
                    <div className="active-work-section">Subagents</div>
                  ) : null}
                  {work.subagents.map((subagent) => {
                    const index = entries.findIndex(
                      (entry) => entry.kind === 'subagent' && entry.subagent.key === subagent.key,
                    );
                    return (
                      <button
                        key={subagent.key}
                        className={`active-work-row${selected === index ? ' selected' : ''}`}
                        onMouseEnter={() => setSelected(index)}
                        onClick={() => activate({ kind: 'subagent', subagent })}
                      >
                        <span className="active-work-row-mark">◆</span>
                        <span className="active-work-row-name">{subagent.name}</span>
                        <span className="active-work-row-meta" title={[subagent.type, subagent.activity || 'starting subagent…'].filter(Boolean).join(' · ')}>
                          {[subagent.type, subagent.activity || 'starting subagent…']
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      </button>
                    );
                  })}
                </div>
                <div className="active-work-foot">↑/↓ navigate · Enter open · Esc close</div>
              </>
            )}
          </section>
        </div>
      )}
    </>
  );
}

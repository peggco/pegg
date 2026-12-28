import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowUp, ChevronDown, ChevronLeft, FileCode2, Image as ImageIcon, Mic, Paperclip, Search, X } from 'lucide-react';
import { api } from '../lib/bridge';
import {
  adjacentChip,
  caretOffset,
  editorText,
  endRange,
  flatten,
  focusRange,
  insertChip,
  insertPlainText,
  isChipNode,
  promptText,
  rangeForOffsets,
  removeChip,
  setEditorText,
  syncChipName,
} from '../lib/editor';
import { compactNumber } from '../lib/format';
import {
  createPromptHistory,
  handleHistoryKey,
  promptHistoryEntries,
  rememberPrompt,
  resetPromptHistory,
  type PromptHistory,
} from '../lib/history';
import { isSlashCommand, slashToken } from '../lib/slash';
import {
  attachFiles,
  cancelPrompt,
  cancelQueued,
  changeMode,
  changeModel,
  changeReasoning,
  errorText,
  installHubSkill,
  loadModels,
  queueSendNow,
  sendPrompt,
  toggleRecording,
} from '../state/actions';
import { store, useStore } from '../state/store';
import { useT } from '../lib/i18n';
import { ActiveWork } from './ActiveWork';
import type { Attachment, HubSkill, ModelEntry, PromptAttachment } from '../types';

type Menu = 'mode' | 'model' | 'reasoning' | null;

const MAX_EDITOR_HEIGHT = 220;

function resizeEditor(el: HTMLElement) {
  el.style.height = 'auto';
  const height = el.scrollHeight;
  if (height > 0) el.style.height = `${Math.min(height, MAX_EDITOR_HEIGHT)}px`;
}


const DEFAULT_COMMANDS = [
  { name: 'init', description: 'Explore this project and write a starting brief' },
  { name: 'review', description: 'Review the current changes' },
  { name: 'test', description: 'Run tests and fix failures' },
  { name: 'explain', description: 'Explain the code or selection' },
  { name: 'fix', description: 'Find and fix a bug' },
  { name: 'plan', description: 'Plan the change before editing' },
  { name: 'commit', description: 'Write a commit message for staged changes' },
];

const MODES: { id: 'auto' | 'plan' | 'build'; labelKey: string; hintKey: string }[] = [
  { id: 'auto', labelKey: 'composer.auto', hintKey: 'composer.autoHint' },
  { id: 'plan', labelKey: 'composer.plan', hintKey: 'composer.planHint' },
  { id: 'build', labelKey: 'composer.build', hintKey: 'composer.buildHint' },
];

function toPromptAttachment(att: Attachment): PromptAttachment {
  return {
    name: att.name,
    mediaType: att.mediaType,
    data: att.data,
    text: att.text,
    path: att.path,
    size: att.size,
  };
}

function moveQueueActionFocus(event: React.KeyboardEvent<HTMLDivElement>) {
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

export function Composer({
  autoFocus = false,
  compact = false,
  placeholder,
}: {
  autoFocus?: boolean;
  compact?: boolean;
  placeholder?: string;
}) {
  const running = useStore((s) => s.chat.running);
  const queue = useStore((s) => s.chat.queue);
  const mode = useStore((s) => s.chat.mode);
  const provider = useStore((s) => s.chat.provider);
  const model = useStore((s) => s.chat.model);
  const reasoningEffort = useStore((s) => s.chat.reasoningEffort);
  const commands = useStore((s) => s.chat.commands);
  const catalog = useStore((s) => s.commandsCatalog);
  const models = useStore((s) => s.models);
  const modelsLoading = useStore((s) => s.modelsLoading);
  const usage = useStore((s) => s.chat.usage);
  const sendOnEnter = useStore((s) => s.prefs.sendOnEnter);
  const focusKey = useStore((s) => s.composerFocus);
  const workspace = useStore((s) => s.workspace);
  const chatSession = useStore((s) => `${s.chat.acpId ?? ''}:${s.chat.peggId ?? ''}`);
  const chatLoading = useStore((s) => s.chat.loading);

  const t = useT();
  const placeholderText = placeholder?.trim() || (compact ? t('composer.reply') : t('composer.placeholder'));
  const [text, setText] = useState('');
  const [caret, setCaret] = useState(0);
  const [chipCount, setChipCount] = useState(0);
  const [attachments, setAttachments] = useState<Attachment[]>([]);
  const [focused, setFocused] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [menu, setMenu] = useState<Menu>(null);
  const [modelProvider, setModelProvider] = useState<string | null>(null);
  const [modelSearch, setModelSearch] = useState('');
  const [modelSearchOpen, setModelSearchOpen] = useState(false);
  const [modelSearchIndex, setModelSearchIndex] = useState(0);
  const [openQueueId, setOpenQueueId] = useState<string | null>(null);
  const [showAllQueueActions, setShowAllQueueActions] = useState(false);
  const [slashIndex, setSlashIndex] = useState(0);
  const [dismissed, setDismissed] = useState<{ start: number; query: string } | null>(null);
  const [remoteSkills, setRemoteSkills] = useState<HubSkill[]>([]);
  const [remoteLoading, setRemoteLoading] = useState(false);
  const [hubBusy, setHubBusy] = useState(false);
  const [mention, setMention] = useState<{ start: number; query: string } | null>(null);
  const [mentionFiles, setMentionFiles] = useState<string[]>([]);
  const [mentionIndex, setMentionIndex] = useState(0);
  const editorRef = useRef<HTMLDivElement>(null);
  const composingRef = useRef(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const queueStripRef = useRef<HTMLDivElement>(null);
  const modelSearchRef = useRef<HTMLInputElement>(null);
  const mentionRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const slashRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const historyRef = useRef<PromptHistory>(createPromptHistory());
  const historySession = useRef('');

  /**
   * Re-reads the contenteditable buffer. Chips serialize to a space here (the
   * prompt form is only produced in `submit`), so a caret sitting after a chip
   * can never look like an open `/query` token and the hub search stays closed.
   */
  const sync = () => {
    const el = editorRef.current;
    if (!el) {
      setText('');
      setCaret(0);
      setChipCount(0);
      return;
    }
    const value = editorText(el);
    const caretAt = caretOffset(el) ?? value.length;
    const chips = el.querySelectorAll('[data-chip]').length;
    setText(value);
    setCaret(caretAt);
    setChipCount(chips);
    el.dataset.empty = value.trim() === '' && chips === 0 ? 'true' : 'false';
    resizeEditor(el);
    const match = value.slice(0, caretAt).match(/(^|[\s(])@([^\s@]*)$/);
    if (match) {
      const next = { start: caretAt - match[2].length - 1, query: match[2] };
      setMention((prev) => (prev && prev.start === next.start && prev.query === next.query ? prev : next));
    } else {
      setMention(null);
    }
  };

  const token = useMemo(() => (caret < text.length ? null : slashToken(text)), [text, caret]);
  const tokenVisible =
    token !== null && !(dismissed && dismissed.start === token.start && dismissed.query === token.query);
  const slashQuery = tokenVisible && token ? token.query.toLowerCase() : null;

  const slashItems = useMemo(() => {
    if (slashQuery === null) return [];
    const merged = [...commands];
    for (const item of [...catalog, ...DEFAULT_COMMANDS]) {
      const index = merged.findIndex((c) => c.name === item.name);
      if (index < 0) merged.push(item);
      else if (!isSlashCommand(merged[index]) && isSlashCommand(item)) merged[index] = item;
    }
    const filtered = merged.filter((c) => c.name.toLowerCase().includes(slashQuery));
    return [
      ...filtered.filter(isSlashCommand),
      ...filtered.filter((c) => !isSlashCommand(c)),
    ];
  }, [commands, catalog, slashQuery]);

  const slashCount = slashQuery === null ? 0 : slashItems.length + remoteSkills.length;

  const searchRemote =
    slashQuery !== null && !mention && slashItems.length === 0 && slashQuery.trim().length >= 2;

  useEffect(() => {
    if (!searchRemote) {
      setRemoteSkills([]);
      setRemoteLoading(false);
      return;
    }
    const query = slashQuery!.trim();
    let alive = true;
    setRemoteLoading(true);
    const timer = window.setTimeout(() => {
      api
        .SearchHubSkills(query, 8)
        .then((items) => {
          if (alive) setRemoteSkills(items);
        })
        .catch(() => {
          if (alive) setRemoteSkills([]);
        })
        .finally(() => {
          if (alive) setRemoteLoading(false);
        });
    }, 300);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [searchRemote, slashQuery]);

  useEffect(() => {
    if (autoFocus && editorRef.current) editorRef.current.focus();
  }, [autoFocus]);

  useEffect(() => {
    if (focusKey > 0 && editorRef.current) editorRef.current.focus();
  }, [focusKey]);

  useEffect(() => {
    if (chatLoading) return;
    let seen = 0;
    let first = '';
    const sync = () => {
      const entries = promptHistoryEntries(store.get().chat.items);
      if (historySession.current !== chatSession) {
        historySession.current = chatSession;
        historyRef.current = createPromptHistory(entries);
        seen = entries.length;
        first = entries[0] ?? '';
        return;
      }
      if (entries.length < seen || (entries[0] ?? '') !== first) {
        historyRef.current = createPromptHistory(entries);
        seen = entries.length;
        first = entries[0] ?? '';
        return;
      }
      if (entries.length > seen) {
        let next = historyRef.current;
        for (const prompt of entries.slice(seen)) next = rememberPrompt(next, prompt);
        historyRef.current = next;
        seen = entries.length;
      }
    };
    sync();
    return store.subscribe(sync);
  }, [chatSession, chatLoading]);

  useEffect(() => {
    const el = editorRef.current;
    if (!el) return;
    el.dataset.empty = editorText(el).trim() === '' ? 'true' : 'false';
    resizeEditor(el);
  }, []);

  useEffect(() => {
    setSlashIndex(0);
  }, [slashQuery]);

  useEffect(() => {
    if (slashIndex >= slashCount && slashCount > 0) setSlashIndex(0);
  }, [slashIndex, slashCount]);

  useEffect(() => {
    setMentionIndex(0);
  }, [mention?.query]);

  useEffect(() => {
    if (!mention) {
      setMentionFiles([]);
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      api
        .SearchFiles(mention.query, 12)
        .then((files) => {
          if (!cancelled) setMentionFiles(files ?? []);
        })
        .catch(() => {
          if (!cancelled) setMentionFiles([]);
        });
    }, 70);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [mention?.query]);

  useEffect(() => {
    mentionRefs.current[mentionIndex]?.scrollIntoView({ block: 'nearest' });
  }, [mentionIndex, mentionFiles.length]);

  useEffect(() => {
    slashRefs.current[slashIndex]?.scrollIntoView({ block: 'nearest' });
  }, [slashIndex, slashCount]);

  const commitChip = (name: string) => {
    const el = editorRef.current;
    if (!el || !token) return null;
    const start = token.start;
    const end = Math.min(text.length, start + 1 + token.query.length);
    const chip = insertChip(el, rangeForOffsets(el, start, end), name, t('composer.removeSkill'));
    setRemoteSkills([]);
    el.focus();
    sync();
    return chip;
  };

  const pickSlash = (index: number) => {
    if (index < slashItems.length) {
      const item = slashItems[index];
      if (item) commitChip(item.name);
      return;
    }
    const skill = remoteSkills[index - slashItems.length];
    if (!skill || hubBusy) return;
    const chip = commitChip(skill.name);
    if (!chip) return;
    setHubBusy(true);
    void (async () => {
      try {
        const res = await installHubSkill(skill.source, skill.skillId, 'global');
        const installed = (res.name ?? '').trim();
        if (installed && installed !== skill.name) syncChipName(chip, installed, t('composer.removeSkill'));
        sync();
      } catch (err) {
        chip.remove();
        editorRef.current?.focus();
        sync();
        store.toast('error', errorText(err));
      } finally {
        setHubBusy(false);
      }
    })();
  };

  const pickMention = (path: string) => {
    const el = editorRef.current;
    if (!el || !mention) return;
    const start = mention.start;
    const end = Math.min(text.length, start + 1 + mention.query.length);
    insertPlainText(el, `@${path} `, rangeForOffsets(el, start, end) ?? endRange(el));
    setMention(null);
    el.focus();
    sync();
    const full = workspace ? `${workspace.replace(/[\\/]+$/, '')}/${path}` : path;
    void api
      .ReadAttachment(full)
      .then((att) => {
        setAttachments((prev) =>
          prev.some((item) => item.path === att.path) ? prev : [...prev, att].slice(0, 8),
        );
      })
      .catch(() => undefined);
  };

  useEffect(() => {
    const onTranscript = (event: Event) => {
      const value = (event as CustomEvent<string>).detail ?? '';
      const el = editorRef.current;
      if (!el) return;
      const current = editorText(el);
      insertPlainText(el, current.trim() ? ` ${value}` : value, endRange(el));
      el.focus();
      sync();
    };
    const onAttachments = (event: Event) => {
      const items = (event as CustomEvent<Attachment[]>).detail ?? [];
      if (items.length) setAttachments((prev) => [...prev, ...items].slice(0, 8));
    };
    const onComposerText = (event: Event) => {
      const value = (event as CustomEvent<string>).detail ?? '';
      const el = editorRef.current;
      if (!el) return;
      setEditorText(el, value);
      el.focus();
      focusRange(endRange(el));
      sync();
    };
    const onQueueRestore = (event: Event) => {
      const detail = (event as CustomEvent<{ text?: string; attachments?: Attachment[] }>).detail;
      if (!detail) return;
      const el = editorRef.current;
      if (el && detail.text !== undefined) {
        setEditorText(el, detail.text);
        el.focus();
        focusRange(endRange(el));
      }
      if (detail.attachments?.length) {
        setAttachments((prev) => [...prev, ...(detail.attachments ?? [])].slice(0, 8));
      }
      sync();
    };
    window.addEventListener('pegg:transcript', onTranscript);
    window.addEventListener('pegg:attachments', onAttachments);
    window.addEventListener('pegg:composer-text', onComposerText);
    window.addEventListener('pegg:queue-restore', onQueueRestore);
    return () => {
      window.removeEventListener('pegg:transcript', onTranscript);
      window.removeEventListener('pegg:attachments', onAttachments);
      window.removeEventListener('pegg:composer-text', onComposerText);
      window.removeEventListener('pegg:queue-restore', onQueueRestore);
    };
  }, []);

  useEffect(() => {
    if (!menu) return;
    const close = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!rootRef.current?.contains(target) || editorRef.current?.contains(target)) {
        setMenu(null);
      }
    };
    window.addEventListener('mousedown', close);
    return () => window.removeEventListener('mousedown', close);
  }, [menu]);

  useEffect(() => {
    if (menu !== 'model') {
      setModelProvider(null);
      setModelSearch('');
      setModelSearchOpen(false);
      setModelSearchIndex(0);
    }
  }, [menu]);

  useEffect(() => {
    if (menu !== 'model' || !models.length) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.repeat || event.isComposing) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target;
      if (target instanceof Node && editorRef.current?.contains(target)) return;
      if (target instanceof Element && target.closest('.popover-search')) return;
      if (event.key.length !== 1) return;
      event.preventDefault();
      event.stopPropagation();
      setModelSearchOpen(true);
      setModelSearchIndex(0);
      setModelSearch((current) => current + event.key);
      requestAnimationFrame(() => modelSearchRef.current?.focus());
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [menu, models.length]);

  useEffect(() => {
    if (!modelSearchOpen) return;
    rootRef.current
      ?.querySelector('.popover')
      ?.querySelector('.popover-item.active')
      ?.scrollIntoView({ block: 'nearest' });
  }, [modelSearchOpen, modelSearchIndex, modelSearch]);

  useEffect(() => {
    if (queue.length === 0) setShowAllQueueActions(false);
  }, [queue.length]);

  useEffect(() => {
    setOpenQueueId(null);
    setShowAllQueueActions(false);
  }, [chatSession]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.repeat) return;
      if (
        event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.shiftKey &&
        (event.code === 'KeyQ' || event.key.toLowerCase() === 'q')
      ) {
        if (queue.length === 0) return;
        event.preventDefault();
        event.stopPropagation();
        setShowAllQueueActions((value) => !value);
        return;
      }
      if (event.key === 'Escape' && showAllQueueActions) {
        event.preventDefault();
        event.stopPropagation();
        setShowAllQueueActions(false);
        editorRef.current?.focus();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [queue.length, showAllQueueActions]);

  useEffect(() => {
    if (!showAllQueueActions) return;
    queueStripRef.current?.querySelector<HTMLButtonElement>('.queue-action')?.focus();
  }, [showAllQueueActions]);

  const canSend = Boolean(text.trim() || chipCount > 0 || attachments.length);

  const submit = () => {
    const el = editorRef.current;
    if (!el || hubBusy) return;
    const value = promptText(el).trim();
    if (!value && !attachments.length) return;
    if (!workspace) {
      store.toast('warn', 'Choose a project folder first');
      return;
    }
    historyRef.current = rememberPrompt(historyRef.current, value);
    const payload = attachments.map(toPromptAttachment);
    setEditorText(el, '');
    setAttachments([]);
    setMention(null);
    setMenu(null);
    sync();
    void sendPrompt({ text: value, attachments: payload });
  };

  const pickFiles = async () => {
    const files = await attachFiles();
    if (files.length) setAttachments((prev) => [...prev, ...files].slice(0, 8));
  };

  const selectionCollapsed = () => {
    const selection = window.getSelection();
    return !selection || selection.rangeCount === 0 || selection.isCollapsed;
  };

  const resetHistoryOnCaretMove = () => {
    const history = historyRef.current;
    if (history.index >= history.entries.length) return;
    const el = editorRef.current;
    if (!el) return;
    const value = editorText(el);
    const caretAt = caretOffset(el);
    if (caretAt === null || caretAt !== value.length || !selectionCollapsed()) {
      historyRef.current = resetPromptHistory(history);
    }
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const native = event.nativeEvent as KeyboardEvent;
    if (native.isComposing || native.keyCode === 229) return;
    if (event.key === 'Escape') {
      setMenu(null);
      setMention(null);
      setRemoteSkills([]);
      if (token) setDismissed(token);
      return;
    }
    if (mention && mentionFiles.length && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
      event.preventDefault();
      setMentionIndex((i) => {
        const next = event.key === 'ArrowDown' ? i + 1 : i - 1;
        return (next + mentionFiles.length) % mentionFiles.length;
      });
      return;
    }
    if (mention && mentionFiles.length && event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      pickMention(mentionFiles[mentionIndex]);
      return;
    }
    if (slashCount > 0 && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
      event.preventDefault();
      setSlashIndex((i) => {
        const next = event.key === 'ArrowDown' ? i + 1 : i - 1;
        return (next + slashCount) % slashCount;
      });
      return;
    }
    if (
      historyRef.current.index < historyRef.current.entries.length &&
      ['ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(event.key)
    ) {
      historyRef.current = resetPromptHistory(historyRef.current);
    }
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      const el = editorRef.current;
      const value = el ? editorText(el) : text;
      const caretAt = el ? caretOffset(el) : null;
      const popupOpen =
        Boolean(mention) ||
        (slashQuery !== null && (slashItems.length > 0 || remoteSkills.length > 0 || remoteLoading));
      const outcome = handleHistoryKey(
        {
          history: historyRef.current,
          value,
          selectionCollapsed: selectionCollapsed(),
          caretAtEnd: caretAt === null || caretAt === value.length,
          popupOpen,
        },
        event.key,
      );
      historyRef.current = outcome.history;
      if (outcome.handled) {
        event.preventDefault();
        if (outcome.text !== value && el) {
          setEditorText(el, outcome.text);
          el.focus();
          focusRange(endRange(el));
          sync();
          const recalledToken = slashToken(outcome.text);
          if (recalledToken) setDismissed(recalledToken);
          setMention(null);
          setRemoteSkills([]);
        }
        return;
      }
    }
    if (
      event.key === 'Enter' &&
      !event.shiftKey &&
      !event.metaKey &&
      !event.ctrlKey &&
      slashQuery !== null &&
      remoteLoading &&
      slashCount === 0
    ) {
      event.preventDefault();
      return;
    }
    if (slashCount > 0 && event.key === 'Enter' && !event.shiftKey && !event.metaKey && !event.ctrlKey) {
      event.preventDefault();
      pickSlash(slashIndex);
      return;
    }
    if (event.key === 'Enter' && event.shiftKey) {
      event.preventDefault();
      const el = editorRef.current;
      if (el) insertPlainText(el, '\n');
      sync();
      return;
    }
    if ((event.key === 'Backspace' || event.key === 'Delete') && !event.metaKey && !event.ctrlKey) {
      const el = editorRef.current;
      const chip = el ? adjacentChip(el, event.key === 'Backspace' ? 'before' : 'after') : null;
      if (el && chip) {
        event.preventDefault();
        removeChip(chip);
        sync();
        return;
      }
    }
    const send = event.key === 'Enter' && !event.shiftKey && (event.metaKey || event.ctrlKey || sendOnEnter);
    if (send) {
      event.preventDefault();
      submit();
    }
  };

  const onEditorInput = () => {
    const el = editorRef.current;
    if (el && !composingRef.current) flatten(el);
    historyRef.current = resetPromptHistory(historyRef.current);
    setDismissed(null);
    sync();
  };

  const onEditorPaste = (event: React.ClipboardEvent<HTMLDivElement>) => {
    event.preventDefault();
    const el = editorRef.current;
    if (!el) return;
    const value = event.clipboardData.getData('text/plain');
    insertPlainText(el, value.replace(/\r\n?/g, '\n'));
    sync();
  };

  const onEditorMouseDown = (event: React.MouseEvent<HTMLDivElement>) => {
    const target = event.target as HTMLElement | null;
    const remove = target?.closest('[data-chip-remove]');
    if (!remove) return;
    const chip = remove.closest('[data-chip]');
    if (!isChipNode(chip)) return;
    event.preventDefault();
    removeChip(chip);
    editorRef.current?.focus();
    sync();
  };

  const onEditorBeforeInput = (event: React.FormEvent<HTMLDivElement>) => {
    const type = (event.nativeEvent as InputEvent).inputType;
    if (type === 'formatBold' || type === 'formatItalic' || type === 'formatUnderline' || type === 'insertFromDrop') {
      event.preventDefault();
    }
  };

  const modelProviders = useMemo(() => {
    const providers: { name: string; count: number }[] = [];
    for (const entry of models) {
      const existing = providers.find((item) => item.name === entry.provider);
      if (existing) existing.count += 1;
      else providers.push({ name: entry.provider, count: 1 });
    }
    return providers;
  }, [models]);
  const visibleModels = useMemo(
    () => (modelProvider ? models.filter((entry) => entry.provider === modelProvider) : models),
    [models, modelProvider],
  );
  const currentModelLabel = model || t('composer.model');
  const modeLabel = t(MODES.find((m) => m.id === mode)?.labelKey ?? 'composer.auto');
  const showProviderSuffix = Boolean(provider) && modelProviders.length > 1;
  const searchResults = useMemo(() => {
    const query = modelSearch.trim().toLowerCase();
    if (!query) return [];
    return models.filter((entry) => {
      const id = entry.model.id.toLowerCase();
      const name = (entry.model.name ?? '').toLowerCase();
      return id.includes(query) || name.includes(query);
    });
  }, [models, modelSearch]);
  const allModelsSorted = useMemo(() => {
    const label = (entry: ModelEntry) => (entry.model.name || entry.model.id).toLowerCase();
    return [...models].sort((a, b) => label(a).localeCompare(label(b)));
  }, [models]);
  const searchList = modelSearch.trim() ? searchResults : allModelsSorted;
  const currentModelEntry = useMemo(
    () => models.find((entry) => entry.provider === provider && entry.model.id === model),
    [models, provider, model],
  );
  const reasoningOptions = useMemo(
    () => currentModelEntry?.reasoningEfforts ?? [],
    [currentModelEntry],
  );

  const openModelSearch = () => {
    setModelSearchOpen(true);
    setModelSearchIndex(0);
    requestAnimationFrame(() => modelSearchRef.current?.focus());
  };

  const selectModelEntry = (entry: ModelEntry) => {
    setMenu(null);
    setModelProvider(null);
    setModelSearch('');
    setModelSearchOpen(false);
    setModelSearchIndex(0);
    void changeModel(entry.provider, entry.model.id);
  };

  const onSearchKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const count = searchList.length;
      if (!count) return;
      const delta = event.key === 'ArrowDown' ? 1 : -1;
      setModelSearchIndex((current) => (current + delta + count) % count);
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      const pick = searchList[modelSearchIndex] ?? searchList[0];
      if (pick) selectModelEntry(pick);
      return;
    }
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      if (modelSearch) {
        setModelSearch('');
        setModelSearchIndex(0);
        return;
      }
      setModelSearchOpen(false);
      setMenu(null);
    }
  };

  return (
    <>
      {queue.length ? (
        <div className="queue-strip" role="list" aria-label="Queued messages" ref={queueStripRef}>
          <div className="queue-head" role="presentation">
            <span className="queue-title">Queued ({queue.length})</span>
            <span className="queue-hint">Alt+Q</span>
          </div>
          {queue.map((item, index) => {
            const open = showAllQueueActions || openQueueId === item.id;
            const label =
              item.text.trim() ||
              item.attachments?.map((att) => att.name).join(', ') ||
              'Attachment';
            const files = item.attachments?.length ?? 0;
            return (
              <div className={`queue-item${open ? ' open' : ''}`} key={item.id} role="listitem">
                <button
                  className="queue-item-main"
                  title={label}
                  aria-expanded={open}
                  onClick={() => {
                    if (showAllQueueActions) {
                      setShowAllQueueActions(false);
                      setOpenQueueId(null);
                      return;
                    }
                    setOpenQueueId(open ? null : item.id);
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
                  <div className="queue-actions" onKeyDown={moveQueueActionFocus}>
                    <button
                      className="queue-action"
                      onClick={() => {
                        setOpenQueueId(null);
                        setShowAllQueueActions(false);
                        void queueSendNow(item.id);
                      }}
                    >
                      Send now
                    </button>
                    <button
                      className="queue-action danger"
                      onClick={() => {
                        setOpenQueueId(null);
                        setShowAllQueueActions(false);
                        void cancelQueued(item.id);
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
      ) : null}
      <div
        ref={rootRef}
        className={`composer${focused ? ' focused' : ''}${dragging ? ' dragging' : ''}`}
      onDragOver={(event) => {
        event.preventDefault();
        setDragging(true);
      }}
      onDragLeave={(event) => {
        if (event.currentTarget === event.target) setDragging(false);
      }}
      onDrop={(event) => {
        event.preventDefault();
        setDragging(false);
      }}
    >
      {attachments.length ? (
        <div className="composer-attachments">
          {attachments.map((att, index) => (
            <span className="attachment" key={`${att.name}-${index}`} title={att.path ?? att.name}>
              {att.mediaType.startsWith('image/') && att.data ? (
                <img src={`data:${att.mediaType};base64,${att.data}`} alt="" />
              ) : (
                <ImageIcon size={13} />
              )}
              <span className="name">{att.name}</span>
              <button
                aria-label={`Remove ${att.name}`}
                onClick={() => setAttachments((prev) => prev.filter((_, i) => i !== index))}
              >
                <X size={11} />
              </button>
            </span>
          ))}
        </div>
      ) : null}

      <div
        ref={editorRef}
        className="composer-input"
        role="textbox"
        aria-multiline="true"
        aria-label={placeholderText}
        contentEditable
        suppressContentEditableWarning
        spellCheck
        data-placeholder={placeholderText}
        data-empty="true"
        onInput={onEditorInput}
        onBeforeInput={onEditorBeforeInput}
        onKeyDown={onKeyDown}
        onKeyUp={(event) => {
          if (['ArrowDown', 'ArrowUp', 'Escape', 'Tab'].includes(event.key)) return;
          sync();
        }}
        onPaste={onEditorPaste}
        onClick={() => {
          sync();
          resetHistoryOnCaretMove();
        }}
        onMouseDown={onEditorMouseDown}
        onMouseUp={() => {
          sync();
          resetHistoryOnCaretMove();
        }}
        onFocus={() => {
          setMenu(null);
          setFocused(true);
        }}
        onBlur={() => setFocused(false)}
        onCompositionStart={() => {
          composingRef.current = true;
        }}
        onCompositionEnd={() => {
          composingRef.current = false;
          const el = editorRef.current;
          if (el) flatten(el);
          sync();
        }}
      />

      {mention && mentionFiles.length ? (
        <div
          className="slash-menu"
          role="listbox"
          aria-label="Files"
          onWheel={(event) => event.stopPropagation()}
        >
          <div className="popover-label">{t('welcome.files')}</div>
          {mentionFiles.map((path, index) => (
            <button
              key={path}
              ref={(el) => {
                mentionRefs.current[index] = el;
              }}
              className={`slash-item${index === mentionIndex ? ' active' : ''}`}
              onMouseDown={(event) => {
                event.preventDefault();
                pickMention(path);
              }}
            >
              <FileCode2 size={13} style={{ color: 'var(--pg-muted)', flex: 'none' }} />
              <span className="desc" style={{ flex: 1 }}>
                {path}
              </span>
            </button>
          ))}
        </div>
      ) : null}

      {slashQuery !== null && (slashItems.length > 0 || remoteSkills.length > 0 || remoteLoading) && !mention ? (
        <div className="slash-menu" role="listbox" aria-label="Slash commands">
          {slashItems.map((item, index) => (
            <button
              key={item.name}
              ref={(el) => {
                slashRefs.current[index] = el;
              }}
              className={`slash-item command${index === slashIndex ? ' active' : ''}`}
              onMouseDown={(event) => {
                event.preventDefault();
                pickSlash(index);
              }}
            >
              <span className="cmd">/{item.name}</span>
              <span className="desc">{item.description}</span>
            </button>
          ))}
          {!slashItems.length && remoteLoading && !remoteSkills.length ? (
            <div className="slash-loading">
              <span className="spinner" /> {t('common.loading')}
            </div>
          ) : null}
          {remoteSkills.map((item, index) => {
            const itemIndex = slashItems.length + index;
            return (
              <button
                key={`${item.source}-${item.skillId}`}
                ref={(el) => {
                  slashRefs.current[itemIndex] = el;
                }}
                className={`slash-item command hub${itemIndex === slashIndex ? ' active' : ''}`}
                onMouseDown={(event) => {
                  event.preventDefault();
                  pickSlash(itemIndex);
                }}
              >
                <span className="cmd">/{item.name}</span>
                <span className="desc">
                  {item.source}
                  <span className="hub-badge">{t('skills.hub')}</span>
                  <span className="hub-hint">{t('skills.fromHub')}</span>
                </span>
              </button>
            );
          })}
        </div>
      ) : null}

      <div className="composer-bar">
        <div className="composer-tools">
          <button className="tool-btn" title={t('composer.attach')} aria-label={t('composer.attach')} onClick={() => void pickFiles()}>
            <Paperclip size={15} />
          </button>

          <div style={{ position: 'relative' }}>
            <button
              className={`pill-btn${menu === 'mode' ? ' active' : ''}`}
              onClick={() => setMenu(menu === 'mode' ? null : 'mode')}
              title={t('composer.mode')}
            >
              <span>{modeLabel}</span>
              <ChevronDown size={12} />
            </button>
            {menu === 'mode' ? (
              <div className="popover" style={{ bottom: 'calc(100% + 6px)', left: 0 }}>
                <div className="popover-label">{t('composer.mode')}</div>
                {MODES.map((m) => (
                  <button
                    key={m.id}
                    className={`popover-item${mode === m.id ? ' active' : ''}`}
                    onClick={() => {
                      setMenu(null);
                      void changeMode(m.id);
                    }}
                  >
                    <span>{t(m.labelKey)}</span>
                    <span className="model-id" style={{ marginLeft: 'auto' }}>
                      {t(m.hintKey)}
                    </span>
                  </button>
                ))}
              </div>
            ) : null}
          </div>
          <ActiveWork />
        </div>

        <div className="composer-spacer" />

        {usage.used > 0 ? (
          <div
            className="usage-meter"
            title={`${compactNumber(usage.used)} tokens${usage.cost ? ` · $${usage.cost.toFixed(4)}` : ''}`}
          >
            <span
              className="usage-ring"
              style={{
                ['--pct' as string]: `${usage.size ? Math.min(100, (usage.used / usage.size) * 100) : 0}%`,
              }}
            />
            {compactNumber(usage.used)}
          </div>
        ) : null}

        {reasoningOptions.length > 0 ? (
          <div style={{ position: 'relative' }}>
            <button
              className={`pill-btn${menu === 'reasoning' ? ' active' : ''}`}
              onClick={() => setMenu(menu === 'reasoning' ? null : 'reasoning')}
              title={t('composer.reasoning')}
            >
              <span>{reasoningEffort || t('composer.reasoning')}</span>
              <ChevronDown size={12} />
            </button>
            {menu === 'reasoning' ? (
              <div className="popover" style={{ bottom: 'calc(100% + 6px)', right: 0, minWidth: 220 }}>
                <div className="popover-head upper">
                  <span className="popover-title">{t('composer.reasoning')}</span>
                </div>
                <button
                  className={`popover-item${!reasoningEffort ? ' active' : ''}`}
                  onClick={() => {
                    setMenu(null);
                    void changeReasoning('');
                  }}
                >
                  <span>{t('composer.reasoningDefault')}</span>
                  {!reasoningEffort ? <span className="check">✓</span> : null}
                </button>
                {reasoningOptions.map((option) => (
                  <button
                    key={option}
                    className={`popover-item${reasoningEffort === option ? ' active' : ''}`}
                    onClick={() => {
                      setMenu(null);
                      void changeReasoning(option);
                    }}
                  >
                    <span>{option}</span>
                    {reasoningEffort === option ? <span className="check">✓</span> : null}
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}

        <div style={{ position: 'relative' }}>
          <button
            className={`pill-btn${menu === 'model' ? ' active' : ''}`}
            onClick={() => {
              if (menu === 'model') {
                setMenu(null);
                setModelProvider(null);
                return;
              }
              setMenu('model');
              setModelProvider(null);
              if (!models.length) void loadModels();
            }}
            title={provider ? `${provider} / ${model}` : t('composer.chooseModel')}
          >
            <span>{currentModelLabel}</span>
            {showProviderSuffix ? <span className="pill-provider">/{provider}</span> : null}
            <ChevronDown size={12} />
          </button>
          {menu === 'model' ? (
            <div className="popover" style={{ bottom: 'calc(100% + 6px)', right: 0, minWidth: 280 }}>
              {modelsLoading ? (
                <div className="popover-label">…</div>
              ) : !models.length ? (
                <>
                  <div className="popover-label">{t('composer.model')}</div>
                  <div style={{ padding: '8px 9px', color: 'var(--pg-muted)', fontSize: 12 }}>
                    {t('composer.noModels')}
                  </div>
                </>
              ) : modelSearchOpen ? (
                <>
                  <div className="popover-search">
                    <Search size={13} />
                    <input
                      ref={modelSearchRef}
                      value={modelSearch}
                      placeholder={t('composer.searchModels')}
                      onChange={(event) => {
                        setModelSearch(event.target.value);
                        setModelSearchIndex(0);
                      }}
                      onKeyDown={onSearchKeyDown}
                    />
                    {modelSearch ? (
                      <button
                        type="button"
                        className="popover-search-clear"
                        aria-label={t('composer.clearSearch')}
                        onClick={() => {
                          setModelSearch('');
                          setModelSearchIndex(0);
                          modelSearchRef.current?.focus();
                        }}
                      >
                        <X size={12} />
                      </button>
                    ) : null}
                  </div>
                  {searchList.map((entry, index) => (
                    <button
                      key={`${entry.provider}-${entry.model.id}`}
                      className={`popover-item${index === modelSearchIndex ? ' active' : ''}`}
                      onMouseEnter={() => setModelSearchIndex(index)}
                      onClick={() => selectModelEntry(entry)}
                    >
                      <span>{entry.model.name || entry.model.id}</span>
                      <span className="model-id">{entry.provider}</span>
                    </button>
                  ))}
                </>
              ) : modelProviders.length > 1 && modelProvider === null ? (
                <>
                  <div className="popover-head upper">
                    <span className="popover-title">{t('composer.providers')}</span>
                    <button
                      type="button"
                      className="popover-search-btn"
                      aria-label={t('composer.search')}
                      title={t('composer.search')}
                      onClick={openModelSearch}
                    >
                      <Search size={13} />
                    </button>
                  </div>
                  {modelProviders.map((entry) => (
                    <button
                      key={entry.name}
                      className={`popover-item${provider === entry.name ? ' active' : ''}`}
                      onClick={() => setModelProvider(entry.name)}
                    >
                      <span>{entry.name}</span>
                      <span className="model-id" style={{ marginLeft: 'auto' }}>
                        {entry.count}
                      </span>
                    </button>
                  ))}
                </>
              ) : (
                <>
                  <div className="popover-head">
                    {modelProviders.length > 1 ? (
                      <button
                        type="button"
                        className="popover-back"
                        aria-label={t('composer.back')}
                        title={t('composer.back')}
                        onClick={() => setModelProvider(null)}
                      >
                        <ChevronLeft size={13} />
                      </button>
                    ) : null}
                    <span className="popover-title">{modelProvider ?? t('composer.model')}</span>
                    <button
                      type="button"
                      className="popover-search-btn"
                      aria-label={t('composer.search')}
                      title={t('composer.search')}
                      onClick={openModelSearch}
                    >
                      <Search size={13} />
                    </button>
                  </div>
                  {visibleModels.map((entry) => {
                    const id = entry.model.id;
                    const label = entry.model.name || id;
                    const active = provider === entry.provider && model === id;
                    return (
                      <button
                        key={`${entry.provider}-${id}`}
                        className={`popover-item${active ? ' active' : ''}`}
                        onClick={() => selectModelEntry(entry)}
                      >
                        <span>{label}</span>
                        {active ? <span className="check">✓</span> : null}
                      </button>
                    );
                  })}
                </>
              )}
            </div>
          ) : null}
        </div>

        <button
          className="tool-btn"
          title="Voice input"
          aria-label="Voice input"
          onClick={() => void toggleRecording()}
        >
          <Mic size={16} />
        </button>

        {running && canSend ? (
          <button
            className="send-btn"
            aria-label="Queue message"
            onClick={submit}
            title="Queue message"
          >
            <ArrowUp size={17} />
          </button>
        ) : null}
        <button
          className={`send-btn${running ? ' stop' : ''}`}
          disabled={!running && !canSend}
          aria-label={running ? t('composer.stop') : t('composer.send')}
          onClick={running ? () => void cancelPrompt() : submit}
          title={running ? t('composer.stop') : t('composer.send')}
        >
          {running ? (
            <span
              style={{
                width: 9,
                height: 9,
                background: 'currentColor',
                borderRadius: 2,
                display: 'block',
              }}
            />
          ) : (
            <ArrowUp size={17} />
          )}
        </button>
      </div>
    </div>
    </>
  );
}

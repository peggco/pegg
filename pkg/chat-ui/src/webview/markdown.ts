import { Marked } from 'marked';
import hljs from 'highlight.js/lib/common';
import DOMPurify from 'dompurify';

const AUTO_LANGUAGES = [
  'go',
  'typescript',
  'javascript',
  'bash',
  'json',
  'python',
  'rust',
  'sql',
  'yaml',
  'css',
  'html',
  'markdown',
];

const SAFE_HREF = /^(?:https?:\/\/|file:\/\/)/i;

const marked = new Marked({
  gfm: true,
  breaks: true,
  renderer: {
    code({ text, lang }) {
      const language = (lang ?? '').trim().split(/\s+/)[0].toLowerCase();
      let highlighted: string;
      try {
        if (language && hljs.getLanguage(language)) {
          highlighted = hljs.highlight(text, { language, ignoreIllegals: true }).value;
        } else if (!language && text.length < 24000) {
          highlighted = hljs.highlightAuto(text, AUTO_LANGUAGES).value;
        } else {
          highlighted = escapeHtml(text);
        }
      } catch {
        highlighted = escapeHtml(text);
      }
      const label = language || 'code';
      return `<div class="code-block pg-code" data-code-block="true"><div class="code-label pg-code-head"><span class="pg-code-lang">${escapeHtml(
        label,
      )}</span><button class="pg-copy" type="button" data-copy-code="true" aria-label="Copy code">Copy</button></div><pre><code class="hljs${
        language ? ` language-${escapeHtml(language)}` : ''
      }">${highlighted}</code></pre></div>`;
    },
    link({ href, title, tokens }) {
      const text = this.parser.parseInline(tokens);
      const safe = escapeAttr(href ?? '');
      const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
      return `<a href="${safe}"${titleAttr} data-href="${safe}">${text}</a>`;
    },
  },
});

let hookInstalled = false;
function installHook(): void {
  if (hookInstalled) return;
  hookInstalled = true;
  DOMPurify.addHook('afterSanitizeAttributes', (node) => {
    if (node.tagName === 'BUTTON') {
      const copyControl =
        node.classList.contains('pg-copy') &&
        node.getAttribute('type') === 'button' &&
        node.getAttribute('data-copy-code') === 'true' &&
        node.closest('.pg-code-head') !== null &&
        node.closest('.pg-code') !== null;
      if (!copyControl) {
        node.remove();
      }
      return;
    }
    if (node.tagName === 'A') {
      const dataHref = node.getAttribute('data-href');
      if (dataHref !== null && !SAFE_HREF.test(dataHref)) {
        node.removeAttribute('data-href');
      }
      node.setAttribute('target', '_blank');
      node.setAttribute('rel', 'noreferrer noopener');
    }
  });
}

export function renderMarkdown(text: string): string {
  installHook();
  const html = marked.parse(text ?? '', { async: false }) as string;
  return DOMPurify.sanitize(html, {
    ADD_ATTR: ['data-href', 'target', 'rel', 'data-copy-code', 'data-code-block'],
    ADD_TAGS: ['button'],
    FORBID_TAGS: ['style', 'form', 'input'],
  });
}

export function stripAnsi(text: string): string {
  return text.replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/g, '').replace(/\r/g, '');
}

export function languageForPath(path: string): string {
  const ext = (path.split('.').pop() ?? '').toLowerCase();
  const map: Record<string, string> = {
    go: 'go',
    ts: 'typescript',
    tsx: 'typescript',
    js: 'javascript',
    jsx: 'javascript',
    py: 'python',
    rs: 'rust',
    java: 'java',
    kt: 'kotlin',
    kts: 'kotlin',
    rb: 'ruby',
    php: 'php',
    swift: 'swift',
    cs: 'csharp',
    c: 'c',
    h: 'c',
    cpp: 'cpp',
    hpp: 'cpp',
    sh: 'bash',
    bash: 'bash',
    zsh: 'bash',
    fish: 'bash',
    sql: 'sql',
    json: 'json',
    yaml: 'yaml',
    yml: 'yaml',
    toml: 'ini',
    ini: 'ini',
    css: 'css',
    scss: 'scss',
    html: 'xml',
    xml: 'xml',
    md: 'markdown',
    dockerfile: 'dockerfile',
    makefile: 'makefile',
  };
  return map[ext] ?? '';
}

export function highlightCode(code: string, language?: string): string {
  const lang = (language ?? '').trim().toLowerCase();
  try {
    if (lang && hljs.getLanguage(lang)) {
      return hljs.highlight(code, { language: lang, ignoreIllegals: true }).value;
    }
    if (code.length < 24000) {
      return hljs.highlightAuto(code, AUTO_LANGUAGES).value;
    }
    return escapeHtml(code);
  } catch {
    return escapeHtml(code);
  }
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function escapeAttr(value: string): string {
  return escapeHtml(value).replace(/'/g, '&#39;');
}

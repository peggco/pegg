import { describe, expect, it } from 'vitest';
import { renderMarkdown } from '../../../../chat-ui/src/webview/markdown';

const fixture = [
  '```go',
  'fmt.Println("hi")',
  '```',
  '',
  '| A | B |',
  '|---|---|',
  '| 1 | 2 |',
  '',
  'See [the docs](https://example.com/docs) for more.',
].join('\n');

describe('markdown rendering', () => {
  it('renders fenced code with a copy control', () => {
    const html = renderMarkdown('```go\nfmt.Println("hi")\n```');
    expect(html).toContain('data-copy-code');
    expect(html).toContain('hljs');
    expect(html).toContain('Println');
    expect(html).toContain('language-go');
  });

  it('renders links with inline text and safe attributes', () => {
    const html = renderMarkdown('See [the docs](https://example.com/docs) for more.');
    expect(html).toContain('href="https://example.com/docs"');
    expect(html).toContain('data-href="https://example.com/docs"');
    expect(html).toContain('the docs');
    expect(html).toContain('target="_blank"');
    expect(html).toContain('rel="noreferrer noopener"');
  });

  it('renders the shared fixture consistently', () => {
    const html = renderMarkdown(fixture);
    expect(html).toContain('code-block pg-code');
    expect(html).toContain('data-code-block="true"');
    expect(html).toContain('<table>');
    expect(html).toContain('<th>A</th>');
    expect(html).toContain('href="https://example.com/docs"');
    expect(html).toContain('target="_blank"');
    expect(html).toContain('rel="noreferrer noopener"');
  });

  it('sanitizes scripts and unsafe elements', () => {
    const html = renderMarkdown(
      '<script>alert(1)</script><style>body{}</style><form><input value="x"></form><button>fake</button><p>safe</p>',
    );
    expect(html).not.toContain('<script');
    expect(html).not.toContain('<style');
    expect(html).not.toContain('<form');
    expect(html).not.toContain('<input');
    expect(html).not.toContain('fake');
    expect(html).toContain('safe');
  });

  it('drops unsafe link protocols', () => {
    const html = renderMarkdown('[bad](javascript:alert(1))');
    expect(html).not.toContain('javascript:');
    expect(html).not.toContain('data-href=');
  });

  it('keeps only the generated copy control', () => {
    const html = renderMarkdown('```go\nfmt.Println("hi")\n```');
    expect(html).toContain('<button class="pg-copy" type="button" data-copy-code="true"');
    expect(html.match(/<button/g)).toHaveLength(1);
  });
});

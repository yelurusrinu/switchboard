import { describe, expect, it } from 'vitest';
import { emailHtml } from './emailHtml';

// What the editor holds, as the browser showed it after pasting a table (classes from the app's own stylesheet).
const EDITOR =
  '<table class="my-2 w-full border-collapse text-left" style="min-width: 50px;"><colgroup><col style="min-width: 25px;"><col style="min-width: 25px;"></colgroup><tbody>' +
  '<tr><th class="border border-border bg-bg-muted/40 px-2 py-1 font-medium" colspan="1" rowspan="1"><p>Candidate</p></th><th class="border border-border px-2 py-1" colspan="1" rowspan="1"><p>Status</p></th></tr>' +
  '<tr><td class="border border-border px-2 py-1 align-top" colspan="1" rowspan="1"><p>RH609955</p></td><td class="border border-border px-2 py-1 align-top" colspan="1" rowspan="1"><p><strong>Pending</strong></p></td></tr></tbody></table>' +
  '<blockquote class="border-l-2 border-brand-500/40 pl-3 italic text-fg-muted my-2"><p>quoted</p></blockquote>' +
  '<p>Run <code class="rounded bg-bg-muted/60 px-1 py-0.5 font-mono text-[12px]">ls -la</code> via <a target="_blank" rel="noopener noreferrer nofollow" class="text-brand-300 underline" href="https://x.example/a">link</a></p>';

describe('the reply as an email', () => {
  const out = emailHtml(EDITOR);

  it('carries a table\'s borders and padding inline, because the recipient has none of the app\'s CSS', () => {
    expect(out).toMatch(/<table style="[^"]*border-collapse:collapse/);
    expect(out).toMatch(/<td style="border:1px solid #cccccc;padding:4px 8px/);
    expect(out).toMatch(/<th style="[^"]*background-color:#f3f4f6/);
    // The cells' own text, without the editor's wrapping paragraph.
    expect(out).toContain('>RH609955</td>');
    expect(out).toContain('<strong>Pending</strong></td>');
  });

  it('drops the app\'s classes and sizing leftovers, which mean nothing in a mail client', () => {
    expect(out).not.toContain('class=');
    expect(out).not.toContain('colgroup');
    expect(out).not.toContain('min-width');
    expect(out).not.toContain('colspan="1"');
    expect(out).not.toContain('target=');
    expect(out).not.toContain('nofollow');
  });

  it('styles a quote and code inline, and keeps links and bold as they were', () => {
    expect(out).toMatch(/<blockquote style="[^"]*border-left:1px solid #cccccc/);
    expect(out).toMatch(/<code style="[^"]*font-family:Menlo/);
    expect(out).toContain('<a href="https://x.example/a">link</a>');
  });

  it('leaves plain typed text exactly as it was', () => {
    expect(emailHtml('<p>Hi <b>Asha</b>,</p><p>Thanks.</p>')).toBe('<p>Hi <b>Asha</b>,</p><p>Thanks.</p>');
    expect(emailHtml('')).toBe('');
  });

  it('keeps colspan when it is not 1, and a code block\'s inner code is not styled twice', () => {
    expect(emailHtml('<table><tbody><tr><td colspan="2">wide</td></tr></tbody></table>')).toContain('colspan="2"');
    const block = emailHtml('<pre class="x"><code>a = 1</code></pre>');
    expect(block.match(/font-family/g)?.length).toBe(1);
  });
});

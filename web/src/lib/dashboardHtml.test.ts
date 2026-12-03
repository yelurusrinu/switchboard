import { describe, expect, it } from 'vitest';
import { cleanDashboardHtml, safeCss, safeHref } from './dashboardHtml';

/** The browser's own lock on a dashboard: whatever the server let through, nothing that can run or reach out is drawn. */
const page = (body: string, css = '') => `<!doctype html><html><head><style>${css}</style></head><body>${body}</body></html>`;

describe('a dashboard made safe to draw', () => {
  it('keeps the layout, text, links to messages and inline icons', () => {
    const { html, css } = cleanDashboardHtml(page(
      `<section class="w" style="border-radius:14px"><header><span class="badge">✉️</span><h2>Mail</h2><b>3</b></header><a href="dispatch:item/gmail-1">Priya: KYC</a><svg viewBox="0 0 10 10"><circle cx="5" cy="5" r="4" fill="#3b82f6"/></svg></section>`,
      '.w{background:var(--card)}',
    ));
    expect(html).toContain('<h2>Mail</h2>');
    expect(html).toContain('href="#item:gmail-1"');
    expect(html).toContain('✉️');
    expect(html).toContain('<circle');
    expect(html).toContain('border-radius:14px');
    expect(css).toContain('.w{background:var(--card)}');
  });

  it('drops scripts, frames, forms, inputs and every on-handler', () => {
    const { html } = cleanDashboardHtml(page(
      `<script>alert(1)</script><iframe src="https://x.example"></iframe><object data="x"></object><embed src="x"><form action="https://x.example"><input name=a><button>go</button></form><h1 onclick="x()" onmouseover="y()">Title</h1><p onload="z()">text</p>`,
    ));
    for (const bad of ['<script', 'alert(1)', '<iframe', '<object', '<embed', '<form', '<input', '<button', 'onclick', 'onmouseover', 'onload']) {
      expect(html.toLowerCase(), bad).not.toContain(bad);
    }
    expect(html).toContain('Title');
    expect(html).toContain('text');
  });

  it('turns every link that is not a message into nothing', () => {
    const { html } = cleanDashboardHtml(page(
      `<a href="https://evil.example">a</a><a href="javascript:alert(1)">b</a><a href=" JaVaScRiPt:alert(1)">c</a><a href="data:text/html,x">d</a><a href="//evil.example">e</a><a href="dispatch:item/ok-1">f</a>`,
    ));
    expect(html).not.toContain('evil.example');
    expect(html.toLowerCase()).not.toContain('javascript');
    expect(html).not.toContain('data:text');
    expect((html.match(/href=/g) ?? []).length).toBe(1);
    expect(html).toContain('href="#item:ok-1"');
  });

  it('refuses the link forms that could pass for a message', () => {
    expect(safeHref('dispatch:item/gmail-1')).toBe('#item:gmail-1');
    // The ids that really exist: Outlook's end in = and ~2, Teams' carry : and @.
    expect(safeHref('dispatch:item/outlook-conv-AAQkADhk=~2')).toBe('#item:outlook-conv-AAQkADhk%3D~2');
    expect(safeHref('dispatch:item/teams-19:0313@unq.gbl.spaces')).toBe('#item:teams-19%3A0313%40unq.gbl.spaces');
    expect(safeHref('dispatch:item/' + 'a'.repeat(201))).toBeNull();
    expect(safeHref('dispatch:item/a b')).toBeNull();
    expect(safeHref('dispatch:item/<script>')).toBeNull();
    expect(safeHref('dispatch:item/')).toBeNull();
    expect(safeHref('https://x.example')).toBeNull();
    expect(safeHref('#item:x')).toBeNull();
  });

  it('removes images from the web and remote css, keeps local colors', () => {
    const css = safeCss('@import url(https://x.example/a.css);.a{background:url(https://x.example/p.png);color:red}.b{behavior:url(x.htc);width:expression(alert(1));-moz-binding:url(x)}.c{background:url(data:image/png;base64,AAAA)}');
    expect(css).not.toContain('x.example');
    expect(css).not.toContain('@import');
    expect(css.toLowerCase()).not.toContain('expression');
    expect(css.toLowerCase()).not.toContain('behavior');
    expect(css.toLowerCase()).not.toContain('moz-binding');
    expect(css).toContain('color:red');
    expect(css).toContain('data:image/png');
    const { html } = cleanDashboardHtml(page(`<img src="https://x.example/t.gif"><div style="background:url(https://x.example/q.png)">x</div>`));
    expect(html).not.toContain('<img');
    expect(html).not.toContain('x.example');
  });

  it('keeps the text of an unknown wrapper but never the tags that run', () => {
    const { html } = cleanDashboardHtml(page(`<custom-card><p>inside</p></custom-card><template><p>hidden</p></template><noscript>no</noscript>`));
    expect(html).toContain('inside');
    expect(html).not.toContain('custom-card');
    expect(html).not.toContain('hidden');
  });
});

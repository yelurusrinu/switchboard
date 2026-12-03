/**
 * @vitest-environment jsdom
 */
import { beforeEach, describe, expect, it } from 'vitest';
import SOURCE from '../../../mac/whatsapp/loader.js?raw';
import READER from '../../../mac/whatsapp/reader.js?raw';

/**
 * The loader behind "Load older messages" (mac/whatsapp/loader.js). It is the only code that acts on the WhatsApp page, so the
 * rule is strict: it may click a chat in the chat list and scroll the open chat to its top, and nothing else. It never types,
 * sends, reacts, deletes, forwards, calls the network or runs by itself. The reader (which runs all the time) stays look-only.
 */
const code = SOURCE.replace(/\/\/.*$/gm, '').replace(/\/\*[\s\S]*?\*\//g, '');

describe('the loader only opens a chat and scrolls', () => {
  const forbidden: [string, RegExp][] = [
    ['typing or editing', /execCommand|\.value\s*=|innerHTML\s*=|textContent\s*=|innerText\s*=|\.submit\s*\(|sendKeys/],
    ['key or input events', /new\s+(Keyboard|Input|Focus|Custom)Event/],
    ['focus', /\.focus\s*\(|\.blur\s*\(/],
    ['network', /\bfetch\s*\(|XMLHttpRequest|WebSocket|sendBeacon|postMessage/],
    ['storage', /localStorage|sessionStorage|indexedDB|document\.cookie/],
    ['timers (nothing runs by itself)', /setInterval|setTimeout|requestAnimationFrame|MutationObserver/],
    ['eval', /\beval\s*\(|new\s+Function/],
    ['send, attach, reactions, forwarding, deleting or menus', /send|attach|reaction|forward|delete|menu|data-icon/i],
  ];
  for (const [name, re] of forbidden) it(`has no ${name}`, () => expect(re.test(code), `${name} found in loader.js`).toBe(false));

  it('only LOOKS for the message box (to know a chat is open): it is never pressed, focused or written to', () => {
    // It appears once, inside a selector string handed to querySelectorAll, and nowhere else.
    const uses = [...code.matchAll(/contenteditable/g)].length;
    expect(uses).toBe(2);
    expect(code).toMatch(/querySelectorAll\(\s*'\[contenteditable="true"\]\[aria-label\*="message" i\], \[contenteditable="true"\]\[role="textbox"\]'/);
    expect(/boxes\[[^\]]*\]\s*\.(click|focus|blur|value|textContent|innerText|innerHTML)/.test(code)).toBe(false);
  });

  it('presses in exactly one place: a chat title in the chat list, with mouse events only', () => {
    expect([...code.matchAll(/press\(([^)]*)\)/g)].map((m) => m[1]).filter((x) => x !== 'el')).toEqual(['span']);
    expect([...code.matchAll(/new (\w+Event)/g)].map((m) => m[1]).sort()).toEqual(['MouseEvent', 'PointerEvent']);
    expect([...code.matchAll(/'(pointerdown|mousedown|pointerup|mouseup|click)'/g)].map((m) => m[1])).toEqual(['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click']);
    expect(code).toContain("pane.querySelectorAll('span[title]')");
    expect([...code.matchAll(/dispatchEvent\(([^)]*)\)/g)].map((m) => m[1])).toEqual(['ev']);
    expect(code).toContain("document.querySelector('#pane-side')");
  });
  it('scrolls in exactly one way: the open chat to its top', () => {
    expect([...code.matchAll(/scroll\w*\s*=/g)].map((m) => m[0].replace(/\s/g, ''))).toEqual(['scrollTop=']);
    expect([...code.matchAll(/\.scrollTop\s*=\s*(\S+);/g)].map((m) => m[1])).toEqual(['0']);
  });
  it('adds one object to the window and nothing else', () => {
    expect([...code.matchAll(/window\.(\w+)\s*=/g)].map((m) => m[1])).toEqual(['__dispatchWhatsAppLoader']);
  });
  it('is a different script from the reader, which still never acts', () => {
    expect(READER.replace(/\/\/.*$/gm, '')).not.toMatch(/\.click\s*\(/);
    expect(READER.replace(/\/\/.*$/gm, '')).not.toMatch(/scrollTop\s*=/);
  });
});

// Today's WhatsApp Web, as read from the live page: no #main and no <header>. The open conversation holds a title with "Group
// info <name>", date separators, sender buttons ("Open chat details for ...") between rows, role="row" messages with the time as
// their last text, and a message box. The chat list is in #pane-side.
function page(opts: { open?: string; rows?: number } = {}) {
  const rows = opts.rows ?? 3;
  document.body.innerHTML = `
    <div id="pane-side"><div role="row"><span title="Ops team">Ops team</span></div><div role="row"><span title="Family">Family</span></div></div>
    ${
      opts.open
        ? `<div class="app"><div class="header"><button aria-label="Group info ${opts.open}"></button><span>${opts.open}</span></div><div id="conv">
      <div id="scroller" style="overflow-y:auto"><div>Today</div>
        <button aria-label="Open chat details for Ravi"></button>
        ${Array.from({ length: rows }, (_, i) => `<div role="row"><div><span>message ${i}</span><span>8:2${i} AM</span></div></div>`).join('')}
      </div>
      <div contenteditable="true" role="textbox" aria-label="Type a message"></div></div></div>`
        : ''
    }`;
  const sc = document.getElementById('scroller') as HTMLElement | null;
  if (sc) {
    Object.defineProperty(sc, 'scrollHeight', { value: 1000, configurable: true });
    Object.defineProperty(sc, 'clientHeight', { value: 300, configurable: true });
    sc.style.overflowY = 'auto';
    sc.scrollTop = 400;
  }
  return sc as HTMLElement;
}
type Loader = { open: (n: string) => string; up: () => { ok: boolean; messages: number; atTop: boolean; phone?: boolean }; openName: () => string };
function load(): Loader {
  // eslint-disable-next-line no-new-func
  new Function(SOURCE)();
  return (window as unknown as { __dispatchWhatsAppLoader: Loader }).__dispatchWhatsAppLoader;
}

describe('the loader on a page laid out like WhatsApp Web', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    // jsdom has no PointerEvent (WebKit does): a mouse event with the same name stands in for it.
    if (!('PointerEvent' in globalThis)) (globalThis as unknown as { PointerEvent: unknown }).PointerEvent = class extends MouseEvent {};
  });
  it('opens the named chat from the list, and says so', () => {
    page();
    const seen: string[] = [];
    document.querySelectorAll('#pane-side span[title]').forEach((e) => ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click'].forEach((t) => e.addEventListener(t, () => seen.push(`${t}:${e.getAttribute('title')}`))));
    expect(load().open('Family')).toBe('opening');
    // A real press: WhatsApp opens a chat on the press, so a bare click would do nothing.
    expect(seen).toEqual(['pointerdown:Family', 'mousedown:Family', 'pointerup:Family', 'mouseup:Family', 'click:Family']);
  });
  it('finds the chat whatever its case or spacing', () => {
    page();
    expect(load().open('  family ')).toBe('opening');
  });
  it('does nothing when that chat is already open', () => {
    page({ open: 'Ops team' });
    let clicks = 0;
    document.addEventListener('click', () => clicks++, true);
    expect(load().open('Ops team')).toBe('open');
    expect(clicks).toBe(0);
  });
  it('says notfound for a chat that is not in the list, nolist when there is no list, and presses nothing', () => {
    page();
    let clicks = 0;
    document.addEventListener('click', () => clicks++, true);
    expect(load().open('Nobody')).toBe('notfound');
    expect(load().open('')).toBe('notfound');
    document.body.innerHTML = '<div id="conv"></div>';
    expect(load().open('Family')).toBe('nolist');
    expect(clicks).toBe(0);
  });
  it('scrolls the open chat to its top and reports the messages drawn', () => {
    const sc = page({ open: 'Ops team' });
    const r = load().up();
    expect(r).toMatchObject({ ok: true, messages: 3, atTop: false, phone: false });
    expect(sc.scrollTop).toBe(0);
    expect(load().up().atTop).toBe(true);
  });
  it('knows a chat is open on today\'s page, which has no #main and no header', () => {
    page({ open: 'Family' });
    expect(document.querySelector('#main')).toBeNull();
    expect(load().open('Family')).toBe('open');
    expect(load().openName()).toBe('Family');
  });
  it('knows a chat is open from its selected row when the conversation does not name it', () => {
    page({ open: 'Something else' });
    document.querySelectorAll('#pane-side [role="row"]')[1].setAttribute('aria-selected', 'true');
    expect(load().open('Family')).toBe('open');
  });
  it('does not take another chat for the open one', () => {
    page({ open: 'Ops team' });
    document.querySelectorAll('#pane-side [role="row"]')[0].setAttribute('aria-selected', 'true');
    expect(load().open('Family')).toBe('opening');
    expect(load().open('Ops team')).toBe('open');
  });
  it('describes the page for a failure message: structure only, never message text', () => {
    page({ open: 'Ops team' });
    const w = (window as unknown as { __dispatchWhatsAppLoader: { why: () => string } });
    load();
    const d = JSON.parse(w.__dispatchWhatsAppLoader.why());
    expect(d).toMatchObject({ conversation: true, rows: 3, scroller: true, listRows: 2 });
    expect(JSON.stringify(d)).not.toContain('message 0');
  });
  it('reports not ok when no chat is open', () => {
    page();
    expect(load().up().ok).toBe(false);
  });

  it('says so when WhatsApp offers to get older messages from the phone, and presses nothing', () => {
    page({ open: 'Ops team' });
    expect(load().up().phone).toBe(false);
    document.body.insertAdjacentHTML('beforeend', '<div id="notice">Click here to get older messages from your phone.</div>');
    let clicks = 0;
    document.addEventListener('click', () => clicks++, true);
    expect(load().up().phone).toBe(true);
    expect(clicks).toBe(0);
  });
});

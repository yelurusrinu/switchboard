/**
 * @vitest-environment jsdom
 */
import { beforeEach, describe, expect, it } from 'vitest';
import READER from '../../../mac/whatsapp/reader.js?raw';
import LOADER from '../../../mac/whatsapp/loader.js?raw';
import PAGE from './fixtures/whatsapp-live-2026-11-19.html?raw';

/**
 * The reader and loader run against a copy of the REAL WhatsApp Web page (19 Nov 2026), captured from the Mac app's window with
 * every word masked and every name replaced. This is the test that would have caught the bugs found on the live page: no #main
 * header for the name, the member list in the header's first titled span, rows without data-pre-plain-text.
 * To refresh it: put a wa-probe.js capture in ~/.jcode-manager/dev (see docs/PLAN-whatsapp.md) and save the html it returns.
 */
type Snap = { state: string; names: string[]; open: null | { name: string; messages: { who: string; when: string; text: string; fromMe: boolean }[] } };
type Loader = { open: (n: string) => string; up: () => { ok: boolean; messages: number; atTop: boolean }; openName: () => string; why: () => string };

const run = (): Snap => {
  // eslint-disable-next-line no-new-func
  new Function(READER)();
  return (window as unknown as { __dispatchWhatsAppRead: () => Snap }).__dispatchWhatsAppRead();
};
const loader = (): Loader => {
  // eslint-disable-next-line no-new-func
  new Function(LOADER)();
  return (window as unknown as { __dispatchWhatsAppLoader: Loader }).__dispatchWhatsAppLoader;
};

describe('the reader and loader on a captured copy of the real page', () => {
  beforeEach(() => {
    document.body.innerHTML = PAGE;
    if (!('PointerEvent' in globalThis)) (globalThis as unknown as { PointerEvent: unknown }).PointerEvent = class extends MouseEvent {};
  });

  it('the capture has the shape the bugs came from', () => {
    expect(PAGE).toContain('id="pane-side"');
    expect(PAGE).toContain('contenteditable');
    expect(document.querySelectorAll('[role="row"]').length).toBeGreaterThan(5);
  });

  it('reads the open chat, under its own name, with its messages', () => {
    const snap = run();
    expect(snap.state).toBe('ready');
    expect(snap.open, 'the open chat was not read').not.toBeNull();
    expect(snap.open!.messages.length).toBeGreaterThan(0);
    // Never the member list (a long "a, b, c, You" line).
    expect(snap.open!.name).not.toMatch(/, .*, /);
  });

  it('every message has a time and a date, and some text', () => {
    const m = run().open!.messages;
    for (const x of m) {
      expect(x.when, JSON.stringify(x)).toMatch(/\d{1,2}:\d{2}/);
      expect(x.text.length).toBeGreaterThan(0);
    }
  });

  it('the loader agrees that chat is open, finds the scrolling box, and can scroll it', () => {
    const l = loader();
    const why = JSON.parse(l.why());
    expect(why.conversation).toBe(true);
    expect(why.rows).toBeGreaterThan(0);
    const open = run().open!.name;
    // The chat it names is open, whatever list row it is.
    expect(['open', 'notfound']).toContain(l.open(open));
  });

  it('finds the scroll box of a SHORT chat, which fits its box and so does not overflow (the live failure)', () => {
    // Live page: the box has overflow-y: scroll and scrollHeight == clientHeight (632), with 2 messages in it.
    const rows = Array.from(document.querySelectorAll('[role="row"], [data-id]')).filter((r) => !r.closest('#pane-side'));
    expect(rows.length).toBeGreaterThan(0);
    const box = rows[0].parentElement!.closest('[tabindex="0"]') ?? rows[0].parentElement!;
    const el = box as HTMLElement;
    el.style.overflowY = 'scroll';
    Object.defineProperty(el, 'clientHeight', { configurable: true, value: 632 });
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 632 });
    const r = JSON.parse(loader().why());
    expect(r.scroller, JSON.stringify(r)).toBe(true);
  });
});

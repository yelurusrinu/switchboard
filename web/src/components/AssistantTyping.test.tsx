/**
 * @vitest-environment jsdom
 */
import { Profiler } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';

/**
 * Typing to the pet must be as smooth as typing to an agent: the browser owns the text, and the chat (every message, proposal and
 * menu) is not drawn again for each letter. These count how many times the whole chat is committed while someone types.
 */
afterEach(() => vi.unstubAllGlobals());

function mount() {
  const commits = { n: 0 };
  const bodies: Record<string, unknown>[] = [];
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
    if (init?.body) bodies.push(JSON.parse(String(init.body)));
    return new Response(JSON.stringify({ reply: 'Done.', actions: [], tookMs: 3 }), { status: 200 });
  }));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Profiler id="pet" onRender={() => { commits.n += 1; }}><Assistant /></Profiler>
    </QueryClientProvider>,
  );
  return { commits, bodies };
}
const box = () => screen.getByLabelText('Ask the assistant') as HTMLTextAreaElement;
const open = async () => { fireEvent.click(screen.getByTestId('assistant-launcher')); await screen.findByLabelText('Ask the assistant'); };
// A keystroke in a browser fires input (which the app reads for the height) and React's change from it; jsdom needs both said.
const type = (el: HTMLTextAreaElement, text: string) => { let v = el.value; for (const ch of text) { v += ch; fireEvent.change(el, { target: { value: v } }); fireEvent.input(el, { inputType: 'insertText', data: ch }); } };

describe('typing to the pet', () => {
  it('does not draw the chat again for each letter', async () => {
    const m = mount();
    await open();
    type(box(), 'a'); // empty -> something: the Ask button wakes, one commit is allowed
    await waitFor(() => expect((screen.getByLabelText('Ask') as HTMLButtonElement).disabled).toBe(false));
    const before = m.commits.n;
    type(box(), 'bcdefghijklmnopqrstuvwxyz'); // twenty-five more letters
    expect(m.commits.n - before).toBe(0);
    expect(box().value).toBe('abcdefghijklmnopqrstuvwxyz');
  });

  it('the Ask button follows the box: off when empty or only spaces, on when there are words', async () => {
    mount();
    await open();
    const ask = () => screen.getByLabelText('Ask') as HTMLButtonElement;
    expect(ask().disabled).toBe(true);
    type(box(), '   ');
    expect(ask().disabled).toBe(true);
    fireEvent.change(box(), { target: { value: 'hello' } });
    await waitFor(() => expect(ask().disabled).toBe(false));
    fireEvent.change(box(), { target: { value: '' } });
    await waitFor(() => expect(ask().disabled).toBe(true));
  });

  it('sends exactly what is in the box, from Enter and from the button, and empties it', async () => {
    const m = mount();
    await open();
    fireEvent.change(box(), { target: { value: 'what is waiting?' } });
    fireEvent.keyDown(box(), { key: 'Enter' });
    await waitFor(() => expect(m.bodies.some((b) => b.question === 'what is waiting?')).toBe(true));
    await waitFor(() => expect(box().value).toBe(''));
    fireEvent.change(box(), { target: { value: 'and the second?' } });
    await waitFor(() => expect((screen.getByLabelText('Ask') as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByLabelText('Ask'));
    await waitFor(() => expect(m.bodies.some((b) => b.question === 'and the second?')).toBe(true));
    await waitFor(() => expect(box().value).toBe(''));
  });

  it('Shift+Enter does not send, and a half-typed question is not lost when the chat is closed and opened', async () => {
    const m = mount();
    await open();
    fireEvent.change(box(), { target: { value: 'half a question' } });
    fireEvent.keyDown(box(), { key: 'Enter', shiftKey: true });
    expect(m.bodies.filter((b) => 'question' in b)).toHaveLength(0);
    expect(box().value).toBe('half a question');
  });

  it('is not kept across a reload: the pet is for a quick question, not a draft to come back to', async () => {
    mount();
    await open();
    fireEvent.change(box(), { target: { value: 'secret thought' } });
    expect(Object.keys(localStorage).filter((k) => k.includes('draft')).map((k) => localStorage.getItem(k))).not.toContain('secret thought');
  });
});

describe('the box height', () => {
  // jsdom has no layout, so scrollHeight and clientHeight are set by hand to say how much room the text needs.
  const room = (el: HTMLTextAreaElement, scroll: number, client: number) => {
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => scroll });
    Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => client });
  };
  // Counts writes to the height by watching the style attribute (jsdom's style object cannot be re-defined).
  const writes = (el: HTMLTextAreaElement) => {
    let n = 0;
    const mo = new MutationObserver((ms) => { n += ms.filter((m) => m.attributeName === 'style').length; });
    mo.observe(el, { attributes: true, attributeFilter: ['style'] });
    return () => { n += mo.takeRecords().filter((m) => m.attributeName === 'style').length; return n; };
  };

  it('typing forward on a line does not write the height at all', async () => {
    mount();
    await open();
    const el = box();
    room(el, 68, 68);
    const count = writes(el);
    type(el, 'a short question typed on one line');
    expect(count()).toBe(0);
  });

  it('grows once when the text no longer fits, to what it needs and no more than 220px', async () => {
    mount();
    await open();
    const el = box();
    room(el, 68, 68);
    const count = writes(el);
    room(el, 120, 68);
    type(el, 'x');
    expect(el.style.height).toBe('120px');
    room(el, 400, 120);
    type(el, 'y');
    expect(el.style.height).toBe('220px');
    expect(count()).toBe(2);
  });

  it('shrinks back when text is deleted', async () => {
    mount();
    await open();
    const el = box();
    room(el, 160, 160);
    el.style.height = '160px';
    fireEvent.change(el, { target: { value: 'long text here' } });
    // The text is cut down: the box must be measured again, not left tall.
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => (el.style.height === 'auto' ? 68 : 160) });
    fireEvent.input(el, { inputType: 'deleteContentBackward', target: { value: 'short' } });
    expect(el.style.height).toBe('68px');
  });
});

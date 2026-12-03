/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SessionDetail } from './SessionDetail';

// The wand in a session's message box, on the real session screen: it writes the next
// message from the session, rewrites what is typed, rewrites only the selection, and never
// sends: the message goes only when the person presses Send.

const snapshot = {
  sessionId: 's1', state: 'IDLE', connectionState: 'CONNECTED', provider: 'Claude', model: 'claude-sonnet-5', title: 'My session',
  workingDir: '/work/project', usage: { input: 100, output: 20, cacheReadInput: 5 }, attention: [], lastSeenAt: new Date().toISOString(), freshness: 'LIVE',
};
let calls: { url: string; method: string; body?: Record<string, unknown> }[] = [];
let reply = 'Fix the login bug in auth.go and add a test.';
const aborted: string[] = [];

function stub(slow = 0) {
  calls = [];
  aborted.length = 0;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const path = url.replace('/api/v1', '');
    const ok = (b: unknown, status = 200) => new Response(JSON.stringify(b), { status });
    if (path === '/sessions/s1/open') return ok(snapshot);
    if (path === '/sessions/s1/history') return ok({ sessionId: 's1', messages: [{ role: 'user', content: 'login is broken' }, { role: 'assistant', content: 'Which file?' }], freshness: 'LIVE' });
    if (path === '/sessions/s1/compose') {
      // A real fetch rejects when its signal aborts: so does this one.
      if (slow)
        await new Promise<void>((resolve, reject) => {
          const t = setTimeout(resolve, slow);
          init?.signal?.addEventListener('abort', () => (clearTimeout(t), aborted.push(url), reject(new DOMException('Aborted', 'AbortError'))));
        });
      return ok({ text: reply, tookMs: 5 });
    }
    if (path === '/sessions/s1/message') return ok({ accepted: true }, 202);
    return ok({});
  }));
}
const mount = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(<QueryClientProvider client={client}><SessionDetail sessionId="s1" events={[]} rehydrateKey={0} /></QueryClientProvider>);
};
const box = () => screen.getByLabelText('Message the agent') as HTMLTextAreaElement;
const wandBtn = () => screen.getByTestId('composer-wand');
const sent = () => calls.filter((c) => c.url.endsWith('/sessions/s1/message') && c.method === 'POST');

beforeEach(() => {
  window.localStorage.clear();
  window.localStorage.setItem('jcode-manager.token', 'test-token');
});
afterEach(() => vi.unstubAllGlobals());

describe('the wand in the session message box', () => {
  it('is in the toolbar under the box, as an icon with a word and no circle border', async () => {
    stub();
    mount();
    await screen.findByLabelText('Message the agent');
    const w = wandBtn();
    expect(w.className).not.toContain('rounded-full');
    expect(w.className).not.toContain('border');
    expect(w.textContent).toBe('Write');
    // Not floating inside the text box any more.
    expect(w.closest('.absolute')).toBeNull();
    // Below the text box (the toolbar), not over it.
    expect(box().compareDocumentPosition(w) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // And the Expand button is still the only control floating in the box's corner.
    expect(screen.getByLabelText('Expand the composer into a larger editor').closest('.absolute')).not.toBeNull();
  });

  it('writes the next message from the session', async () => {
    stub();
    mount();
    await screen.findByLabelText('Message the agent');
    expect(wandBtn().getAttribute('data-mode')).toBe('write');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe('Fix the login bug in auth.go and add a test.'));
    const asked = calls.find((c) => c.url.endsWith('/sessions/s1/compose'))!;
    expect(asked.body?.current).toBeUndefined();
    expect(asked.body?.selection).toBeUndefined();
    // Writing is not sending.
    expect(sent()).toHaveLength(0);
  });

  it('rewrites what you typed, and sends nothing', async () => {
    reply = 'Fix the login bug in auth.go. Keep the existing tests passing.';
    stub();
    mount();
    await screen.findByLabelText('Message the agent');
    await userEvent.type(box(), 'fix login bug');
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('message'));
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe(reply));
    expect(calls.find((c) => c.url.endsWith('/compose'))!.body).toMatchObject({ current: 'fix login bug' });
    expect(sent()).toHaveLength(0);
  });

  it('rewrites only the selected part', async () => {
    reply = 'in auth.go';
    stub();
    mount();
    await screen.findByLabelText('Message the agent');
    await userEvent.type(box(), 'Fix the bug there and run the tests');
    const at = box().value.indexOf('there');
    box().setSelectionRange(at, at + 'there'.length);
    document.dispatchEvent(new Event('selectionchange'));
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('selection'));
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe('Fix the bug in auth.go and run the tests'));
    expect(calls.find((c) => c.url.endsWith('/compose'))!.body).toMatchObject({ selection: 'there', current: 'Fix the bug there and run the tests' });
    expect(sent()).toHaveLength(0);
  });

  it('keeps the draft saved with the session, and the text goes only when Send is pressed', async () => {
    reply = 'Fix the login bug in auth.go and add a test.';
    stub();
    mount();
    await screen.findByLabelText('Message the agent');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(box().value).toBe(reply));
    expect(window.localStorage.getItem('jcode.draft.s1') ?? JSON.stringify(Object.entries(window.localStorage))).toContain('login bug');
    fireEvent.click(screen.getByRole('button', { name: /^Send/ }));
    await waitFor(() => expect(sent()).toHaveLength(1));
    expect(sent()[0].body).toMatchObject({ content: expect.stringContaining('Fix the login bug in auth.go') });
  });

  it('is the stop button while it writes, and a stopped write leaves your text', async () => {
    stub(1500);
    mount();
    await screen.findByLabelText('Message the agent');
    await userEvent.type(box(), 'my own start');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).toBe('busy'));
    fireEvent.click(wandBtn());
    await waitFor(() => expect(wandBtn().getAttribute('data-mode')).not.toBe('busy'));
    expect(aborted.some((u) => u.endsWith('/sessions/s1/compose'))).toBe(true);
    expect(box().value).toBe('my own start');
    expect(screen.queryByTestId('text-wand-error')).toBeNull();
  });

  it('shows a failure under the box and keeps the text', async () => {
    stub();
    const f = globalThis.fetch as unknown as ReturnType<typeof vi.fn>;
    const orig = f.getMockImplementation() as (u: string, i?: RequestInit) => Promise<Response>;
    f.mockImplementation(async (u: string, i?: RequestInit) => (String(u).endsWith('/compose') ? new Response(JSON.stringify({ error: { message: 'Could not write that: jcode is not signed in' } }), { status: 502 }) : orig(u, i)));
    mount();
    await screen.findByLabelText('Message the agent');
    await userEvent.type(box(), 'keep this');
    fireEvent.click(wandBtn());
    await waitFor(() => expect(screen.getByTestId('text-wand-error').textContent).toContain('Could not write that'));
    expect(box().value).toBe('keep this');
  });
});

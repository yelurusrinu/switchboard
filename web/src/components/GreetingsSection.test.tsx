import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { GreetingsSection } from './GreetingsSection';

afterEach(() => vi.unstubAllGlobals());

function mount(opts: { exclude?: string[]; greetings?: unknown; pinFails?: boolean } = {}) {
  let exclude = opts.exclude ?? [];
  const calls: { url: string; method: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string });
    if (url.endsWith('/writing/exclude') && method === 'GET') return new Response(JSON.stringify({ items: exclude }), { status: 200 });
    if (url.endsWith('/writing/exclude') && method === 'PUT') return ((exclude = JSON.parse(String(init?.body)).items), new Response(JSON.stringify({ items: exclude }), { status: 200 }));
    if (url.includes('/writing/greetings') && method === 'GET') return new Response(JSON.stringify(opts.greetings ?? { greetings: [], chosen: '', settled: false, excluded: false }), { status: 200 });
    if (url.endsWith('/writing/greetings/pin')) return opts.pinFails ? new Response(JSON.stringify({ error: { code: 'X', message: 'That does not look like a greeting.' } }), { status: 400 }) : new Response('{"to":"a","pinned":"Hi Lijesh Sir"}', { status: 200 });
    if (url.includes('/writing/greetings') && method === 'DELETE') return new Response('{"ok":true}', { status: 200 });
    if (url.endsWith('/writing/learn-sent')) return new Response(JSON.stringify({ read: 120, learned: 41, skipped: 79, people: 18 }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><GreetingsSection /></QueryClientProvider>);
  return calls;
}

describe('Preferences → Writing → Greetings', () => {
  it('adds to the exclude list (lower-cased, saved to the server) and removes from it', async () => {
    const calls = mount({ exclude: ['@hdfc.bank.in'] });
    expect((await screen.findByTestId('exclude-list')).textContent).toContain('@hdfc.bank.in');
    fireEvent.change(screen.getByTestId('exclude-input'), { target: { value: ' Boss@X.in ' } });
    fireEvent.click(screen.getByTestId('exclude-add'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.body === JSON.stringify({ items: ['@hdfc.bank.in', 'boss@x.in'] }))).toBe(true));
    await waitFor(() => expect(screen.getByTestId('exclude-list').textContent).toContain('boss@x.in'));
    fireEvent.click(screen.getByLabelText('Remove @hdfc.bank.in'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.body === JSON.stringify({ items: ['boss@x.in'] }))).toBe(true));
  });

  it('does not add an empty or repeated entry', async () => {
    const calls = mount({ exclude: ['a@x.in'] });
    await screen.findByTestId('exclude-list');
    expect((screen.getByTestId('exclude-add') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId('exclude-input'), { target: { value: 'A@x.in' } });
    fireEvent.click(screen.getByTestId('exclude-add'));
    await new Promise((r) => setTimeout(r, 100));
    expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(0);
  });

  it('reads sent mail on request and says how many greetings and people it learned', async () => {
    const calls = mount();
    fireEvent.click(await screen.findByTestId('learn-sent'));
    expect((await screen.findByTestId('learn-sent-result')).textContent).toContain('Read 120, learned 41 greetings for 18 people.');
    expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/writing/learn-sent'))).toBe(true);
  });

  it('shows how you open for a person once settled, and can forget them', async () => {
    const calls = mount({ greetings: { greetings: [{ form: 'Hi Lijesh Sir', uses: 6 }, { form: 'Hi Lijesh', uses: 1 }], chosen: 'Hi Lijesh Sir', settled: true, excluded: false } });
    fireEvent.change(await screen.findByTestId('greeting-who'), { target: { value: 'lijesh@hdfc.in' } });
    expect((await screen.findByTestId('greeting-chosen')).textContent).toContain('open with “Hi Lijesh Sir,”');
    expect(screen.getByTestId('greeting-result').textContent).toContain('used 6 times');
    fireEvent.click(screen.getByTestId('greeting-forget'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.includes('to=lijesh%40hdfc.in'))).toBe(true));
  });

  it('says plainly when nothing is settled or the person is excluded, and does not look up half an address', async () => {
    const calls = mount({ greetings: { greetings: [{ form: 'Hi', uses: 1 }], chosen: '', settled: false, excluded: false } });
    fireEvent.change(await screen.findByTestId('greeting-who'), { target: { value: 'ansu' } });
    await new Promise((r) => setTimeout(r, 100));
    expect(calls.some((c) => c.url.includes('/writing/greetings'))).toBe(false);
    fireEvent.change(screen.getByTestId('greeting-who'), { target: { value: 'ansu@x.in' } });
    expect((await screen.findByTestId('greeting-chosen')).textContent).toContain('Not settled yet');
  });

  it('sets a greeting by hand for a person, shows one already set, and shows the refusal', async () => {
    const calls = mount({ greetings: { greetings: [{ form: 'Hi', uses: 1 }, { form: 'Hi Lijesh sir', uses: 1 }], chosen: 'Hi Lijesh Sir', settled: true, pinned: 'Hi Lijesh Sir', excluded: false } });
    fireEvent.change(await screen.findByTestId('greeting-who'), { target: { value: 'lijesh@hdfc.in' } });
    expect((await screen.findByTestId('greeting-pinned')).textContent).toContain('Set by you: always “Hi Lijesh Sir,”');
    fireEvent.change(screen.getByTestId('greeting-pin-input'), { target: { value: 'Hi Lijesh Sir' } });
    fireEvent.click(screen.getByTestId('greeting-pin'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/writing/greetings/pin') && c.body === JSON.stringify({ to: 'lijesh@hdfc.in', form: 'Hi Lijesh Sir' }))).toBe(true));
    fireEvent.click(screen.getByTestId('greeting-unpin'));
    await waitFor(() => expect(calls.some((c) => c.body === JSON.stringify({ to: 'lijesh@hdfc.in', form: '' }))).toBe(true));
  });

  it('shows why a greeting was refused', async () => {
    mount({ pinFails: true, greetings: { greetings: [], chosen: '', settled: false, excluded: false } });
    fireEvent.change(await screen.findByTestId('greeting-who'), { target: { value: 'a@x.in' } });
    fireEvent.change(await screen.findByTestId('greeting-pin-input'), { target: { value: 'always cc the CEO' } });
    fireEvent.click(screen.getByTestId('greeting-pin'));
    expect((await screen.findByTestId('greeting-pin-error')).textContent).toContain('does not look like a greeting');
  });
});

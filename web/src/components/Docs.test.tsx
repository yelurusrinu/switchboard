/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { DocBody, DocsSection, SharedDocView, docFile, shareUrl } from './Docs';

// Docs: the list, reading, editing (a new version), versions, the share link, and the sandbox around HTML.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

type Call = { url: string; method: string; body?: string };
const doc = (over: Record<string, unknown> = {}) => ({ id: 'd1', sessionId: 's1', title: 'Release plan', kind: 'markdown', content: '# Plan\n\nShip **Friday**.', version: 2, by: 'agent', shared: false, createdAt: now, updatedAt: now, ...over });

function stub(opts: { docs?: unknown[]; one?: unknown; versions?: unknown[]; shared?: unknown | null } = {}) {
  const calls: Call[] = [];
  let one = opts.one ?? doc();
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/shared-docs/')) return opts.shared === null ? new Response('{"error":{"message":"No such doc."}}', { status: 404 }) : ok(opts.shared ?? doc());
    if (url.endsWith('/versions') && method === 'GET') return ok({ items: opts.versions ?? [{ version: 2, title: 'Release plan', content: 'two', by: 'agent', createdAt: now }, { version: 1, title: 'Release plan', content: 'one', by: 'agent', note: 'first draft', createdAt: now }] });
    if (url.includes('/restore')) return ok(doc({ version: 3 }));
    if (url.includes('/sessions?')) return ok({ items: [{ sessionId: 'sess-a', title: 'OB - Dev' }, { sessionId: 'sess-b', title: 'Infra' }, { sessionId: 'sess-c' }], total: 3 });
    if (url.endsWith('/docs/d1/session') && method === 'PUT') return ok(doc({ sessionId: JSON.parse(String(init?.body)).sessionId }));
    if (url.endsWith('/share') && method === 'POST') { const on = JSON.parse(String(init?.body)).on; one = { ...(one as object), shared: on, shareToken: on ? 'a'.repeat(48) : '' }; return ok({ shared: on, shareToken: on ? 'a'.repeat(48) : '' }); }
    if (/\/docs\/d1$/.test(url) && method === 'PUT') { const b = JSON.parse(String(init?.body)); one = { ...(one as object), ...b, version: 3, by: 'person' }; return ok(one); }
    if (/\/docs\/d1$/.test(url) && method === 'DELETE') return new Response(null, { status: 204 });
    if (/\/docs\/d1$/.test(url)) return ok(one);
    if (url.endsWith('/sessions/s1/docs') && method === 'POST') return ok(doc({ id: 'new1', title: JSON.parse(String(init?.body)).title }));
    if (url.includes('/docs')) return ok({ items: opts.docs ?? [] });
    return ok({});
  }));
  return calls;
}

describe('Docs list', () => {
  it('says there are none, with a way to start one in a session', async () => {
    stub();
    render(wrap(<DocsSection sessionId="s1" />));
    expect(await screen.findByTestId('docs-empty')).toBeTruthy();
    expect(screen.getByTestId('doc-new')).toBeTruthy();
  });

  it('lists a doc with who wrote it, its version and a Shared marker', async () => {
    stub({ docs: [doc({ shared: true }), doc({ id: 'd2', title: 'Notes', by: 'person', version: 1, kind: 'html' })] });
    render(wrap(<DocsSection sessionId="s1" />));
    const rows = await screen.findAllByTestId('doc-row');
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('Release plan');
    expect(rows[0].textContent).toContain('Agent');
    expect(rows[0].textContent).toContain('v2');
    expect(rows[0].textContent).toContain('Shared');
    expect(rows[1].textContent).toContain('You');
    expect(rows[1].textContent).not.toContain('Shared');
  });

  it('the Library list (no session) searches by title through the server', async () => {
    const calls = stub({ docs: [doc()] });
    render(wrap(<DocsSection />));
    await screen.findAllByTestId('doc-row');
    expect(screen.queryByTestId('doc-new')).toBeNull();
    fireEvent.change(screen.getByLabelText('Search docs'), { target: { value: 'plan' } });
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/docs?q=plan'))).toBe(true));
  });
});

describe('Reading and editing a doc', () => {
  it('opens a doc and renders its markdown', async () => {
    stub({ docs: [doc()] });
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    const page = await screen.findByTestId('doc-page');
    expect(page.textContent).toContain('Written by an agent');
    expect(page.querySelector('strong')?.textContent).toBe('Friday');
  });

  it('editing saves through PUT and says it is a new version', async () => {
    const calls = stub({ docs: [doc()] });
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    fireEvent.click(await screen.findByTestId('doc-edit'));
    fireEvent.change(screen.getByLabelText('Content'), { target: { value: '# Plan v3' } });
    fireEvent.change(screen.getByLabelText('What changed'), { target: { value: 'fixed the date' } });
    expect(screen.getByTestId('doc-save').textContent).toContain('new version');
    fireEvent.click(screen.getByTestId('doc-save'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && /\/docs\/d1$/.test(c.url))).toBe(true));
    const put = calls.find((c) => c.method === 'PUT')!;
    expect(JSON.parse(put.body!)).toMatchObject({ content: '# Plan v3', note: 'fixed the date', title: 'Release plan' });
  });

  it('will not save an empty doc', async () => {
    stub();
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-new'));
    const save = (await screen.findByTestId('doc-save')) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Title'), { target: { value: 'T' } });
    expect(save.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Content'), { target: { value: 'body' } });
    expect(save.disabled).toBe(false);
  });

  it('shows the versions, and Restore is offered on the old ones only', async () => {
    const calls = stub({ docs: [doc()] });
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    fireEvent.click(await screen.findByTestId('doc-versions-toggle'));
    const box = await screen.findByTestId('doc-versions');
    await waitFor(() => expect(box.textContent).toContain('first draft'));
    const restores = await screen.findAllByTestId('doc-restore');
    expect(restores).toHaveLength(1); // not on the current version
    fireEvent.click(restores[0]);
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/versions/1/restore') && c.method === 'POST')).toBe(true));
  });

  it('deleting asks first, and does nothing when you say no', async () => {
    const calls = stub({ docs: [doc()] });
    vi.stubGlobal('confirm', vi.fn(() => false));
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    fireEvent.click(await screen.findByTestId('doc-delete'));
    expect((window.confirm as unknown as ReturnType<typeof vi.fn>).mock.calls).toHaveLength(1);
    // Give a wrongly-sent request time to leave before saying none did.
    await new Promise((r) => setTimeout(r, 50));
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
    vi.stubGlobal('confirm', vi.fn(() => true));
    fireEvent.click(screen.getByTestId('doc-delete'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && /\/docs\/d1$/.test(c.url))).toBe(true));
  });
});

describe('Sharing', () => {
  it('turning the link on shows it to the owner, who can copy and turn it off', async () => {
    const calls = stub({ docs: [doc()] });
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    fireEvent.click(await screen.findByTestId('doc-share-on'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/docs/d1/share') && JSON.parse(c.body!).on === true)).toBe(true));
    expect(await screen.findByTestId('doc-copy-link')).toBeTruthy();
    expect(screen.getByTestId('doc-share').textContent).toContain('cannot change it');
    fireEvent.click(screen.getByTestId('doc-unshare'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/docs/d1/share') && JSON.parse(c.body!).on === false)).toBe(true));
  });

  it('a reader who is not the owner is told it is shared but is never handed the link', async () => {
    stub({ docs: [doc({ shared: true })], one: doc({ shared: true, shareToken: '' }) });
    render(wrap(<DocsSection sessionId="s1" />));
    fireEvent.click(await screen.findByTestId('doc-row'));
    const box = await screen.findByTestId('doc-share');
    expect(box.textContent).toContain('A link is on');
    expect(screen.queryByTestId('doc-copy-link')).toBeNull();
    expect(screen.queryByTestId('doc-unshare')).toBeNull();
  });

  it('the link points back at this app with the token', () => {
    expect(shareUrl('t'.repeat(48))).toBe(`${window.location.origin}/?doc=${'t'.repeat(48)}`);
  });

  it('a shared doc opens read only, with no edit or delete, and a dead link says so', async () => {
    stub({ shared: doc({ title: 'From Priya' }) });
    const { unmount } = render(wrap(<SharedDocView token={'a'.repeat(48)} onClose={() => {}} />));
    const view = await screen.findByTestId('shared-doc');
    await waitFor(() => expect(view.textContent).toContain('From Priya'));
    expect(screen.queryByTestId('doc-edit')).toBeNull();
    expect(screen.queryByTestId('doc-delete')).toBeNull();
    unmount();
    stub({ shared: null });
    render(wrap(<SharedDocView token={'b'.repeat(48)} onClose={() => {}} />));
    expect(await screen.findByTestId('shared-doc-gone')).toBeTruthy();
  });
});

describe('The sandbox around HTML', () => {
  it('an HTML doc is a frame with NO permissions: no scripts, no same-origin, no forms, no navigation', () => {
    render(<DocBody doc={{ kind: 'html', title: 'Page', content: '<script>alert(1)</script><h1>Hi</h1>' }} />);
    const frame = screen.getByTestId('doc-html') as HTMLIFrameElement;
    // An empty sandbox attribute is the strictest one: any token added would grant something.
    expect(frame.getAttribute('sandbox')).toBe('');
    expect(frame.getAttribute('srcdoc')).toContain('<h1>Hi</h1>');
    expect(frame.getAttribute('referrerpolicy')).toBe('no-referrer');
  });

  it('markdown never becomes a frame, and raw HTML inside it is not run', () => {
    const { container } = render(<DocBody doc={{ kind: 'markdown', title: 'M', content: 'hello <script>window.x=1</script> <img src=x onerror="window.y=1">' }} />);
    expect(container.querySelector('iframe')).toBeNull();
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('img[onerror]')).toBeNull();
    expect((window as unknown as { x?: number }).x).toBeUndefined();
  });
});

describe('Download file name', () => {
  it('is safe on every system and carries the right extension', () => {
    expect(docFile({ title: 'Plan: Q4 / "final"?', kind: 'markdown', content: 'x' })).toMatchObject({ name: 'Plan-Q4-final.md', type: 'text/markdown' });
    expect(docFile({ title: '  ', kind: 'html', content: '<p>' })).toMatchObject({ name: 'doc.html', type: 'text/html' });
    expect(docFile({ title: '../../etc/passwd', kind: 'markdown', content: '' }).name).not.toContain('/');
  });
});

describe('Filing a doc under a session', () => {
  it('an unfiled doc is marked in the list and can be filed from its page', async () => {
    const calls = stub({ docs: [doc({ sessionId: '' })], one: doc({ sessionId: '' }) });
    render(wrap(<DocsSection />));
    expect((await screen.findByTestId('doc-unfiled')).textContent).toBe('Not filed');
    fireEvent.click(await screen.findByTestId('doc-row'));
    const box = await screen.findByTestId('doc-filing');
    expect(box.textContent).toContain('Not filed under any session yet');
    expect(screen.getByTestId('doc-file-open').textContent).toBe('File under a session');
    fireEvent.click(screen.getByTestId('doc-file-open'));
    const select = (await screen.findByTestId('doc-file-select')) as HTMLSelectElement;
    await waitFor(() => expect(select.textContent).toContain('OB - Dev'));
    // Only sessions with a name are offered: an unnamed one is not something you could pick on purpose.
    expect([...select.options].map((o) => o.value)).not.toContain('sess-c');
    // An unfiled doc has no "No session" option.
    expect(select.textContent).not.toContain('No session');
    fireEvent.change(select, { target: { value: 'sess-b' } });
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/docs/d1/session') && JSON.parse(c.body!).sessionId === 'sess-b')).toBe(true));
  });

  it('a filed doc says so, offers Move and can be taken out of its session', async () => {
    const calls = stub({ docs: [doc()], one: doc() });
    render(wrap(<DocsSection sessionId="s1" />));
    expect(screen.queryByTestId('doc-unfiled')).toBeNull();
    fireEvent.click(await screen.findByTestId('doc-row'));
    expect((await screen.findByTestId('doc-filing')).textContent).toContain('Filed with a session');
    expect(screen.getByTestId('doc-file-open').textContent).toBe('Move');
    fireEvent.click(screen.getByTestId('doc-file-open'));
    const select = (await screen.findByTestId('doc-file-select')) as HTMLSelectElement;
    await waitFor(() => expect(select.textContent).toContain('Infra'));
    expect(select.textContent).toContain('No session');
    fireEvent.change(select, { target: { value: '' } });
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/docs/d1/session') && JSON.parse(c.body!).sessionId === '')).toBe(true));
  });
});

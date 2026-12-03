/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ExportView, ImportView, viewFileName } from './ViewShare';

const saved: { name: string; text: string }[] = [];
// Bumped before each test: a download read from the last test that finishes late must not land in this one's list.
let generation = 0;

// jsdom's Blob and File have no text(): read them the way a browser would.
function readText(b: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(r.error);
    r.readAsText(b);
  });
}

beforeEach(() => {
  saved.length = 0;
  const mine = ++generation;
  const blobs = new Map<string, Blob>();
  let n = 0;
  if (!('text' in Blob.prototype)) Object.defineProperty(Blob.prototype, 'text', { configurable: true, value: function (this: Blob) { return readText(this); } });
  vi.stubGlobal('URL', { createObjectURL: (b: Blob) => { const u = `blob:${n++}`; blobs.set(u, b); return u; }, revokeObjectURL: () => {} });
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    const b = blobs.get(this.getAttribute('href') ?? '');
    void (b ? readText(b) : Promise.resolve('')).then((text) => { if (mine === generation) saved.push({ name: this.download, text }); });
  });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;
const now = new Date().toISOString();

describe('the file name', () => {
  it('is the title made safe', () => {
    expect(viewFileName('My pipeline')).toBe('My-pipeline.dispatch-view.json');
    expect(viewFileName('  Acme / Globex: Q4!  ')).toBe('Acme-Globex-Q4.dispatch-view.json');
    expect(viewFileName('///')).toBe('view.dispatch-view.json');
    expect(viewFileName('x'.repeat(200)).length).toBe(60 + '.dispatch-view.json'.length);
  });
});

describe('Share a view as a file', () => {
  it('says what goes in it, includes the snapshot by default with a warning, and asks the server with that choice', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      urls.push(url);
      return new Response(JSON.stringify({ kind: 'dispatch-view', version: 1, title: 'My pipeline', recipe: { brief: 'x' } }), { status: 200 });
    }));
    render(wrap(<ExportView view={{ id: 'v1', title: 'My pipeline' }} />));
    const panel = screen.getByTestId('view-export');
    expect(panel.textContent).toContain('Your messages never go in it');
    expect((screen.getByTestId('view-export-snapshot') as HTMLInputElement).checked).toBe(true);
    expect(screen.getByTestId('view-export-warning').textContent).toContain('names of people and companies');
    fireEvent.click(screen.getByTestId('view-export-go'));
    await waitFor(() => expect(saved).toHaveLength(1));
    expect(urls[0]).toMatch(/\/views\/v1\/export$/); // with the snapshot
    expect(saved[0].name).toBe('My-pipeline.dispatch-view.json');
    expect(JSON.parse(saved[0].text).kind).toBe('dispatch-view');
    expect((await screen.findByTestId('view-export-done')).textContent).toContain('My-pipeline.dispatch-view.json');
  });

  it('"recipe only" changes the warning and asks for no snapshot', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string) => { urls.push(url); return new Response('{"kind":"dispatch-view"}', { status: 200 }); }));
    render(wrap(<ExportView view={{ id: 'v1', title: 'T' }} />));
    fireEvent.click(screen.getByTestId('view-export-snapshot'));
    expect(screen.getByTestId('view-export-warning').textContent).toContain('none of your text is in the file');
    fireEvent.click(screen.getByTestId('view-export-go'));
    await waitFor(() => expect(urls).toHaveLength(1));
    expect(urls[0]).toMatch(/\/views\/v1\/export\?snapshot=0$/);
  });

  it('shows why it failed and saves nothing', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { message: 'That view is not here.' } }), { status: 404 })));
    render(wrap(<ExportView view={{ id: 'gone', title: 'T' }} />));
    fireEvent.click(screen.getByTestId('view-export-go'));
    // The default wait of one second is tight when the whole suite runs on a busy machine.
    expect((await screen.findByTestId('view-export-error', {}, { timeout: 5000 })).textContent).toContain('not here');
    expect(saved).toHaveLength(0);
    expect(screen.queryByTestId('view-export-done')).toBeNull();
  });
});

describe('Open a view file', () => {
  const pick = (text: string, name = 'v.dispatch-view.json') => {
    const input = screen.getByTestId('view-import-file') as HTMLInputElement;
    const file = new File([text], name, { type: 'application/json' });
    fireEvent.change(input, { target: { files: [file] } });
  };

  it('sends the file as it is, opens the new view, and says it starts manual when the file wanted a schedule', async () => {
    const calls: { url: string; body?: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body as string | undefined });
      return new Response(JSON.stringify({ view: { id: 'new1', docId: 'd', title: 'My pipeline', brief: 'x', sources: [], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: now }, scheduleWas: 'daily' }), { status: 200 });
    }));
    const opened: string[] = [];
    render(wrap(<ImportView onImported={(v) => opened.push(v.id)} />));
    const text = '{"kind":"dispatch-view","version":1,"title":"My pipeline","recipe":{"brief":"x","schedule":"daily"}}';
    pick(text);
    await waitFor(() => expect(opened).toEqual(['new1']));
    expect(calls[0].url).toMatch(/\/views\/import$/);
    expect(calls[0].body).toBe(text);
    expect((await screen.findByTestId('view-import-note')).textContent).toContain('It asked to refresh daily. It starts manual');
  });

  it('a file with no schedule says nothing about one', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ view: { id: 'n', docId: 'd', title: 'T', brief: 'x', sources: [], position: 1, schedule: '', atTime: '09:00', dayOfWeek: 1, dayOfMonth: 1, refreshing: false, createdAt: now }, scheduleWas: '' }), { status: 200 })));
    const opened: string[] = [];
    render(wrap(<ImportView onImported={(v) => opened.push(v.id)} />));
    pick('{"kind":"dispatch-view","version":1,"title":"T","recipe":{"brief":"x"}}');
    await waitFor(() => expect(opened).toEqual(['n']));
    expect(screen.queryByTestId('view-import-note')).toBeNull();
  });

  it('shows the server\'s reason for a file it refuses, opens nothing, and can pick the same file again', async () => {
    let calls = 0;
    vi.stubGlobal('fetch', vi.fn(async () => { calls++; return new Response(JSON.stringify({ error: { message: 'That is not a Switchboard view file' } }), { status: 400 }); }));
    const opened: string[] = [];
    render(wrap(<ImportView onImported={(v) => opened.push(v.id)} />));
    pick('hello');
    expect((await screen.findByTestId('view-import-error')).textContent).toContain('not a Switchboard view file');
    expect(opened).toEqual([]);
    // The same file again (the input was cleared) is tried again, not ignored.
    pick('hello');
    await waitFor(() => expect(calls).toBe(2));
  });

  it('the chooser is cleared after each pick, because a browser does not fire a change for the same file twice', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { message: 'no' } }), { status: 400 })));
    render(wrap(<ImportView onImported={() => {}} />));
    const input = screen.getByTestId('view-import-file') as HTMLInputElement;
    // Model the browser: while the input still holds a value, picking the same file is not a change.
    let held = '';
    Object.defineProperty(input, 'value', { configurable: true, get: () => held, set: (v: string) => { held = v; } });
    const file = new File(['{}'], 'a.json', { type: 'application/json' });
    held = 'C:\\fakepath\\a.json';
    fireEvent.change(input, { target: { files: [file] } });
    await waitFor(() => expect(screen.getByTestId('view-import-error')).toBeTruthy());
    expect(held).toBe(''); // so the next pick of the same file is a real change
  });

  it('the button opens the file chooser', () => {
    vi.stubGlobal('fetch', vi.fn());
    render(wrap(<ImportView onImported={() => {}} />));
    const input = screen.getByTestId('view-import-file') as HTMLInputElement;
    const click = vi.spyOn(input, 'click').mockImplementation(() => {});
    fireEvent.click(screen.getByTestId('view-import-pick'));
    expect(click).toHaveBeenCalled();
    expect(input.accept).toContain('json');
  });
});

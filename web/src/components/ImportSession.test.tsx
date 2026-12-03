import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { ImportSession } from './ImportSession';

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}
afterEach(() => vi.unstubAllGlobals());

const preview = {
  title: 'Health check', sessionId: 'session_fox_1', workingDir: '/work/api', model: 'claude-opus-5',
  format: 'markdown', messages: 2, tools: 1, context: '[Work Manager] Imported conversation',
};

function mockFetch(parseStatus = 200) {
  const calls: { url: string; body?: string }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url, body: init?.body as string | undefined });
    if (url.includes('/import/parse')) {
      return parseStatus === 200
        ? new Response(JSON.stringify(preview), { status: 200 })
        : new Response(JSON.stringify({ error: { code: 'INVALID_INPUT', message: 'That file is not a transcript exported from Work Manager.' } }), { status: 400 });
    }
    if (url.endsWith('/sessions') && init?.method === 'POST') {
      return new Response(JSON.stringify({ sessionId: 'session_new_1' }), { status: 201 });
    }
    return new Response(JSON.stringify({ items: [] }), { status: 200 });
  }));
  return calls;
}

describe('ImportSession', () => {
  it('previews an export and imports it into jcode with the history as context', async () => {
    const calls = mockFetch();
    const onImported = vi.fn();
    wrap(<ImportSession onImported={onImported} draftKey="t" />);
    const file = new File(['# Health check\n'], 'health.md', { type: 'text/markdown' });
    fireEvent.change(screen.getByLabelText('Transcript file'), { target: { files: [file] } });

    const card = await screen.findByTestId('import-preview');
    expect(card.textContent).toContain('Health check');
    expect(card.textContent).toContain('2 messages, 1 tool call');

    // No prompt needed: send with the box empty.
    const send = await screen.findByRole('button', { name: /start|send|create/i });
    fireEvent.click(send);
    await waitFor(() => expect(onImported).toHaveBeenCalledWith('session_new_1', null));
    const create = calls.find((c) => c.url.endsWith('/sessions') && c.body);
    const body = JSON.parse(String(create?.body));
    expect(body.context).toBe('[Work Manager] Imported conversation');
    expect(body.workingDir).toBe('/work/api');
  });

  it('imports a file chosen in the in-app selector', async () => {
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(url);
      if (url.includes('/browse/file')) return new Response(JSON.stringify({ name: 'health.md', content: '# Health check', size: 14, path: '/ws/health.md' }), { status: 200 });
      if (url.includes('/browse')) return new Response(JSON.stringify({ path: '/ws', parent: '', root: '/ws', items: [{ name: 'health.md', path: '/ws/health.md', dir: false, size: 14 }] }), { status: 200 });
      if (url.includes('/import/parse')) return new Response(JSON.stringify(preview), { status: 200 });
      void init;
      return new Response(JSON.stringify({ items: [] }), { status: 200 });
    }));
    wrap(<ImportSession onImported={() => {}} draftKey="t" />);
    fireEvent.click(screen.getByText('Choose an exported transcript'));
    fireEvent.doubleClick(await screen.findByText('health.md'));
    expect((await screen.findByTestId('import-preview')).textContent).toContain('Health check');
    expect(calls.some((u) => u.includes('/browse/file?path=%2Fws%2Fhealth.md'))).toBe(true);
  });

  it('states what an import does not carry over', () => {
    mockFetch();
    wrap(<ImportSession onImported={() => {}} draftKey="t" />);
    const limits = screen.getByTestId('import-limits');
    expect(limits.textContent).toContain('reasoning is not carried over');
    expect(limits.textContent).toContain('2,000 characters');
    expect(limits.textContent).toContain('outside your workspace');
  });

  it('explains a file that is not an export', async () => {
    mockFetch(400);
    wrap(<ImportSession onImported={() => {}} draftKey="t" />);
    fireEvent.change(screen.getByLabelText('Transcript file'), {
      target: { files: [new File(['notes'], 'notes.txt')] },
    });
    expect(await screen.findByText(/not a transcript exported/)).toBeTruthy();
  });
});

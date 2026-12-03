/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';

afterEach(() => vi.unstubAllGlobals());

const mount = () => {
  const calls: { url: string; body: Record<string, unknown> }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    if (/\/assistant(\/files)?$/.test(String(url))) calls.push({ url: String(url), body });
    if (String(url).includes('/assistant/history')) return new Response(JSON.stringify({ messages: [] }), { status: 200 });
    if (String(url).endsWith('/assistant/files')) return new Response(JSON.stringify({ path: '/home/x/.jcode/assistant/files/1-notes.txt', name: 'notes.txt', bytes: 5, image: false }), { status: 200 });
    if (!/\/assistant$/.test(String(url))) return new Response('{}', { status: 200 });
    return new Response(JSON.stringify({ reply: 'It says hello.', actions: [], tookMs: 5 }), { status: 200 });
  }));
  render(<QueryClientProvider client={new QueryClient()}><Assistant /></QueryClientProvider>);
  fireEvent.click(screen.getByTestId('assistant-launcher'));
  return calls;
};
const file = () => new File(['hello'], 'notes.txt', { type: 'text/plain' });

describe('pet chat attachments', () => {
  it('attaches a file, shows it, and sends its path with the question', async () => {
    const calls = mount();
    fireEvent.change(screen.getByTestId('chat-file-input'), { target: { files: [file()] } });
    await waitFor(() => expect(screen.getByTestId('chat-files').textContent).toContain('notes.txt'));
    expect(calls[0].url).toContain('/assistant/files');
    expect(calls[0].body.name).toBe('notes.txt');
    fireEvent.change(screen.getByLabelText('Ask the assistant'), { target: { value: 'what is in this?' } });
    fireEvent.keyDown(screen.getByLabelText('Ask the assistant'), { key: 'Enter' });
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/assistant'))).toBe(true));
    const ask = calls.find((c) => c.url.endsWith('/assistant'))!;
    expect(ask.body.attachments).toEqual([{ path: '/home/x/.jcode/assistant/files/1-notes.txt', name: 'notes.txt', image: false }]);
    expect(screen.getByTestId('chat-attached').textContent).toContain('notes.txt');
    expect(screen.queryByTestId('chat-files')).toBeNull();
  });

  it('a file alone is sendable, a pasted file is added, and remove takes it back out', async () => {
    const calls = mount();
    fireEvent.paste(screen.getByLabelText('Ask the assistant'), { clipboardData: { files: [file()] } });
    await waitFor(() => expect(screen.getByTestId('chat-files').textContent).toContain('notes.txt'));
    fireEvent.click(screen.getByTestId('chat-file-remove'));
    expect(screen.queryByTestId('chat-files')).toBeNull();
    fireEvent.drop(screen.getByTestId('chat-composer'), { dataTransfer: { files: [file()], types: ['Files'] } });
    // The file has landed (its chip is there and the upload is no longer pending): only then can Ask send.
    await waitFor(() => expect(screen.getByTestId('chat-files').textContent).toContain('notes.txt'));
    await waitFor(() => expect(screen.queryByTestId('chat-file-uploading')).toBeNull());
    await waitFor(() => expect((screen.getByRole('button', { name: 'Ask' }) as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/assistant'))).toBe(true));
    expect(calls.find((c) => c.url.endsWith('/assistant'))!.body.question).toBe('Look at what I attached.');
  });

  it('a question without a file sends no attachments', async () => {
    const calls = mount();
    fireEvent.change(screen.getByLabelText('Ask the assistant'), { target: { value: 'hi' } });
    fireEvent.keyDown(screen.getByLabelText('Ask the assistant'), { key: 'Enter' });
    await waitFor(() => expect(calls.length).toBe(1));
    expect('attachments' in calls[0].body).toBe(false);
  });
});

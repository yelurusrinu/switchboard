/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { OutboxNoteBar, sendWarnings } from './OutboxNote';
import { trackOutbox } from '../lib/outbox';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('sendWarnings', () => {
  it('names people outside your organisation and long lists, nothing otherwise', () => {
    expect(sendWarnings(['a@equal.in', 'Bo <b@equal.in>'], ['equal.in'])).toEqual([]);
    const w = sendWarnings(['a@equal.in', 'x@acme.com'], ['equal.in', 'moneyone.in']);
    expect(w).toHaveLength(1);
    expect(w[0]).toContain('x@acme.com');
    const many = Array.from({ length: 12 }, (_, i) => `p${i}@equal.in`);
    expect(sendWarnings(many, ['equal.in'])).toEqual(['This goes to 12 people.']);
    // No known domains: no outside warning (cannot tell).
    expect(sendWarnings(['x@acme.com'], [])).toEqual([]);
  });
});

describe('Undo send note', () => {
  it('counts down, and Undo stops the send and gives the text back', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls: { url: string; method: string }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, method: init?.method ?? 'GET' });
      return new Response(JSON.stringify({ status: 'cancelled' }), { status: 200 });
    }));
    render(<OutboxNoteBar />);
    const undone = vi.fn();
    act(() => trackOutbox('out_1', 'To priya@acme.com', 10, undone));
    expect(await screen.findByText('Sending in 10s')).toBeTruthy();
    await act(async () => void (await vi.advanceTimersByTimeAsync(2100)));
    expect(screen.getByText('Sending in 8s')).toBeTruthy();
    fireEvent.click(screen.getByTestId('outbox-undo'));
    await waitFor(() => expect(calls.some((c) => c.url.endsWith('/outbox/out_1') && c.method === 'DELETE')).toBe(true));
    await waitFor(() => expect(undone).toHaveBeenCalled());
    expect(screen.getByText(/Not sent/)).toBeTruthy();
  });

  it('says Sent once the server has sent it', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ id: 'out_2', status: 'sent' }), { status: 200 })));
    render(<OutboxNoteBar />);
    act(() => trackOutbox('out_2', 'Reply', 1));
    await act(async () => void (await vi.advanceTimersByTimeAsync(3000)));
    await waitFor(() => expect(screen.getByText('Sent')).toBeTruthy());
  });
});

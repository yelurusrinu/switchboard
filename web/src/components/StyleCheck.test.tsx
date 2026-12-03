import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { StyleCheck } from './Inbox';
import { WritingSection } from './WritingSection';
import type { InboxItem } from '../lib/api';

afterEach(() => vi.unstubAllGlobals());
const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);
const item = { id: 'slack:1', source: 'slack', title: 'Deploy', sender: 'Priya' } as InboxItem;

describe('StyleCheck', () => {
  it('asks about the edits and saves the chosen rule', async () => {
    const posts: { url: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.body) posts.push({ url, body: JSON.parse(String(init.body)) });
      if (url.includes('/learn'))
        return new Response(JSON.stringify({ changed: true, observations: ['Removed the greeting'], questions: [{ q: 'Skip greetings on Slack?', options: [{ label: 'Always', rule: 'No greeting in Slack replies', source: 'slack' }, { label: 'Just this once', rule: '' }] }] }), { status: 200 });
      return new Response(JSON.stringify({ rules: [], added: 1 }), { status: 200 });
    }));
    wrap(<StyleCheck item={item} before="Hi Priya, done." after="done." onClose={() => {}} />);
    expect(await screen.findByText('Removed the greeting')).toBeTruthy();
    expect((screen.getByTestId('style-save') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('radio', { name: 'Always' }));
    fireEvent.click(screen.getByTestId('style-save'));
    await screen.findByTestId('style-saved');
    expect(posts.find((p) => p.url.endsWith('/inbox/style'))!.body).toEqual({ rules: [{ text: 'No greeting in Slack replies', source: 'slack' }] });
  });
  it('says nothing when the edits show no habit', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ changed: true, observations: [], questions: [] }), { status: 200 })));
    const { container } = wrap(<StyleCheck item={item} before="a" after="b" onClose={() => {}} />);
    await waitFor(() => expect(container.querySelector('[data-testid="style-check"]')).toBeNull());
  });
});

describe('WritingSection', () => {
  it('lists, removes and adds rules', async () => {
    let rules = [{ text: 'Short replies', at: 'x' }, { text: 'No greeting', source: 'slack', at: 'y' }];
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') rules = JSON.parse(String(init.body)).rules;
      if (init?.method === 'POST') rules = [...rules, { ...JSON.parse(String(init.body)).rules[0], at: 'z' }];
      calls.push(init?.method ?? 'GET');
      return new Response(JSON.stringify({ rules, added: 1 }), { status: 200 });
    }));
    wrap(<WritingSection />);
    expect(await screen.findByText('No greeting')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('Remove: Short replies'));
    await waitFor(() => expect(screen.queryByText('Short replies')).toBeNull());
    fireEvent.change(screen.getByLabelText('New rule'), { target: { value: 'Sign off Bhargava' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(await screen.findByText('Sign off Bhargava')).toBeTruthy();
    expect(calls).toContain('PUT');
  });
});

import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TemplatesLibrary } from './Templates';
import { fillTemplate } from '../lib/templates';

afterEach(() => vi.unstubAllGlobals());

describe('Templates', () => {
  it('fills blanks and leaves unfilled ones as they were', () => {
    expect(fillTemplate('Review {{branch}} for {{ focus }}', { branch: 'main', focus: '' })).toBe('Review main for {{ focus }}');
  });
  it('makes one in the Library: name as a /slug, blanks listed, saved', async () => {
    let saved: unknown = null;
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        saved = JSON.parse(String(init.body));
        return new Response(JSON.stringify({ id: 'tpl_1', ...(saved as object), uses: 0, vars: ['focus'] }), { status: 200 });
      }
      return new Response(JSON.stringify({ items: saved ? [{ id: 'tpl_1', ...(saved as object), uses: 0, vars: ['focus'] }] : [] }), { status: 200 });
    }));
    render(<QueryClientProvider client={new QueryClient()}><TemplatesLibrary /></QueryClientProvider>);
    fireEvent.click(await screen.findByTestId('template-new'));
    fireEvent.change(screen.getByLabelText('Template name'), { target: { value: 'Review PR!' } });
    expect((screen.getByLabelText('Template name') as HTMLInputElement).value).toBe('review-pr-');
    fireEvent.change(screen.getByLabelText('Template name'), { target: { value: 'review-pr' } });
    fireEvent.change(screen.getByLabelText('Template text'), { target: { value: 'Review this for {{focus}}' } });
    expect(screen.getByTestId('template-editor').textContent).toContain('Asks for: focus');
    fireEvent.click(screen.getByTestId('template-save'));
    await waitFor(() => expect(saved).toEqual({ name: 'review-pr', body: 'Review this for {{focus}}', shared: false }));
    expect(await screen.findByText('/review-pr')).toBeTruthy();
  });
});

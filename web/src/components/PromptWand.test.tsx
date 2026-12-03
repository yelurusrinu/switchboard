import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { FirstPromptField } from './FirstPromptField';

afterEach(() => vi.unstubAllGlobals());

function Harness() {
  const [v, setV] = useState('');
  return <FirstPromptField value={v} onChange={setV} />;
}
const stub = (reply = 'Fix the login bug in auth.go and add a test.') => {
  const asked: Record<string, unknown>[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith('/compose/prompt')) return asked.push(JSON.parse(String(init?.body))), new Response(JSON.stringify({ text: reply, tookMs: 1 }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return asked;
};

describe('The wand in boxes outside a session', () => {
  it('rewrites what was typed and says what the box is for', async () => {
    const asked = stub();
    render(<Harness />);
    await userEvent.type(screen.getByPlaceholderText('What should the agent do?'), 'fix login');
    await waitFor(() => expect(screen.getByTestId('first-prompt-wand').getAttribute('data-mode')).toBe('message'));
    fireEvent.click(screen.getByTestId('first-prompt-wand'));
    await waitFor(() => expect((screen.getByPlaceholderText('What should the agent do?') as HTMLTextAreaElement).value).toBe('Fix the login bug in auth.go and add a test.'));
    expect(asked).toEqual([{ current: 'fix login', about: 'the first message of a new coding session' }]);
  });

  it('with nothing typed it explains and does not call the model', async () => {
    const asked = stub();
    render(<Harness />);
    fireEvent.click(screen.getByTestId('first-prompt-wand'));
    expect((await screen.findByTestId('text-wand-error')).textContent).toContain('Type a few words first');
    expect(asked).toEqual([]);
  });
});

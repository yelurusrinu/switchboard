/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import * as React from 'react';
import { MailEditor } from './MailEditor';
import { editorIn } from '../lib/mailSelection';

/**
 * "@" in a mail editor offers the people from the same contacts the To field suggests, and writes the chosen address in.
 * This uses the real rich editor (TipTap), not the stand-in.
 */
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const contacts = [
  { name: 'Priya Sharma', email: 'priya@client.com', count: 9 },
  { name: 'Pranay Kumar', email: 'pranay@equal.in', count: 4 },
];
const asked: string[] = [];

function Box({ onHtml }: { onHtml: (h: string) => void }) {
  const [h, setH] = React.useState('');
  const box = React.useRef<HTMLDivElement>(null);
  return <MailEditor html={h} onChange={(x) => (setH(x), onHtml(x))} files={[]} onFiles={() => {}} label="Message" editorRef={box} wand={<button data-testid="wand">Write</button>} />;
}
async function mount() {
  asked.length = 0;
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    asked.push(url);
    if (url.includes('/contacts')) {
      const q = decodeURIComponent(new URL(url, 'http://x').searchParams.get('q') ?? '').toLowerCase();
      return new Response(JSON.stringify({ items: contacts.filter((c) => `${c.name} ${c.email}`.toLowerCase().includes(q)), known: 2 }), { status: 200 });
    }
    return new Response('{}', { status: 200 });
  }));
  let html = '';
  const view = render(<Box onHtml={(h) => (html = h)} />);
  await waitFor(() => expect(editorIn(screen.getByLabelText('Message'))).not.toBeNull());
  const ed = editorIn(screen.getByLabelText('Message')) as unknown as { commands: { insertContent(t: string): boolean; focus(p?: string): boolean } };
  const type = async (t: string) => { for (const ch of t) await act(async () => { ed.commands.focus('end'); ed.commands.insertContent(ch); }); };
  return { ...view, type, html: () => html };
}

describe('@ in a mail editor', () => {
  it('asks the same contacts as the To field, with what was typed after the @', async () => {
    const { type } = await mount();
    await type('hi @pri');
    await waitFor(() => expect(screen.getAllByTestId('mention-option')).toHaveLength(1));
    expect(asked.some((u) => /\/contacts\?q=pri&limit=8/.test(u))).toBe(true);
    expect(screen.getByTestId('mention-option').textContent).toContain('priya@client.com');
  });

  it('writes the chosen address into the message', async () => {
    const { type, html } = await mount();
    await type('cc @pran');
    await waitFor(() => expect(screen.getAllByTestId('mention-option')).toHaveLength(1));
    fireEvent.click(screen.getByTestId('mention-option'));
    await waitFor(() => expect(html()).toContain('mailto:pranay@equal.in'));
    expect(html()).toContain('>pranay@equal.in</a>');
    expect(html()).not.toContain('@pran');
  });

  it('does nothing when the contacts cannot be read: the @ is just a character', async () => {
    const { type, html } = await mount();
    vi.stubGlobal('fetch', vi.fn(async () => new Response('nope', { status: 500 })));
    await type('@pri');
    await new Promise((r) => setTimeout(r, 150));
    expect(screen.queryByTestId('mention-list')).toBeNull();
    expect(html()).toContain('@pri');
  });

  it('keeps the AI write button in the formatting row beside it', async () => {
    await mount();
    const row = screen.getByLabelText('Message').querySelector('[data-testid=editor-toolbar]')!;
    expect(row.contains(screen.getByTestId('wand'))).toBe(true);
  });
});

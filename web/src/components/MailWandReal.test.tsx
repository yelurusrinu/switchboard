/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it } from 'vitest';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import * as React from 'react';
import { MailEditor } from './MailEditor';
import { editorIn, replaceInHtml, replacePicked, selectionOf } from '../lib/mailSelection';

// The real rich editor (TipTap), not the stand-in the Inbox tests use: the wand
// depends on reading what is selected in it and putting a rewrite back in place.
afterEach(() => cleanup());

function Box({ html, onHtml, box }: { html: string; onHtml?: (h: string) => void; box: React.RefObject<HTMLDivElement> }) {
  const [h, setH] = React.useState(html);
  return <MailEditor html={h} onChange={(x) => (setH(x), onHtml?.(x))} files={[]} onFiles={() => {}} label="Reply" editorRef={box} wand={<button data-testid="wand">wand</button>} />;
}

async function mount(html: string) {
  const box = React.createRef<HTMLDivElement>() as React.RefObject<HTMLDivElement>;
  const seen: string[] = [];
  render(<Box html={html} onHtml={(h) => seen.push(h)} box={box} />);
  await waitFor(() => expect(editorIn(box.current)).not.toBeNull());
  return { box, seen, ed: editorIn(box.current)! as unknown as { commands: { setTextSelection(r: { from: number; to: number }): boolean; setContent(h: string): boolean; focus(): boolean }; state: { doc: { textContent: string; textBetween(a: number, b: number, c?: string): string }; selection: { from: number; to: number } }; getHTML(): string } };
}

describe('the wand and the real editor', () => {
  it('sits at the right end of the formatting row, in line with its buttons', async () => {
    const { box } = await mount('<p>hello</p>');
    const slot = screen.getByTestId('mail-wand-slot');
    expect(box.current!.contains(slot)).toBe(true);
    const row = box.current!.querySelector('[data-testid=editor-toolbar]') as HTMLElement;
    expect(row, 'the editor has a formatting row').not.toBeNull();
    // It is inside that row (not floating over the message), last in it, and the row centres everything in it.
    expect(row.contains(slot)).toBe(true);
    expect(row.lastElementChild!.contains(slot)).toBe(true);
    expect(row.className).toContain('items-center');
    // Not the old floating corner.
    expect(slot.className).not.toContain('absolute');
    expect(slot.parentElement!.className).not.toContain('absolute');
    // The formatting buttons are in the same row.
    expect(row.querySelector('[aria-label="Bold (Mod+B)"]')).not.toBeNull();
  });

  it('sees no selection for a bare cursor, and the selected words once something is selected', async () => {
    const { box, ed } = await mount('<p>Hi Jane, yes will sign friday. Thanks, B</p>');
    expect(selectionOf(box.current)).toBeNull();
    const at = ed.state.doc.textContent.indexOf('yes will sign friday');
    act(() => void ed.commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will sign friday'.length }));
    const sel = selectionOf(box.current);
    expect(sel?.text).toBe('yes will sign friday');
  });

  it('puts a rewrite exactly where the selection was and leaves the rest alone', async () => {
    const { box, ed, seen } = await mount('<p>Hi Jane, yes will sign friday. Thanks, B</p>');
    const at = ed.state.doc.textContent.indexOf('yes will sign friday');
    act(() => void ed.commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will sign friday'.length }));
    const sel = selectionOf(box.current)!;
    let ok = false;
    act(() => {
      ok = replacePicked(box.current, sel, 'I can sign it by Friday');
    });
    expect(ok).toBe(true);
    await waitFor(() => expect(seen.at(-1)).toContain('Hi Jane, I can sign it by Friday. Thanks, B'));
    expect(seen.at(-1)).not.toContain('yes will sign friday');
  });

  it('finds the words again if the message was edited above them while it wrote', async () => {
    const { box, ed, seen } = await mount('<p>Hi Jane, yes will sign friday. Thanks, B</p>');
    const at = ed.state.doc.textContent.indexOf('yes will sign friday');
    act(() => void ed.commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will sign friday'.length }));
    const sel = selectionOf(box.current)!;
    // The person types a word at the start meanwhile: the old positions are now wrong.
    act(() => void ed.commands.setContent('<p>Hello Jane, yes will sign friday. Thanks, B</p>'));
    let ok = false;
    act(() => {
      ok = replacePicked(box.current, sel, 'I can sign it by Friday');
    });
    expect(ok).toBe(true);
    await waitFor(() => expect(seen.at(-1)).toContain('Hello Jane, I can sign it by Friday. Thanks, B'));
  });

  it('changes nothing when the selected words are gone', async () => {
    const { box, ed } = await mount('<p>Hi Jane, yes will sign friday. Thanks, B</p>');
    const at = ed.state.doc.textContent.indexOf('yes will sign friday');
    act(() => void ed.commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will sign friday'.length }));
    const sel = selectionOf(box.current)!;
    act(() => void ed.commands.setContent('<p>Something else entirely</p>'));
    let ok = true;
    act(() => {
      ok = replacePicked(box.current, sel, 'I can sign it by Friday');
    });
    expect(ok).toBe(false);
    expect(ed.getHTML()).toContain('Something else entirely');
  });

  it('a rewrite that holds markup characters is inserted as text, never as markup', async () => {
    const { box, ed, seen } = await mount('<p>Hi Jane, yes will sign friday. Thanks, B</p>');
    const at = ed.state.doc.textContent.indexOf('yes will sign friday');
    act(() => void ed.commands.setTextSelection({ from: at + 1, to: at + 1 + 'yes will sign friday'.length }));
    act(() => void replacePicked(box.current, selectionOf(box.current)!, '<img src=x onerror=alert(1)> & <b>bold</b>'));
    await waitFor(() => expect(seen.at(-1)).toContain('&lt;img src=x onerror=alert(1)&gt;'));
    expect(seen.at(-1)).not.toContain('<img');
    expect(seen.at(-1)).not.toContain('<b>bold</b>');
  });
});

describe('replaceInHtml (the box is not on screen when the rewrite arrives)', () => {
  it('replaces a plain one-line selection and leaves the rest', () => {
    expect(replaceInHtml('<p>Hi Jane, yes will sign friday.</p><p>Thanks, B</p>', 'yes will sign friday', 'I can sign by Friday')).toBe('<p>Hi Jane, I can sign by Friday.</p><p>Thanks, B</p>');
  });
  it('escapes what it inserts, and finds text that was escaped in the HTML', () => {
    expect(replaceInHtml('<p>a &amp; b</p>', 'a & b', '<x>')).toBe('<p>&lt;x&gt;</p>');
  });
  it('leaves the message unchanged when it cannot find the words, or the selection spans lines', () => {
    expect(replaceInHtml('<p>nothing like it</p>', 'yes will sign', 'x')).toBe('<p>nothing like it</p>');
    expect(replaceInHtml('<p>a</p><p>b</p>', 'a\nb', 'x')).toBe('<p>a</p><p>b</p>');
    expect(replaceInHtml('<p>a</p>', '  ', 'x')).toBe('<p>a</p>');
  });
});

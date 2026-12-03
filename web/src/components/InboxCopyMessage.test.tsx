/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { HtmlMessage } from './Inbox';

// Copying from a received HTML email: the Copy button for the whole message, and Cmd+C on a selection inside it.
// The message lives in a sandboxed frame; the key never reached it before, so Cmd+C did nothing.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const HTML =
  '<div><p>Hi <a href="https://x.example/a">Team</a>,</p><table style="border:1px solid #ccc"><tr><td><b>RH609955</b></td><td>Pending</td></tr></table><p onclick="evil()">Regards,<br>Shraddha</p><script>alert(1)</script></div>';

function clipboard() {
  const written: { html: string; text: string }[] = [];
  class Item {
    constructor(public data: Record<string, Blob>) {}
  }
  const read = (b: Blob) => new Promise<string>((resolve) => { const r = new FileReader(); r.onload = () => resolve(String(r.result)); r.readAsText(b); });
  vi.stubGlobal('ClipboardItem', Item);
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: {
      write: vi.fn(async (items: Item[]) => {
        written.push({ html: await read(items[0].data['text/html']), text: await read(items[0].data['text/plain']) });
      }),
      writeText: vi.fn(),
    },
  });
  return written;
}

const frameOf = () => screen.getByTitle('Message') as HTMLIFrameElement;
async function loaded() {
  render(<HtmlMessage html={HTML} />);
  const f = frameOf();
  // jsdom does not run srcdoc: write it in, then let the component wire the frame as it does on load.
  f.contentDocument!.open();
  f.contentDocument!.write(f.getAttribute('srcdoc') ?? '');
  f.contentDocument!.close();
  fireEvent.load(f);
  return f;
}

describe('Copy a received email', () => {
  it('the Copy button puts the whole message on the clipboard with its formatting, cleaned, and the words as text', async () => {
    const written = clipboard();
    await loaded();
    fireEvent.click(screen.getByTestId('copy-message'));
    await waitFor(() => expect(written).toHaveLength(1));
    expect(written[0].html).toContain('<table style="border:1px solid #ccc">');
    expect(written[0].html).toContain('<b>RH609955</b>');
    expect(written[0].html).toContain('href="https://x.example/a"');
    expect(written[0].html).not.toContain('<script');
    expect(written[0].html).not.toContain('onclick');
    expect(written[0].text).toContain('RH609955');
    expect(written[0].text).toContain('Regards,');
    expect(written[0].text).not.toContain('<');
    await waitFor(() => expect(screen.getByTestId('copy-message').textContent).toContain('Copied'));
  });

  it('Cmd+C inside the message copies just what is selected, formatted', async () => {
    const written = clipboard();
    const f = await loaded();
    const d = f.contentDocument!;
    const cell = d.querySelector('table')!;
    const range = d.createRange();
    range.selectNode(cell);
    const sel = f.contentWindow!.getSelection()!;
    sel.removeAllRanges();
    sel.addRange(range);
    const ev = new (f.contentWindow as unknown as { KeyboardEvent: typeof KeyboardEvent }).KeyboardEvent('keydown', { key: 'c', metaKey: true, bubbles: true, cancelable: true });
    d.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    await waitFor(() => expect(written).toHaveLength(1));
    expect(written[0].html).toContain('<table');
    expect(written[0].html).toContain('Pending');
    expect(written[0].html).not.toContain('Hi '); // only the selection, not the whole message
    expect(written[0].text).toContain('Pending');
  });

  it('Cmd+C when the page has focus on the frame (its own document never got the key) copies the selection too', async () => {
    const written = clipboard();
    const f = await loaded();
    const d = f.contentDocument!;
    const range = d.createRange();
    range.selectNode(d.querySelector('table')!);
    f.contentWindow!.getSelection()!.removeAllRanges();
    f.contentWindow!.getSelection()!.addRange(range);
    f.focus();
    expect(document.activeElement).toBe(f);
    // Not bubbling on purpose: a key synthesised that way must still be seen.
    const ev = new KeyboardEvent('keydown', { key: 'c', metaKey: true, bubbles: false, cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    await waitFor(() => expect(written).toHaveLength(1));
    expect(written[0].html).toContain('<table');
    // Keys with the page's focus elsewhere are not taken.
    (document.activeElement as HTMLElement).blur();
    const other = new KeyboardEvent('keydown', { key: 'c', metaKey: true, bubbles: true, cancelable: true });
    window.dispatchEvent(other);
    expect(other.defaultPrevented).toBe(false);
  });

  it('Cmd+C with nothing selected is left to the browser', async () => {
    const written = clipboard();
    const f = await loaded();
    f.contentWindow!.getSelection()!.removeAllRanges();
    const ev = new (f.contentWindow as unknown as { KeyboardEvent: typeof KeyboardEvent }).KeyboardEvent('keydown', { key: 'c', metaKey: true, bubbles: true, cancelable: true });
    f.contentDocument!.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
    await new Promise((r) => setTimeout(r, 30));
    expect(written).toHaveLength(0);
  });

  it('Cmd+A selects the message and not the whole app', async () => {
    const f = await loaded();
    const ev = new (f.contentWindow as unknown as { KeyboardEvent: typeof KeyboardEvent }).KeyboardEvent('keydown', { key: 'a', metaKey: true, bubbles: true, cancelable: true });
    f.contentDocument!.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    expect(f.contentWindow!.getSelection()!.toString()).toContain('RH609955');
  });

  it('is wired once however many times the frame loads', async () => {
    const written = clipboard();
    const f = await loaded();
    fireEvent.load(f);
    fireEvent.load(f);
    const d = f.contentDocument!;
    const range = d.createRange();
    range.selectNodeContents(d.querySelector('table')!);
    f.contentWindow!.getSelection()!.removeAllRanges();
    f.contentWindow!.getSelection()!.addRange(range);
    d.dispatchEvent(new (f.contentWindow as unknown as { KeyboardEvent: typeof KeyboardEvent }).KeyboardEvent('keydown', { key: 'c', ctrlKey: true, bubbles: true, cancelable: true }));
    await waitFor(() => expect(written).toHaveLength(1));
    await new Promise((r) => setTimeout(r, 30));
    expect(written).toHaveLength(1);
  });
});

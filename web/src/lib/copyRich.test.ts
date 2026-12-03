import { afterEach, describe, expect, it, vi } from 'vitest';
import { copyRich } from './copyRich';
import { copyableMailHtml } from './mailHtml';

afterEach(() => vi.unstubAllGlobals());

describe('copyRich', () => {
  it('writes both the formatting and the plain words when the clipboard allows it', async () => {
    const written: Record<string, string>[] = [];
    class Item {
      constructor(public data: Record<string, Blob>) {}
    }
    vi.stubGlobal('ClipboardItem', Item);
    vi.stubGlobal('navigator', {
      clipboard: {
        write: vi.fn(async (items: Item[]) => {
          const out: Record<string, string> = {};
          // jsdom's Blob has no text(): read it the way a browser would hand it over.
          for (const [type, blob] of Object.entries(items[0].data)) {
            out[type] = await new Promise<string>((resolve) => {
              const r = new FileReader();
              r.onload = () => resolve(String(r.result));
              r.readAsText(blob);
            });
          }
          written.push(out);
        }),
        writeText: vi.fn(),
      },
    });
    expect(await copyRich('<table><tr><td><b>Pending</b></td></tr></table>', 'Pending')).toBe('rich');
    expect(written[0]['text/html']).toContain('<table>');
    expect(written[0]['text/plain']).toBe('Pending');
  });

  it('falls back to plain text when formatted copy is refused, and says so', async () => {
    vi.stubGlobal('ClipboardItem', class {});
    const writeText = vi.fn(async () => {});
    vi.stubGlobal('navigator', { clipboard: { write: vi.fn(async () => { throw new Error('denied'); }), writeText } });
    // jsdom has no execCommand copy: that step reports failure, and the words still go.
    document.execCommand = vi.fn(() => false) as unknown as typeof document.execCommand;
    expect(await copyRich('<b>x</b>', 'x')).toBe('plain');
    expect(writeText).toHaveBeenCalledWith('x');
  });

  it('says it could not copy when nothing works', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn(async () => { throw new Error('no'); }) } });
    document.execCommand = vi.fn(() => false) as unknown as typeof document.execCommand;
    expect(await copyRich('<b>x</b>', 'x')).toBe(false);
  });
});

describe('copyableMailHtml', () => {
  it('keeps the message and its formatting', () => {
    const out = copyableMailHtml('<table style="border:1px solid #ccc"><tr><td><b>RH609955</b></td><td>Pending</td></tr></table><p style="color:red">Regards,<br>Shraddha</p><a href="https://x.example/a">link</a>');
    expect(out).toContain('<table style="border:1px solid #ccc">');
    expect(out).toContain('<b>RH609955</b>');
    expect(out).toContain('style="color:red"');
    expect(out).toContain('href="https://x.example/a"');
  });

  it('removes what could run or track: scripts, handlers, javascript: links, forms, pixels', () => {
    const out = copyableMailHtml(
      '<style>p{}</style><script>alert(1)</script><p onclick="evil()">hi <a href="javascript:evil()">x</a></p><form action="/x"><input></form><iframe src="x"></iframe><img src="https://t.example/p.gif" width="1" height="1"><img src="https://x.example/logo.png" width="120" height="40">',
    );
    for (const gone of ['<script', 'alert', 'onclick', 'javascript:', '<form', '<iframe', '<style', 'p.gif']) expect(out).not.toContain(gone);
    expect(out).toContain('hi');
    expect(out).toContain('logo.png');
  });
});

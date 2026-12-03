import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render } from '@testing-library/react';
import { DashboardView } from './DashboardView';

afterEach(cleanup);
const page = `<!doctype html><html><head><style>html{--card:#fff}html[data-theme="dark"]{--card:#181b21}body{background:var(--card)}.w{padding:16px}</style></head><body><div class="w"><a id="r" href="dispatch:item/gmail-1">Priya: KYC pending</a><a id="x" href="https://evil.example">out</a></div><script>window.hacked=1</script></body></html>`;
const shadow = (c: HTMLElement) => c.querySelector('[data-testid=dashboard-view]')!.shadowRoot!;

describe('a dashboard drawn in the app', () => {
  it('draws the page inside a shadow root, with its text', () => {
    const { container } = render(<DashboardView html={page} title="Sales" dark={false} />);
    const root = shadow(container);
    expect(root).toBeTruthy();
    expect(root.textContent).toContain('Priya: KYC pending');
    // The app's own document has none of it.
    expect(container.querySelector('.w')).toBeNull();
  });

  it('never runs or draws the script', () => {
    const { container } = render(<DashboardView html={page} title="Sales" dark={false} />);
    expect(shadow(container).querySelector('script')).toBeNull();
    expect((window as unknown as { hacked?: number }).hacked).toBeUndefined();
  });

  it('a click on a row opens that message, once, and a click on any other link does nothing', () => {
    const open = vi.fn();
    const { container } = render(<DashboardView html={page} title="Sales" dark={false} onOpenItem={open} />);
    const root = shadow(container);
    expect(root.querySelector('#x')?.getAttribute('href') ?? null).toBeNull();
    const row = root.querySelector('a[href="#item:gmail-1"]') as HTMLElement;
    fireEvent.click(row);
    expect(open).toHaveBeenCalledTimes(1);
    expect(open).toHaveBeenCalledWith('gmail-1');
    fireEvent.click(root.querySelector('#x') as HTMLElement);
    expect(open).toHaveBeenCalledTimes(1);
  });

  it('follows light and dark: the page\'s own dark rules apply when the app is dark', () => {
    const light = render(<DashboardView html={page} title="Sales" dark={false} />);
    const l = shadow(light.container);
    expect(l.querySelector('.dash-root')?.getAttribute('data-theme')).toBe('light');
    expect(l.querySelector('style')?.textContent).toContain('.dash-root[data-theme="dark"]');
    cleanup();
    const dark = render(<DashboardView html={page} title="Sales" dark />);
    expect(shadow(dark.container).querySelector('.dash-root')?.getAttribute('data-theme')).toBe('dark');
  });

  it('is a labelled region for screen readers', () => {
    const { getByRole } = render(<DashboardView html={page} title="Sales" dark={false} />);
    expect(getByRole('region', { name: 'Sales' })).toBeTruthy();
  });

  it('a click on a link that is not a message is stopped even if one were present', () => {
    const open = vi.fn();
    const { container } = render(<DashboardView html={page} title="Sales" dark={false} onOpenItem={open} />);
    const root = shadow(container);
    // A link added after drawing (as a bug or a trick might), with a real address: the click must not follow it.
    const stray = document.createElement('a');
    stray.setAttribute('href', 'https://evil.example/');
    stray.textContent = 'stray';
    root.querySelector('.dash-root')!.appendChild(stray);
    const ev = new MouseEvent('click', { bubbles: true, cancelable: true });
    stray.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    expect(open).not.toHaveBeenCalled();
  });
});

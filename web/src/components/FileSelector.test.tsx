import { describe, expect, it, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { FileSelector, crumbsFor } from './FileSelector';

function wrap(node: ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}
afterEach(() => vi.unstubAllGlobals());

const listings: Record<string, unknown> = {
  '': { path: '/ws', parent: '', root: '/ws', items: [
    { name: 'proj', path: '/ws/proj', dir: true, isRepo: true },
    { name: 'chat.md', path: '/ws/chat.md', dir: false, size: 2048 },
    { name: 'photo.png', path: '/ws/photo.png', dir: false, size: 10 },
  ] },
  '/ws/proj': { path: '/ws/proj', parent: '/ws', root: '/ws', items: [
    { name: 'export.json', path: '/ws/proj/export.json', dir: false, size: 5 },
  ] },
};

function mockBrowse() {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const path = new URL(url, 'http://x').searchParams.get('path') ?? '';
    return new Response(JSON.stringify(listings[path] ?? listings['']), { status: 200 });
  }));
}

describe('FileSelector', () => {
  it('opens folders, dims files of the wrong type, and returns the chosen file', async () => {
    mockBrowse();
    const onPick = vi.fn();
    wrap(<FileSelector open onClose={() => {}} title="Pick" extensions={['.md', '.json']} onPick={onPick} />);

    await screen.findByText('chat.md');
    // A disallowed file can be selected but not chosen.
    fireEvent.click(screen.getByText('photo.png'));
    expect((screen.getByRole('button', { name: 'Choose' }) as HTMLButtonElement).disabled).toBe(true);

    // Into a folder, pick by double-click.
    fireEvent.click(screen.getByText('proj'));
    const file = await screen.findByText('export.json');
    const crumbs = screen.getByRole('navigation', { name: 'Folder path' });
    expect(within(crumbs).getByText('proj')).toBeTruthy();
    fireEvent.doubleClick(file);
    await waitFor(() => expect(onPick).toHaveBeenCalledWith(expect.objectContaining({ path: '/ws/proj/export.json' })));
  });

  it('goes up and filters', async () => {
    mockBrowse();
    wrap(<FileSelector open onClose={() => {}} title="Browse" mode="browse" startPath="/ws/proj" />);
    await screen.findByText('export.json');
    fireEvent.click(screen.getByRole('button', { name: 'Up one folder' }));
    await screen.findByText('chat.md');
    fireEvent.change(screen.getByLabelText('Filter this folder'), { target: { value: 'photo' } });
    expect(screen.queryByText('chat.md')).toBeNull();
    expect(screen.getByText('photo.png')).toBeTruthy();
    // Browse mode has no Choose button.
    expect(screen.queryByRole('button', { name: 'Choose' })).toBeNull();
  });
});

describe('The path above the listing', () => {
  it('walks from a named root down to the folder', () => {
    expect(crumbsFor('/ws', '/ws/a/b')).toEqual([
      { name: 'ws', path: '/ws' },
      { name: 'a', path: '/ws/a' },
      { name: 'b', path: '/ws/a/b' },
    ]);
    expect(crumbsFor('/ws', '/ws')).toEqual([{ name: 'ws', path: '/ws' }]);
  });

  // The desktop app can pick any folder, so its root is the whole Mac: "/". Joining with "/" made "//Users".
  it('works from the root of the whole machine, with real paths and no doubled slash', () => {
    const c = crumbsFor('/', '/Users/me/code');
    expect(c).toEqual([
      { name: 'This Mac', path: '/' },
      { name: 'Users', path: '/Users' },
      { name: 'me', path: '/Users/me' },
      { name: 'code', path: '/Users/me/code' },
    ]);
    expect(c.some((x) => x.path.includes('//'))).toBe(false);
    expect(crumbsFor('/', '/')).toEqual([{ name: 'This Mac', path: '/' }]);
  });

  it('does not treat a sibling that starts with the same letters as being inside the root', () => {
    expect(crumbsFor('/ws/a', '/ws/ab/c')).toEqual([{ name: 'a', path: '/ws/a' }]);
  });
});

describe('FileSelector on the whole machine', () => {
  it('shows This Mac as the top of the path and every step of the way to the folder', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ path: '/Users/me', parent: '/Users', root: '/', items: [{ name: 'code', path: '/Users/me/code', dir: true, isRepo: false }] }), { status: 200 })));
    wrap(<FileSelector open onClose={() => {}} title="Pick" />);
    await screen.findByText('code');
    const crumbs = screen.getByRole('navigation', { name: 'Folder path' });
    expect(within(crumbs).getByText('This Mac')).toBeTruthy();
    expect(within(crumbs).getByText('Users')).toBeTruthy();
    expect(within(crumbs).getByText('me')).toBeTruthy();
  });
});

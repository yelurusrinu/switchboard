/**
 * @vitest-environment jsdom
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SessionFiles, breadcrumbs } from './SessionFiles';

/**
 * Files in the session's right pane is the session's own folder, one level at a time (it was a search box in an accordion).
 */

const ROOT = '/work/project';
const listings: Record<string, { name: string; path: string; dir: boolean; size?: number }[]> = {
  [ROOT]: [
    { name: 'src', path: `${ROOT}/src`, dir: true },
    { name: 'README.md', path: `${ROOT}/README.md`, dir: false, size: 1200 },
  ],
  [`${ROOT}/src`]: [{ name: 'index.ts', path: `${ROOT}/src/index.ts`, dir: false, size: 40 }],
};

function mount() {
  const calls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    calls.push(url);
    const json = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.includes('/browse/file')) {
      const path = decodeURIComponent(url.split('path=')[1]);
      return json({ path, name: path.split('/').pop(), size: 5, content: `contents of ${path}` });
    }
    if (url.includes('/browse')) {
      const path = decodeURIComponent((url.split('path=')[1] ?? '').split('&')[0]);
      return json({ path, parent: '', root: ROOT, items: listings[path] ?? [] });
    }
    return json({});
  }));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><SessionFiles root={ROOT} sessionId="s1" runtime="jcode" /></QueryClientProvider>);
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe('Files tab', () => {
  it('opens on the session\'s folder, folders first, files with their size', async () => {
    mount();
    expect(await screen.findByRole('button', { name: /src/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: /README\.md/ }).textContent).toContain('1 KB');
    const names = screen.getAllByRole('button').map((b) => b.textContent ?? '');
    expect(names.findIndex((t) => t.includes('src'))).toBeLessThan(names.findIndex((t) => t.includes('README.md')));
  });

  it('goes into a folder, shows where you are, and comes back up from the path', async () => {
    const user = userEvent.setup();
    mount();
    await user.click(await screen.findByRole('button', { name: /^src/ }));
    expect(await screen.findByRole('button', { name: /index\.ts/ })).toBeTruthy();
    const crumbs = screen.getByRole('navigation', { name: 'Folder' });
    expect(crumbs.textContent).toContain('project');
    expect(crumbs.textContent).toContain('src');

    await user.click(screen.getByRole('button', { name: 'project' }));
    expect(await screen.findByRole('button', { name: /README\.md/ })).toBeTruthy();
  });

  it('opens a file in place, and goes back to the list', async () => {
    const user = userEvent.setup();
    mount();
    await user.click(await screen.findByRole('button', { name: /README\.md/ }));
    expect(await screen.findByText(`contents of ${ROOT}/README.md`)).toBeTruthy();
    await user.click(screen.getByRole('button', { name: /README\.md/ }));
    expect(await screen.findByRole('button', { name: /^src/ })).toBeTruthy();
  });

  it('keeps the text search, one tap away', async () => {
    const user = userEvent.setup();
    mount();
    await user.click(await screen.findByRole('button', { name: 'Find text in the files' }));
    expect(screen.getByRole('searchbox', { name: /find in files/i })).toBeTruthy();
  });

  it('says so when a folder is empty', async () => {
    const user = userEvent.setup();
    listings[`${ROOT}/src`] = [];
    mount();
    await user.click(await screen.findByRole('button', { name: /^src/ }));
    expect(await screen.findByText(/nothing here yet/i)).toBeTruthy();
    listings[`${ROOT}/src`] = [{ name: 'index.ts', path: `${ROOT}/src/index.ts`, dir: false, size: 40 }];
  });
});

describe('breadcrumbs', () => {
  it('runs from the session\'s folder down to where you are', () => {
    expect(breadcrumbs('/a/b', '/a/b/c/d')).toEqual([
      { label: 'b', path: '/a/b' },
      { label: 'c', path: '/a/b/c' },
      { label: 'd', path: '/a/b/c/d' },
    ]);
    expect(breadcrumbs('/a/b/', '/a/b')).toEqual([{ label: 'b', path: '/a/b' }]);
  });
});

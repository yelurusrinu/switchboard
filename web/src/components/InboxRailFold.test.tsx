import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { InboxRail } from './Inbox';

// These cover the full left bar: Show everything. The simple bar is in InboxSimpleRail.test.tsx.
beforeEach(() => localStorage.setItem('dispatch.inbox-simple', 'off'));
afterEach(() => (vi.unstubAllGlobals(), localStorage.clear(), sessionStorage.clear()));

const now = new Date().toISOString();
const task = (id: string, project: string) => ({ id, sessionId: 's', project, source: 'manual', title: `Task ${id}`, status: 'open', needsYou: true, createdAt: now, updatedAt: now });
const tasks = [task('a', ''), task('b', 'jcode-manager')];

function mount(filter: { view: string; folder?: string } = { view: 'waiting' }) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/tasks')) return new Response(JSON.stringify({ items: tasks, counts: {} }), { status: 200 });
    if (url.includes('/inbox/counts')) return new Response(JSON.stringify({ views: { waiting: { total: 7 }, drafts: { total: 0 }, snoozed: { total: 2 }, meetings: { total: 4 } } }), { status: 200 });
    if (url.endsWith('/inbox')) return new Response(JSON.stringify({ available: true, durable: true, items: [], sources: [{ source: 'slack', conn: 'slack', connected: true, hasCredentials: true, syncing: false }] }), { status: 200 });
    return new Response('{}', { status: 200 });
  }));
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <InboxRail filter={filter as never} onFilter={() => {}} />
    </QueryClientProvider>,
  );
}

const SECTIONS = ['bookmarked', 'myviews', 'inbox', 'meetings', 'tasks'] as const;
const fold = (k: string) => screen.getByTestId(k === 'bookmarked' ? 'rail-group-bookmarked' : k === 'myviews' ? 'rail-group-myviews' : `rail-fold-${k}`);
const body = (k: string) => screen.getByTestId(`rail-body-${k}`) as HTMLElement;

describe('Every group in the left bar folds the same way', () => {
  it('each group has the same kind of header: a button with a chevron that says whether it is open', async () => {
    mount();
    await screen.findByTestId('rail-tasks');
    for (const k of SECTIONS) {
      const h = fold(k);
      expect(h.tagName, k).toBe('BUTTON');
      expect(h.getAttribute('aria-expanded'), k).toBe('true');
      expect(h.querySelector('svg, [class*="icon"], span'), k).toBeTruthy();
    }
    // One header design: the same classes on every group's header button.
    const classes = new Set(SECTIONS.map((k) => fold(k).className));
    expect(classes.size).toBe(1);
  });

  it('every group folds and opens by its header, and its rows go with it', async () => {
    mount();
    await screen.findByTestId('rail-tasks');
    for (const k of SECTIONS) {
      expect(body(k).hidden, `${k} open`).toBe(false);
      fireEvent.click(fold(k));
      expect(fold(k).getAttribute('aria-expanded'), `${k} shut`).toBe('false');
      expect(body(k).hidden, `${k} hidden`).toBe(true);
      fireEvent.click(fold(k));
      expect(body(k).hidden, `${k} open again`).toBe(false);
    }
  });

  it('Tasks folds exactly like Inbox: by its header, not by a small arrow beside a row', async () => {
    mount();
    await screen.findAllByTestId('rail-task-folder');
    expect(screen.queryByLabelText(/Hide task folders|Show task folders/)).toBeNull();
    expect(screen.getByTestId('rail-tasks').closest('[hidden]')).toBeNull();
    fireEvent.click(fold('tasks'));
    expect(body('tasks').hidden).toBe(true);
    // The rows are in the shut body, not hidden by some other control.
    expect(body('tasks').contains(screen.getAllByTestId('rail-task-folder')[0])).toBe(true);
  });

  it('a group that is shut keeps its number in sight, and an open one does not repeat it in the header', async () => {
    mount();
    await screen.findByTestId('rail-tasks');
    expect(screen.queryByTestId('rail-fold-inbox-count')).toBeNull();
    fireEvent.click(fold('inbox'));
    await waitFor(() => expect(screen.getByTestId('rail-fold-inbox-count').textContent).toBe('7'));
    fireEvent.click(fold('tasks'));
    expect(screen.getByTestId('rail-fold-tasks-count').textContent).toBe('2');
    fireEvent.click(fold('meetings'));
    await waitFor(() => expect(screen.getByTestId('rail-fold-meetings-count').textContent).toBe('4'));
    fireEvent.click(fold('tasks'));
    expect(screen.queryByTestId('rail-fold-tasks-count')).toBeNull();
  });

  it('what is shut stays shut after a reload, per group', async () => {
    const { unmount } = mount();
    await screen.findByTestId('rail-tasks');
    fireEvent.click(fold('inbox'));
    fireEvent.click(fold('tasks'));
    expect(localStorage.getItem('dispatch.rail-shut')).toContain('"inbox":true');
    expect(localStorage.getItem('dispatch.rail-shut')).toContain('"tasks":true');
    unmount();
    mount();
    await screen.findByTestId('rail-fold-inbox');
    expect(body('inbox').hidden).toBe(true);
    expect(body('tasks').hidden).toBe(true);
    expect(body('meetings').hidden).toBe(false);
    expect(body('myviews').hidden).toBe(false);
  });

  it('the groups are independent of each other', async () => {
    mount();
    await screen.findByTestId('rail-tasks');
    fireEvent.click(fold('tasks'));
    expect(body('inbox').hidden).toBe(false);
    fireEvent.click(fold('inbox'));
    expect(body('tasks').hidden).toBe(true);
    expect(body('meetings').hidden).toBe(false);
  });

  it('a search opens what is shut, so a match is never hidden, and closing it puts the folds back', async () => {
    mount();
    await screen.findAllByTestId('rail-task-folder');
    fireEvent.click(fold('inbox'));
    fireEvent.click(fold('tasks'));
    expect(body('inbox').hidden).toBe(true);
    window.dispatchEvent(new Event('wm-rail-find'));
    const box = await screen.findByLabelText('Find in the left bar');
    fireEvent.change(box, { target: { value: 'drafts' } });
    expect(body('inbox').hidden).toBe(false);
    expect(screen.getByRole('button', { name: /Drafts/ })).toBeTruthy();
    fireEvent.change(box, { target: { value: 'jcode' } });
    expect(body('tasks').hidden).toBe(false);
    fireEvent.keyDown(box, { key: 'Escape' });
    await waitFor(() => expect(body('inbox').hidden).toBe(true));
    expect(body('tasks').hidden).toBe(true);
  });

  it('there is a hairline between groups, and none above the first', async () => {
    mount();
    await screen.findByTestId('rail-tasks');
    const secs = SECTIONS.map((k) => screen.getByTestId(`rail-section-${k}`));
    // Bookmarked shows with the brief, so it leads; every later group opens with a divider.
    expect(secs[0].className).not.toContain('border-t');
    for (const s of secs.slice(1)) expect(s.className).toContain('border-t');
  });

  it('Tasks lists All tasks first, then its folders, all rows alike', async () => {
    mount();
    await screen.findAllByTestId('rail-task-folder');
    const list = screen.getByTestId('rail-task-folders-list');
    const labels = [...list.querySelectorAll('li')].map((li) => li.textContent?.replace(/\d+$/, '').trim());
    expect(labels).toEqual(['All tasks', 'My tasks', 'jcode-manager']);
  });

  it('every row in every group is the same: one icon size and one row class, so the bar reads as one list', async () => {
    mount();
    await screen.findAllByTestId('rail-task-folder');
    // Rows are the buttons that open something: they have an icon. (The "Create your first view" link is text, not a row.)
    const rows = [...document.querySelectorAll('[data-testid="inbox-rail"] section ul li > button')].filter((b) => b.querySelector('svg, [data-icon], iconify-icon, span[class*="icon"]') || b.getAttribute('data-testid')?.startsWith('rail-'));
    // Small round actions on a row (remove the brief, bookmark) are not rows, and are meant to be smaller.
    const withIcon = rows.filter((b) => b.getAttribute('data-testid') !== 'rail-new-view-empty' && !/^(rail-brief-remove|rail-view-bookmark)$/.test(b.getAttribute('data-testid') ?? '') && (b.textContent ?? '').trim() !== '');
    expect(withIcon.length).toBeGreaterThan(8);
    const size = (b: Element) => {
      const el = b.querySelector('svg, [style*="width"], [width]') as HTMLElement | SVGElement | null;
      return el ? (el.getAttribute('width') ?? (el as HTMLElement).style?.width ?? '') + '|' + ((el as HTMLElement).style?.height ?? el.getAttribute('height') ?? '') + '|' + (el.getAttribute('style') ?? '') : 'none';
    };
    expect(new Set(withIcon.map(size)).size, JSON.stringify(withIcon.map((b) => [b.textContent?.slice(0, 16), size(b)]))).toBe(1);
    // The selected / hover state is the only thing allowed to differ; everything else is one design.
    const STATE = new Set(['bg-brand-500/10', 'text-fg', 'text-fg-muted', 'hover:bg-bg-muted', 'hover:text-fg']);
    const base = (b: Element) => b.className.split(/\s+/).filter((c) => c && !STATE.has(c)).join(' ');
    expect(new Set(withIcon.map(base)).size, JSON.stringify([...new Set(withIcon.map((b) => base(b)))])).toBe(1);
  });
});

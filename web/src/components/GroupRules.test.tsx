/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { GroupRulesBlock } from './GroupRules';
import { GroupsSection } from './GroupsSection';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

function stub(rules: unknown[] = [], preview: unknown = { total: 0, rows: [] }) {
  const calls: { url: string; method: string; body?: string }[] = [];
  let list = rules;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/group-rules/preview')) return ok(preview);
    if (url.endsWith('/group-rules') && method === 'GET') return ok({ rules: list });
    if (url.endsWith('/group-rules') && method === 'PUT') {
      const b = JSON.parse(String(init?.body));
      const saved = { ...b, id: b.id ?? 'n1', applied: 0, createdAt: now };
      list = b.id ? list.map((r) => ((r as { id: string }).id === b.id ? { ...(r as object), ...saved } : r)) : [...list, saved];
      return ok({ rule: saved, filed: b.applyNow ? 3 : 0 });
    }
    if (url.includes('/group-rules/') && method === 'DELETE') { list = list.filter((r) => (r as { id: string }).id !== url.split('/').pop()); return ok({ deleted: true }); }
    if (url.endsWith('/inbox/spaces')) return ok({ spaces: [{ name: 'HDFC', waiting: 1, urgent: 0, total: 1, latest: now, issues: [{ name: 'Onboarding', waiting: 1, urgent: 0, latest: now, items: [] }] }], days: 30 });
    if (url.endsWith('/inbox/group-notes')) return ok({ notes: [] });
    return ok({});
  }));
  return calls;
}
const puts = (calls: { url: string; method: string; body?: string }[]) => calls.filter((c) => c.method === 'PUT' && c.url.endsWith('/group-rules')).map((c) => JSON.parse(c.body!));

describe('Group filters', () => {
  it('lists the filters of this group with how many they filed, and pauses and deletes one', async () => {
    const calls = stub([{ id: 'a', space: 'HDFC', issue: 'Onboarding', filter: 'domain:hdfc.bank.in subject:kit', enabled: true, applied: 7, createdAt: now }, { id: 'b', space: 'HDFC', issue: 'UAN', filter: 'body:uan', enabled: true, applied: 1, createdAt: now }]);
    render(wrap(<GroupRulesBlock space="HDFC" issue="Onboarding" />));
    const rows = await screen.findAllByTestId('group-rule');
    expect(rows).toHaveLength(1); // only this sub-group's
    expect(rows[0].textContent).toContain('domain:hdfc.bank.in subject:kit');
    expect(screen.getByTestId('group-rule-count').textContent).toBe('7 filed');
    fireEvent.click(screen.getByTestId('group-rule-toggle'));
    await waitFor(() => expect(puts(calls)[0]).toMatchObject({ id: 'a', enabled: false, space: 'HDFC', issue: 'Onboarding' }));
    fireEvent.click(await screen.findByTestId('group-rule-delete'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/group-rules/a'))).toBe(true));
  });

  it('previews what a filter would catch, writes nothing until Add, and says mail you moved stays put', async () => {
    const calls = stub([], { total: 4, wouldChange: 2, rows: [{ id: '1', title: 'Kit stuck', changes: true, now: 'Other' }, { id: '2', title: 'Kit again', changes: false, now: 'HDFC > Onboarding' }, { id: '3', title: 'Mine', changes: false, byYou: true, now: 'Friends' }] });
    render(wrap(<GroupRulesBlock space="HDFC" issue="Onboarding" />));
    fireEvent.click(await screen.findByTestId('group-rule-new'));
    expect(screen.getByTestId('group-rule-help').textContent).toContain('domain:hdfc.bank.in');
    expect((screen.getByTestId('group-rule-add') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByTestId('group-rule-input'), { target: { value: 'domain:hdfc.bank.in subject:kit' } });
    const box = await screen.findByTestId('group-rule-preview');
    await waitFor(() => expect(box.textContent).toContain('Catches 4 mails'));
    expect(box.textContent).toContain('2 would move here');
    expect(box.textContent).toContain('Mail you moved yourself stays where you put it');
    const prev = calls.find((c) => c.url.endsWith('/group-rules/preview'))!;
    expect(JSON.parse(prev.body!)).toEqual({ space: 'HDFC', issue: 'Onboarding', filter: 'domain:hdfc.bank.in subject:kit' });
    const rows = screen.getAllByTestId('group-rule-row').map((r) => r.textContent);
    expect(rows[0]).toContain('from Other');
    expect(rows[1]).toContain('already here');
    expect(rows[2]).toContain('yours: Friends');
    expect(puts(calls)).toHaveLength(0); // previewing saved nothing
    fireEvent.click(screen.getByTestId('group-rule-add'));
    await waitFor(() => expect(puts(calls)).toHaveLength(1));
    expect(puts(calls)[0]).toEqual({ space: 'HDFC', issue: 'Onboarding', filter: 'domain:hdfc.bank.in subject:kit', enabled: true, applyNow: false });
  });

  it('"Add and file what it catches now" asks the server to apply it to existing mail', async () => {
    const calls = stub([], { total: 1, wouldChange: 1, rows: [{ id: '1', title: 'x', changes: true }] });
    render(wrap(<GroupRulesBlock space="HDFC" issue="" />));
    fireEvent.click(await screen.findByTestId('group-rule-new'));
    fireEvent.change(screen.getByTestId('group-rule-input'), { target: { value: 'from:asha@x.in' } });
    fireEvent.click(screen.getByTestId('group-rule-add-now'));
    await waitFor(() => expect(puts(calls)).toHaveLength(1));
    expect(puts(calls)[0]).toMatchObject({ filter: 'from:asha@x.in', applyNow: true, issue: '' });
  });

  it('says so when a filter catches nothing, and does not preview a one-letter filter', async () => {
    const calls = stub([], { total: 0, rows: [] });
    render(wrap(<GroupRulesBlock space="HDFC" issue="" />));
    fireEvent.click(await screen.findByTestId('group-rule-new'));
    fireEvent.change(screen.getByTestId('group-rule-input'), { target: { value: 'a' } });
    await new Promise((r) => setTimeout(r, 500));
    expect(calls.some((c) => c.url.endsWith('/preview'))).toBe(false);
    fireEvent.change(screen.getByTestId('group-rule-input'), { target: { value: 'domain:nobody.example' } });
    await waitFor(() => expect(screen.getByTestId('group-rule-preview').textContent).toContain('Catches no mail in your Inbox yet'));
  });

  it('appears under each group and sub-group in Preferences', async () => {
    stub();
    render(wrap(<GroupsSection />));
    const sub = (await screen.findAllByTestId('sub-note')).find((n) => n.getAttribute('data-group') === 'HDFC > Onboarding')!;
    expect(within(sub).getByTestId('group-rule-new')).toBeTruthy();
    expect(within(await screen.findByTestId('group-note')).getByTestId('group-rule-new')).toBeTruthy();
  });
});

/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RoutinesSection } from './RoutinesSection';
import { GroupsSection } from './GroupsSection';
import { PetRoutineCard, usePetRoutine } from './PetRoutine';

// Routines: the library, making one (from the library or from a group), and the pet's quiet card.

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const spaces = { spaces: [{ name: 'HDFC', waiting: 2, urgent: 0, total: 2, latest: now, issues: [{ name: 'Onboarding follow-ups', waiting: 1, urgent: 0, latest: now, items: [] }, { name: 'UAN verification', waiting: 1, urgent: 0, latest: now, items: [] }] }, { name: 'Other', waiting: 0, urgent: 0, total: 0, latest: now, issues: [] }], days: 30 };
const sessions = { items: [{ sessionId: 'sess-ob', title: 'OB - Data', state: 'IDLE', groupId: 'g1' }, { sessionId: 'sess-x', title: 'Other agent', state: 'IDLE' }], total: 2 };
const groupTree = { items: [{ id: 'g1', serverId: 'local', parentId: null, name: 'HDFC work', position: 0, collapsed: false, createdAt: now, updatedAt: now, children: [] }] };
const wrap = (ui: React.ReactNode) => <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>;

function stub(routines: unknown[] = [], runs: unknown[] = []) {
  const calls: { url: string; method: string; body?: string }[] = [];
  let list = routines;
  let pending = runs;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body as string | undefined });
    const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 });
    if (url.endsWith('/inbox/spaces')) return ok(spaces);
    if (url.endsWith('/groups')) return ok(groupTree);
    if (url.includes('/sessions')) return ok(sessions);
    if (url.endsWith('/inbox/group-notes')) return ok({ notes: [] });
    // The pet's list ends in /routines too: it is matched first.
    if (url.endsWith('/pet/routines') && method === 'GET') return ok({ items: pending });
    if (url.endsWith('/routines') && method === 'GET') return ok({ routines: list });
    if (url.endsWith('/routines') && method === 'PUT') {
      const b = JSON.parse(String(init?.body));
      const saved = { ...b, id: b.id ?? 'new1', name: b.name ?? `${b.space}${b.issue ? ' > ' + b.issue : ''}`, createdAt: now, running: 0 };
      list = b.id ? list.map((r) => ((r as { id: string }).id === b.id ? { ...(r as object), ...saved } : r)) : [...list, saved];
      return ok({ routine: saved });
    }
    if (url.includes('/routines/') && method === 'DELETE') { list = list.filter((r) => (r as { id: string }).id !== decodeURIComponent(url.split('/').pop()!)); return ok({ deleted: true }); }
    if (url.includes('/pet/routines/') && method === 'DELETE') { pending = pending.filter((r) => (r as { id: string }).id !== decodeURIComponent(url.split('/').pop()!)); return ok({ ok: true }); }
    return ok({});
  }));
  return calls;
}
const saves = (calls: { url: string; method: string; body?: string }[]) => calls.filter((c) => c.method === 'PUT' && c.url.endsWith('/routines')).map((c) => JSON.parse(c.body!));

describe('Routines library', () => {
  it('says there are none, and says drafts only', async () => {
    stub();
    render(wrap(<RoutinesSection />));
    expect(await screen.findByTestId('routines-empty')).toBeTruthy();
    expect(screen.getByTestId('routines-section').textContent).toContain('Nothing is ever sent or posted for you');
  });

  it('lists a routine with its agent and its last run, and a paused one says Paused', async () => {
    stub([
      { id: 'r1', name: 'HDFC > Onboarding follow-ups', space: 'HDFC', issue: 'Onboarding follow-ups', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'draft a reply', enabled: true, createdAt: now, running: 1, last: { id: 'x', state: 'draft_ready', subject: 'Re: Kit', startedAt: now, seen: false } },
      { id: 'r2', name: 'WeWork', space: 'WeWork', agentSession: 's', agentTitle: 'Other', instruction: 'x', enabled: false, createdAt: now, running: 0 },
    ]);
    render(wrap(<RoutinesSection />));
    const rows = await screen.findAllByTestId('routine-row');
    expect(rows[0].textContent).toContain('With OB - Data: draft a reply');
    expect(within(rows[0]).getByTestId('routine-last').textContent).toContain('Draft ready');
    expect(within(rows[0]).getByTestId('routine-last').textContent).toContain('Re: Kit');
    expect(within(rows[0]).getByTestId('routine-last').textContent).toContain('1 running');
    expect(within(rows[1]).getByTestId('routine-last').textContent).toContain('Paused');
  });

  it('makes a routine: group, sub-group, agent and what to do, saved as enabled', async () => {
    const calls = stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    const save = await screen.findByTestId('routine-save') as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    await waitFor(() => expect(within(screen.getByTestId('routine-group')).getAllByRole('option').length).toBeGreaterThan(1));
    // The catch-all group is not offered.
    expect(within(screen.getByTestId('routine-group')).queryByRole('option', { name: 'Other' })).toBeNull();
    fireEvent.change(screen.getByTestId('routine-group'), { target: { value: 'HDFC' } });
    fireEvent.change(await screen.findByTestId('routine-issue'), { target: { value: 'Onboarding follow-ups' } });
    await screen.findAllByRole('option', { name: /OB - Data/ });
    fireEvent.click(screen.getByRole('option', { name: /OB - Data/ }));
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: 'analyse it and draft a reply' } });
    expect((screen.getByTestId('routine-save') as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toEqual({ space: 'HDFC', issue: 'Onboarding follow-ups', description: '', match: '', action: 'agent', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'analyse it and draft a reply', enabled: true });
  });

  it('cannot be saved without an agent, without saying what to do, or with neither a group nor a description', async () => {
    stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    await waitFor(() => expect(within(screen.getByTestId('routine-group')).getAllByRole('option').length).toBeGreaterThan(1));
    await screen.findAllByRole('option', { name: /OB - Data/ });
    const save = () => screen.getByTestId('routine-save') as HTMLButtonElement;
    // A group but no agent.
    fireEvent.change(screen.getByTestId('routine-group'), { target: { value: 'HDFC' } });
    expect(save().disabled).toBe(true);
    // Both, but nothing to do.
    fireEvent.click(screen.getByRole('option', { name: /OB - Data/ }));
    expect(save().disabled).toBe(false);
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: '  ' } });
    expect(save().disabled).toBe(true);
    // An agent and words but neither a group nor a description.
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: 'draft a reply' } });
    fireEvent.change(screen.getByTestId('routine-group'), { target: { value: '' } });
    expect(save().disabled).toBe(true);
    // A description alone is enough (the group is optional), and a too-short one is not.
    fireEvent.change(screen.getByTestId('routine-description-input'), { target: { value: 'ok' } });
    expect(save().disabled).toBe(true);
    fireEvent.change(screen.getByTestId('routine-description-input'), { target: { value: 'a candidate cannot submit the pre-offer kit' } });
    expect(save().disabled).toBe(false);
  });

  it('saves a description-only routine with no group, and shows it in the list', async () => {
    const calls = stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    await screen.findAllByRole('option', { name: /OB - Data/ });
    expect(screen.getByTestId('routine-filters-note').textContent).toContain('one routine, or none');
    fireEvent.change(screen.getByTestId('routine-description-input'), { target: { value: 'a candidate cannot submit the pre-offer kit' } });
    fireEvent.click(screen.getByRole('option', { name: /OB - Data/ }));
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ space: '', issue: '', description: 'a candidate cannot submit the pre-offer kit', agentSession: 'sess-ob' });
  });

  it('lists the description with the routine', async () => {
    stub([{ id: 'r1', name: 'Kit', space: '', description: 'a candidate cannot submit the kit', agentSession: 's', agentTitle: 'OB', instruction: 'x', enabled: true, createdAt: now, running: 0 }]);
    render(wrap(<RoutinesSection />));
    expect((await screen.findByTestId('routine-description')).textContent).toContain('a candidate cannot submit the kit');
    expect(screen.getByTestId('routine-last').textContent).toContain('new messages that fit');
  });

  it('pauses, resumes and deletes', async () => {
    const calls = stub([{ id: 'r1', name: 'HDFC', space: 'HDFC', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'x', enabled: true, createdAt: now, running: 0 }]);
    vi.stubGlobal('confirm', () => true);
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-toggle'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ id: 'r1', enabled: false });
    fireEvent.click(await screen.findByTestId('routine-delete'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/routines/r1'))).toBe(true));
  });
});

describe('Routine from a group', () => {
  it('opens the same form with the group and sub-group already chosen', async () => {
    const calls = stub();
    render(wrap(<GroupsSection />));
    const sub = (await screen.findAllByTestId('sub-note')).find((n) => n.getAttribute('data-group') === 'HDFC > Onboarding follow-ups')!;
    fireEvent.click(within(sub).getByTestId('group-routine'));
    expect((within(sub).getByTestId('routine-group') as HTMLSelectElement).value).toBe('HDFC');
    expect((within(sub).getByTestId('routine-issue') as HTMLSelectElement).value).toBe('Onboarding follow-ups');
    await screen.findAllByRole('option', { name: /OB - Data/ });
    fireEvent.click(within(sub).getByRole('option', { name: /OB - Data/ }));
    fireEvent.click(within(sub).getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ space: 'HDFC', issue: 'Onboarding follow-ups', agentSession: 'sess-ob', enabled: true });
  });
});

function Harness({ onOpen }: { onOpen: (id: string) => void }) {
  const p = usePetRoutine();
  return p.run ? <PetRoutineCard run={p.run} more={p.more} onClose={() => p.dismiss(p.run!)} onOpen={onOpen} /> : <span data-testid="none">none</span>;
}
const run = (o: object = {}) => ({ id: 'run1', routineId: 'r1', itemId: 'gmail-thread-1', subject: 'Re: Onboarding Kit', state: 'draft_ready', startedAt: now, seen: false, routineName: 'HDFC > Onboarding follow-ups', ...o });

describe('The pet and a routine that ended', () => {
  it('draft ready: says so, names the routine, opens the message, and says nothing is sent', async () => {
    stub([], [run()]);
    const onOpen = vi.fn();
    render(wrap(<Harness onOpen={onOpen} />));
    const card = await screen.findByTestId('pet-routine');
    expect(screen.getByTestId('pet-routine-title').textContent).toBe('Draft ready');
    expect(card.textContent).toContain('Re: Onboarding Kit');
    expect(card.textContent).toContain('HDFC > Onboarding follow-ups');
    expect(card.textContent).toContain('Nothing is sent from here');
    fireEvent.click(screen.getByTestId('pet-routine-open'));
    expect(onOpen).toHaveBeenCalledWith('gmail-thread-1');
  });

  it('a run that needs you says what happened, in words', async () => {
    stub([], [run({ state: 'no_draft', note: 'The agent finished without leaving a draft.' }), run({ id: 'run2', state: 'failed', note: 'Could not reach the agent (OB - Data).' })]);
    render(wrap(<Harness onOpen={() => {}} />));
    expect((await screen.findByTestId('pet-routine-title')).textContent).toBe('Finished, no draft');
    expect(screen.getByTestId('pet-routine-note').textContent).toContain('without leaving a draft');
    expect(screen.getByTestId('pet-routine').textContent).toContain('+1 more');
    expect(screen.getByTestId('pet-routine-open').textContent).toBe('Open message');
  });

  it('is told once: closing marks it seen, and it stays closed even if the server still lists it', async () => {
    const calls = stub([], [run()]);
    render(wrap(<Harness onOpen={() => {}} />));
    await screen.findByTestId('pet-routine');
    fireEvent.click(screen.getByTestId('pet-routine-close'));
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/pet/routines/run1'))).toBe(true));
    await waitFor(() => expect(screen.queryByTestId('pet-routine')).toBeNull());
  });

  it('says nothing when there is nothing to say (quiet: no card when a routine starts)', async () => {
    stub([], []);
    render(wrap(<Harness onOpen={() => {}} />));
    expect(await screen.findByTestId('none')).toBeTruthy();
  });
});


describe('Editing a routine and acting on any kind of message', () => {
  const rt = { id: 'r1', name: 'Kit follow-ups', space: 'HDFC', issue: 'Onboarding follow-ups', description: 'a kit problem', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'draft a reply', enabled: true, createdAt: now, running: 0 };

  it('Edit opens the form with everything the routine already says, and saves the SAME routine', async () => {
    const calls = stub([rt]);
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-edit'));
    expect((await screen.findByTestId('routine-form')).getAttribute('data-editing')).toBe('1');
    expect((screen.getByTestId('routine-name') as HTMLInputElement).value).toBe('Kit follow-ups');
    expect((screen.getByTestId('routine-description-input') as HTMLTextAreaElement).value).toBe('a kit problem');
    expect((screen.getByTestId('routine-what') as HTMLTextAreaElement).value).toBe('draft a reply');
    await waitFor(() => expect((screen.getByTestId('routine-group') as HTMLSelectElement).value).toBe('HDFC'));
    expect(screen.getByTestId('routine-agent').getAttribute('data-value')).toBe('sess-ob');
    expect(screen.getByTestId('routine-save').textContent).toBe('Save changes');
    fireEvent.change(screen.getByTestId('routine-name'), { target: { value: 'Kit and PAN follow-ups' } });
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: 'review it and report' } });
    fireEvent.change(screen.getByTestId('routine-description-input'), { target: { value: 'a kit or PAN problem' } });
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    // The id is kept (it is the same routine, so it keeps the date it started) and it stays enabled.
    expect(saves(calls)[0]).toMatchObject({ id: 'r1', name: 'Kit and PAN follow-ups', instruction: 'review it and report', description: 'a kit or PAN problem', space: 'HDFC', issue: 'Onboarding follow-ups', agentSession: 'sess-ob', agentTitle: 'OB - Data', enabled: true });
    await waitFor(() => expect(screen.queryByTestId('routine-edit-row')).toBeNull());
  });

  it('editing a paused routine keeps it paused; Cancel changes nothing; an agent that is gone can still be kept', async () => {
    const calls = stub([{ ...rt, enabled: false, agentSession: 'sess-gone', agentTitle: 'Old agent' }]);
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-edit'));
    await screen.findByTestId('routine-form');
    // The agent is not in the sessions list, but it is still selected, by its old name.
    await waitFor(() => expect(screen.getByTestId('routine-agent').getAttribute('data-value')).toBe('sess-gone'));
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: 'changed' } });
    fireEvent.click(screen.getByTestId('routine-edit-cancel'));
    expect(screen.queryByTestId('routine-form')).toBeNull();
    expect(saves(calls)).toHaveLength(0);
    fireEvent.click(screen.getByTestId('routine-edit'));
    await screen.findByTestId('routine-form');
    fireEvent.change(screen.getByTestId('routine-what'), { target: { value: 'changed' } });
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ id: 'r1', enabled: false, agentSession: 'sess-gone', agentTitle: 'Old agent', instruction: 'changed' });
  });

  it('a description-only routine can be edited without a group', async () => {
    const calls = stub([{ ...rt, space: '', issue: '' }]);
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-edit'));
    await screen.findByTestId('routine-form');
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ id: 'r1', space: '', description: 'a kit problem' });
  });

  it('does not say email: it says messages, and names the kinds', async () => {
    stub([rt]);
    render(wrap(<RoutinesSection />));
    const text = (await screen.findByTestId('routines-section')).textContent ?? '';
    expect(text).toContain('Slack or Teams message, GitHub notification or ticket');
    expect(text).not.toMatch(/new mail lands/i);
    fireEvent.click(screen.getByTestId('routine-new'));
    const form = (await screen.findByTestId('routine-form')).textContent ?? '';
    expect(form).toContain('When a new message arrives');
    expect(form).toContain('And the message is about');
    expect(form).toContain('Any kind counts: email, Slack, Teams, GitHub, tickets');
    expect(form).not.toMatch(/the mail is about|new mail lands/i);
    expect((screen.getByTestId('routine-what') as HTMLTextAreaElement).value).not.toMatch(/email/i);
  });

  it('a run that reported back is shown as that, and the pet opens the agent for it, not the message', async () => {
    stub([], [run({ state: 'reported', note: 'The agent finished and reported back in its session.', agentSession: 'sess-ob', itemId: 'github-1', subject: 'A pull request' })]);
    const opened: string[] = [];
    const sessions: string[] = [];
    render(wrap(<PetRoutineCard run={run({ state: 'reported', agentSession: 'sess-ob', itemId: 'github-1' }) as never} onClose={() => undefined} onOpen={(id) => opened.push(id)} onOpenSession={(id) => sessions.push(id)} />));
    expect(screen.getByTestId('pet-routine-title').textContent).toBe('Reported back');
    expect(screen.getByTestId('pet-routine-open').textContent).toBe('Open the report');
    fireEvent.click(screen.getByTestId('pet-routine-open'));
    expect(sessions).toEqual(['sess-ob']);
    expect(opened).toEqual([]);
  });
});


describe('Routines do more than hand to an agent', () => {
  const choose = (v: string) => fireEvent.click(screen.getByTestId(`routine-action-${v}`));

  it('a filter and an action make a routine with no agent: mark done, ignore, make a task', async () => {
    const calls = stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    await screen.findByTestId('routine-form');
    // Agent is the default, and shows its agent and instruction fields.
    expect(screen.getByTestId('routine-action-agent').getAttribute('aria-checked')).toBe('true');
    expect(screen.getByTestId('routine-agent')).toBeTruthy();
    fireEvent.change(screen.getByTestId('routine-match'), { target: { value: 'from:digest@news.example' } });
    // A filter alone is not enough for an agent routine: it still needs an agent.
    expect((screen.getByTestId('routine-save') as HTMLButtonElement).disabled).toBe(true);
    for (const [v, label] of [['done', 'Mark done'], ['ignore', 'Ignore'], ['task', 'Make a task']] as const) {
      choose(v);
      expect(screen.queryByTestId('routine-agent')).toBeNull(); // no agent, no instruction
      expect(screen.queryByTestId('routine-what')).toBeNull();
      expect(screen.getByTestId('routine-direct-note').textContent).toContain('no agent');
      expect(screen.getByTestId(`routine-action-${v}`).textContent).toBe(label);
      expect((screen.getByTestId('routine-save') as HTMLButtonElement).disabled).toBe(false);
    }
    choose('ignore');
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ match: 'from:digest@news.example', action: 'ignore', agentSession: '', instruction: '', space: '', enabled: true });
    expect(saves(calls)[0]).not.toHaveProperty('snoozeHours');
  });

  it('snooze asks how long, digits only, and sends it; nothing selects nothing', async () => {
    const calls = stub();
    render(wrap(<RoutinesSection />));
    fireEvent.click(await screen.findByTestId('routine-new'));
    await screen.findByTestId('routine-form');
    choose('snooze');
    const save = () => screen.getByTestId('routine-save') as HTMLButtonElement;
    expect(save().disabled).toBe(true); // no group, filter or description yet
    fireEvent.change(screen.getByTestId('routine-match'), { target: { value: 'in:#alerts' } });
    expect(save().disabled).toBe(false);
    const hours = screen.getByTestId('routine-snooze-hours') as HTMLInputElement;
    expect(hours.value).toBe('24');
    fireEvent.change(hours, { target: { value: '4x8' } });
    expect(hours.value).toBe('48');
    fireEvent.change(hours, { target: { value: '' } });
    expect(save().disabled).toBe(true); // how long is needed
    fireEvent.change(hours, { target: { value: '48' } });
    fireEvent.click(save());
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ match: 'in:#alerts', action: 'snooze', snoozeHours: 48 });
    // Switching away from snooze does not send a stale time.
  });

  it('lists what each routine does and its filter, and Edit starts from them', async () => {
    const calls = stub([
      { id: 'r1', name: 'from:digest@news.example', space: '', match: 'from:digest@news.example', action: 'done', agentSession: '', agentTitle: '', instruction: '', enabled: true, createdAt: now, running: 0 },
      { id: 'r2', name: 'Later', space: '', match: 'in:#alerts', action: 'snooze', snoozeHours: 48, agentSession: '', agentTitle: '', instruction: '', enabled: true, createdAt: now, running: 0 },
      { id: 'r3', name: 'Kit', space: 'HDFC', description: 'a kit problem', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'draft it', enabled: true, createdAt: now, running: 0 },
    ]);
    render(wrap(<RoutinesSection />));
    const rows = await screen.findAllByTestId('routine-row');
    expect(within(rows[0]).getByTestId('routine-does').textContent).toBe('Marks it done');
    expect(within(rows[0]).getByTestId('routine-match-line').textContent).toContain('from:digest@news.example');
    expect(within(rows[1]).getByTestId('routine-does').textContent).toBe('Snoozes it for 48 hours');
    expect(within(rows[2]).getByTestId('routine-does').textContent).toBe('With OB - Data: draft it'); // an old routine has no action: it is an agent routine
    expect(within(rows[2]).queryByTestId('routine-match-line')).toBeNull();
    // Edit the snooze one: its action and time come back, and saving keeps them.
    fireEvent.click(within(rows[1]).getByTestId('routine-edit'));
    await screen.findByTestId('routine-form');
    expect(screen.getByTestId('routine-action-snooze').getAttribute('aria-checked')).toBe('true');
    expect((screen.getByTestId('routine-snooze-hours') as HTMLInputElement).value).toBe('48');
    expect((screen.getByTestId('routine-match') as HTMLInputElement).value).toBe('in:#alerts');
    fireEvent.click(screen.getByTestId('routine-save'));
    await waitFor(() => expect(saves(calls)).toHaveLength(1));
    expect(saves(calls)[0]).toMatchObject({ id: 'r2', action: 'snooze', snoozeHours: 48, match: 'in:#alerts' });
  });

  it('shows what a routine learned from Wrong, and lets you forget one rule', async () => {
    const calls = stub([{ id: 'r3', name: 'Kit', space: 'HDFC', description: 'a kit problem', agentSession: 'sess-ob', agentTitle: 'OB - Data', instruction: 'draft it', enabled: true, createdAt: now, running: 0, notes: ['Not for vendor invoices', 'Not for newsletters'] }]);
    render(wrap(<RoutinesSection />));
    const notes = await screen.findAllByTestId('routine-learned-note');
    expect(notes.map((n) => n.textContent)).toEqual(['Not for vendor invoices', 'Not for newsletters']);
    fireEvent.click(within(notes[0]).getByTestId('routine-learned-forget'));
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.url.endsWith('/routines/r3/notes'))).toBe(true));
    const put = calls.find((c) => c.method === 'PUT' && c.url.endsWith('/routines/r3/notes'))!;
    expect(JSON.parse(put.body!)).toEqual({ notes: ['Not for newsletters'] }); // only the one you forgot is gone
  });
});

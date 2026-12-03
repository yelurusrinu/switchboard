/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AgentList, ExpertPicker, type HandoverTarget } from './Handover';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const now = new Date().toISOString();
const g = (id: string, name: string, children: unknown[] = []) => ({ id, serverId: 'local', parentId: null, name, position: 0, collapsed: false, createdAt: now, updatedAt: now, children });
const groups = { items: [g('g1', 'HDFC', [g('g2', 'Onboarding')]), g('g3', 'Empty group')] };
const s = (sessionId: string, title: string, groupId?: string, extra: object = {}) => ({ sessionId, title, state: 'IDLE', runtime: 'jcode', serverId: 'local', updatedAt: now, groupId, ...extra });
const sessions = { items: [s('a', 'Kit agent', 'g1'), s('b', 'PAN agent', 'g2', { project: 'pan-service' }), s('c', 'Loose agent'), s('d', 'Lost agent', 'gone-group')], total: 4 };

function mount(props: Partial<React.ComponentProps<typeof AgentList>> = {}) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(String(url).endsWith('/groups') ? groups : sessions), { status: 200 })));
  const picked: (string | undefined)[] = [];
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AgentList value={null} onChange={(id) => picked.push(id)} {...props} />
    </QueryClientProvider>,
  );
  return picked;
}
const names = () => screen.getAllByTestId('agent-group').map((x) => x.getAttribute('data-group'));
const inGroup = (name: string) => within(screen.getAllByTestId('agent-group').find((x) => x.getAttribute('data-group') === name)!).queryAllByTestId('agent-option').map((o) => o.textContent);

describe('AgentList: every group, its agents under it, and a search', () => {
  it('shows each group (nested ones too, empty ones too) with its agents under it, and the rest under "Not in a group"', async () => {
    mount();
    await screen.findByText(/Kit agent/);
    expect(names()).toEqual(['HDFC', 'Onboarding', 'Empty group', 'Not in a group']);
    expect(inGroup('HDFC')[0]).toContain('Kit agent');
    expect(inGroup('Onboarding')[0]).toContain('PAN agent');
    expect(inGroup('Empty group')).toEqual([]);
    // An agent whose group no longer exists is not lost.
    const rest = inGroup('Not in a group').join('|');
    expect(rest).toContain('Loose agent');
    expect(rest).toContain('Lost agent');
  });

  it('searches by name, folder or group name, and hides groups with no match', async () => {
    mount();
    await screen.findByText(/Kit agent/);
    const box = screen.getByLabelText('Find an agent');
    fireEvent.change(box, { target: { value: 'pan-service' } }); // a folder
    expect(names()).toEqual(['Onboarding']);
    fireEvent.change(box, { target: { value: 'hdfc' } }); // a group name: its agents
    expect(names()).toEqual(['HDFC']);
    fireEvent.change(box, { target: { value: 'loose' } });
    expect(names()).toEqual(['Not in a group']);
    fireEvent.change(box, { target: { value: 'zzz' } });
    expect(screen.getByText('No agent matches.')).toBeTruthy();
  });

  it('picks an agent, marks the chosen one, and offers "none" only when asked', async () => {
    const picked = mount({ value: 'a', none: 'Choose when handing over' });
    const opt = await screen.findByRole('option', { name: /Kit agent/ });
    expect(opt.getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('option', { name: /PAN agent/ }).getAttribute('aria-selected')).toBe('false');
    fireEvent.click(screen.getByRole('option', { name: /PAN agent/ }));
    fireEvent.click(screen.getByTestId('agent-none'));
    expect(picked).toEqual(['b', undefined]);
    cleanup();
    mount();
    await screen.findByText(/Kit agent/);
    expect(screen.queryByTestId('agent-none')).toBeNull();
  });

  it('keeps an agent that is not in the list (being edited) selected and visible', async () => {
    mount({ value: 'old', keep: { id: 'old', label: 'Old agent' } });
    const opt = await screen.findByRole('option', { name: /Old agent/ });
    expect(opt.getAttribute('aria-selected')).toBe('true');
    await waitFor(() => expect(screen.getAllByTestId('agent-group').length).toBeGreaterThan(0));
  });
});

describe('Hand over to an expert uses the same grouped list', () => {
  it('"An expert already on it" shows the groups with their agents and hands over to the one picked', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(String(url).endsWith('/groups') ? groups : String(url).includes('/agents/location') ? { editable: true, chosen: '' } : sessions), { status: 200 })));
    const targets: HandoverTarget[] = [];
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ExpertPicker item={null} initialPrompt="please look" onPick={(t) => targets.push(t)} />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByTestId('handover-existing'));
    await screen.findByText(/Kit agent/);
    expect(names()).toEqual(['HDFC', 'Onboarding', 'Empty group', 'Not in a group']);
    fireEvent.change(screen.getByLabelText('Find an agent'), { target: { value: 'hdfc' } });
    expect(names()).toEqual(['HDFC']);
    fireEvent.click(screen.getByRole('option', { name: /Kit agent/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Hand over' }));
    expect(targets).toEqual([{ kind: 'existing', sessionId: 'a', prompt: 'please look' }]);
  });
});

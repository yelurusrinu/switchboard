import { afterEach, describe, expect, it, vi } from 'vitest';
import { installAssistantBridge } from './petBridge';
import { hasToolTwin } from './pageActionTools';

afterEach(() => {
  delete (window as unknown as { __assistantRun?: unknown }).__assistantRun;
  vi.unstubAllGlobals();
});

const run = () => (window as unknown as { __assistantRun: (t: string, p?: object) => Promise<string> }).__assistantRun;
function stubTools(reply = 'Handed over to an existing agent.') {
  const calls: { url: string; body: Record<string, unknown> }[] = [];
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    calls.push({ url: String(url), body: init?.body ? JSON.parse(String(init.body)) : {} });
    return new Response(JSON.stringify({ text: reply }), { status: 200 });
  }));
  return calls;
}

describe('the pet running an action whose page is not open', () => {
  it('a hand-over still works: the same work runs as a server tool, from any page', async () => {
    const calls = stubTools();
    const off = installAssistantBridge();
    const out = await run()('inbox.handover', { id: 'github-1', instruction: 'Review PR 520. Do not approve.', sessionId: 'session_wolf_1' });
    expect(out).toBe('Handed over to an existing agent.');
    expect(calls).toHaveLength(1);
    expect(calls[0].url).toContain('/tools/inbox_handover');
    expect(calls[0].body).toEqual({ args: { id: 'github-1', instruction: 'Review PR 520. Do not approve.', session_id: 'session_wolf_1' } });
    off?.();
  });

  it('a hand-over with no agent named asks for a new one', async () => {
    const calls = stubTools();
    const off = installAssistantBridge();
    await run()('inbox.handover', { id: 'github-1', instruction: 'Review this.' });
    expect(calls[0].body).toEqual({ args: { id: 'github-1', instruction: 'Review this.', session_id: '' } });
    off?.();
  });

  it('the common page actions run through their tools, with the tool\'s own parameter names', async () => {
    const calls = stubTools('ok');
    const off = installAssistantBridge();
    await run()('inbox.done', { ids: ['a', 'b'] });
    await run()('inbox.task', { id: 'c' });
    await run()('inbox.reply', { id: 'gmail-thread-x', text: ' thanks ', note: 'true' });
    await run()('mail.archive', { ids: ['d'] });
    await run()('tasks.add', { title: ' Call the bank ' });
    await run()('meeting.stop', { id: 'meeting-m1' });
    expect(calls.map((c) => c.url.split('/tools/')[1])).toEqual(['inbox_done', 'inbox_make_task', 'inbox_reply', 'mail_archive', 'tasks_add', 'meeting_stop']);
    expect(calls[0].body).toEqual({ args: { ids: ['a', 'b'] } });
    expect(calls[1].body).toEqual({ args: { ids: ['c'] } });
    expect(calls[2].body).toEqual({ args: { id: 'gmail-thread-x', text: 'thanks', note: true } });
    expect(calls[4].body).toEqual({ args: { title: 'Call the bank', detail: '' } });
    expect(calls[5].body).toEqual({ args: { id: 'm1' } });
    off?.();
  });

  it('refuses nonsense before calling anything: no item, an empty reply', async () => {
    const calls = stubTools();
    const off = installAssistantBridge();
    await expect(run()('inbox.done', {})).rejects.toThrow(/which message/i);
    await expect(run()('inbox.reply', { id: 'x', text: '  ' })).rejects.toThrow(/reply is empty/i);
    expect(calls).toHaveLength(0);
    off?.();
  });

  it('only what is about the screen itself keeps the old message; a session draft says what to do', async () => {
    const calls = stubTools();
    const off = installAssistantBridge();
    for (const t of ['inbox.open', 'inbox.layout', 'inbox.search', 'inbox.drafts', 'tasks.open', 'focus.set']) {
      expect(hasToolTwin(t)).toBe(false);
      await expect(run()(t, {})).rejects.toThrow(/not open in Switchboard now/);
    }
    await expect(run()('session.draft', { text: 'x' })).rejects.toThrow(/session page that is not open any more/);
    expect(calls).toHaveLength(0);
    off?.();
  });

  it('a tool that fails says why', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'X', message: 'could not reach that agent' } }), { status: 502 })));
    const off = installAssistantBridge();
    await expect(run()('inbox.handover', { id: 'github-1', instruction: 'x' })).rejects.toThrow(/could not reach that agent/);
    off?.();
  });
});

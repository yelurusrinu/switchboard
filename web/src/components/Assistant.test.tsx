/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Assistant } from './Assistant';
import { useAssistantProvider } from '../lib/assistant';

afterEach(() => vi.unstubAllGlobals());

function Page({ run }: { run: (p: Record<string, unknown>) => Promise<string> }) {
  useAssistantProvider({
    id: 'test',
    page: 'Inbox',
    suggestions: ['Summarise'],
    context: () => ({ items: [{ id: 'a', email: 'hdfc.bgv@equal.in' }] }),
    actions: [{ type: 'inbox.done', description: 'Mark done', params: { ids: 'ids' }, run }],
  });
  return null;
}

describe('Assistant', () => {
  it('sends the page context, shows the proposal, and runs it only when confirmed', async () => {
    const bodies: Record<string, unknown>[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      bodies.push(JSON.parse(String(init?.body)));
      return new Response(JSON.stringify({ reply: 'One from hdfc.bgv@equal.in.', actions: [{ type: 'inbox.done', params: { ids: ['a'] }, label: 'Mark 1 done' }], tookMs: 5 }), { status: 200 });
    }));
    const run = vi.fn(async () => 'Marked 1 done');
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><Page run={run} /><Assistant /></QueryClientProvider>);

    fireEvent.click(screen.getByTestId('assistant-launcher'));
    expect(await screen.findByText('Looking at: Inbox')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Ask the assistant'), { target: { value: 'mark all from hdfc.bgv@equal.in done' } });
    fireEvent.keyDown(screen.getByLabelText('Ask the assistant'), { key: 'Enter' });

    const card = await screen.findByTestId('assistant-proposal');
    expect(card.textContent).toContain('Mark 1 done');
    expect(bodies[0]).toMatchObject({ page: 'Inbox', question: 'mark all from hdfc.bgv@equal.in done' });
    expect(JSON.stringify(bodies[0].context)).toContain('hdfc.bgv@equal.in');
    expect(run).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Do it' }));
    await waitFor(() => expect(run).toHaveBeenCalledWith({ ids: ['a'] }));
    expect((await screen.findByText(/Marked 1 done/)).textContent).toContain('✓');
  });

  it('minimises (not closes): the answer still comes, and the pet shows it is waiting', async () => {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    vi.stubGlobal('fetch', vi.fn(async () => {
      await gate;
      return new Response(JSON.stringify({ reply: 'Three are waiting on you.', actions: [], tookMs: 5 }), { status: 200 });
    }));
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><Page run={vi.fn()} /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    fireEvent.change(screen.getByLabelText('Ask the assistant'), { target: { value: 'what is waiting?' } });
    fireEvent.keyDown(screen.getByLabelText('Ask the assistant'), { key: 'Enter' });
    const min = screen.getByTestId('assistant-minimise');
    expect(min.getAttribute('aria-label')).toBe('Minimise assistant');
    expect(min.getAttribute('title')).toContain('keeps working');
    fireEvent.click(min);
    expect(screen.getByTestId('assistant-launcher').getAttribute('aria-label')).toContain('working on it');
    release();
    await waitFor(() => expect(screen.getByTestId('assistant-unseen')).toBeTruthy());
    expect(screen.getByTestId('assistant-launcher').getAttribute('aria-label')).toContain('has answered');
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    expect(await screen.findByText('Three are waiting on you.')).toBeTruthy();
    expect(screen.queryByTestId('assistant-unseen')).toBeNull();
  });

  it('shows an action\'s own chooser in the chat and runs with what was chosen', async () => {
    vi.stubGlobal('fetch', vi.fn(async () =>
      new Response(JSON.stringify({ reply: 'Handing it over.', actions: [{ type: 'inbox.handover', params: { id: 'a' }, label: 'Hand over' }], tookMs: 5 }), { status: 200 }),
    ));
    const run = vi.fn(async () => 'Handed over');
    function FormPage() {
      useAssistantProvider({
        id: 'form',
        page: 'Inbox',
        context: () => ({}),
        actions: [{
          type: 'inbox.handover',
          description: 'Hand over',
          run,
          form: ({ params, submit }) => <button type="button" onClick={() => submit({ ...params, target: { kind: 'existing', sessionId: 's1' } })}>Pick s1</button>,
        }],
      });
      return null;
    }
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><FormPage /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    fireEvent.change(screen.getByLabelText('Ask the assistant'), { target: { value: 'give this to the acme session' } });
    fireEvent.keyDown(screen.getByLabelText('Ask the assistant'), { key: 'Enter' });
    fireEvent.click(await screen.findByRole('button', { name: 'Pick s1' }));
    // No generic "Do it" for a form action: the choice is the confirmation.
    expect(screen.queryByRole('button', { name: 'Do it' })).toBeNull();
    await waitFor(() => expect(run).toHaveBeenCalledWith({ id: 'a', target: { kind: 'existing', sessionId: 's1' } }));
  });

  it('opens and closes with ⌘J', async () => {
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><Assistant /></QueryClientProvider>);
    fireEvent.keyDown(window, { key: 'j', metaKey: true });
    expect(await screen.findByRole('dialog', { name: 'Assistant' })).toBeTruthy();
    fireEvent.keyDown(window, { key: 'j', metaKey: true });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Assistant' })).toBeNull());
  });
});

describe('Assistant provider priority', () => {
  it('prefers the page over the app-wide fallback, whatever mounts last', async () => {
    const { useActiveAssistantProvider } = await import('../lib/assistant');
    function Fallback({ children }: { children?: React.ReactNode }) {
      // Registered by a parent: its effect runs after its child's.
      useAssistantProvider({ id: 'app', priority: 0, page: 'Home', context: () => null, actions: [] });
      return <>{children}</>;
    }
    function Child() {
      useAssistantProvider({ id: 'inbox', page: 'Inbox', context: () => null, actions: [] });
      return null;
    }
    function Show() {
      return <p data-testid="active">{useActiveAssistantProvider()?.page}</p>;
    }
    render(<Fallback><Child /><Show /></Fallback>);
    await waitFor(() => expect(screen.getByTestId('active').textContent).toBe('Inbox'));
  });
});

describe('Assistant: approving a draft by saying so', () => {
  it('sends the waiting draft on "draft is looking good, send it", without asking the model again', async () => {
    const asked: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body));
      asked.push(body.question);
      return new Response(JSON.stringify({ reply: 'Here is a draft.', actions: [{ type: 'inbox.reply', params: { id: 'a', text: 'Hi Priya, SSO ships in Q4.' }, label: 'Reply to Priya' }], tookMs: 5 }), { status: 200 });
    }));
    const run = vi.fn(async () => 'Sent to Priya');
    function ReplyPage() {
      useAssistantProvider({ id: 'reply', page: 'Inbox', context: () => ({}), actions: [{ type: 'inbox.reply', description: 'Reply', params: { id: 'id', text: 'text' }, run }] });
      return null;
    }
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><ReplyPage /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = screen.getByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'draft a reply to Priya' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    expect((await screen.findByTestId('assistant-proposal')).textContent).toContain('or say “send it”');
    fireEvent.change(screen.getByLabelText('Edit before sending'), { target: { value: 'Hi Priya, SSO ships in Q4. Thanks!' } });
    fireEvent.change(box, { target: { value: 'draft is looking good, send it' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(run).toHaveBeenCalledWith({ id: 'a', text: 'Hi Priya, SSO ships in Q4. Thanks!' }));
    expect(asked).toEqual(['draft a reply to Priya']);
    expect((await screen.findByText(/✓ Sent to Priya/)).textContent).toContain('✓');
    expect(screen.getAllByText(/Sent to Priya/)).toHaveLength(1);
  });

  it('knows a go-ahead from a new request', async () => {
    const { GO_AHEAD } = await import('./Assistant');
    for (const yes of ['send it', 'Send it.', 'looks good, send it', 'draft is looking good, send it', 'ok send', 'yes', 'go ahead', 'lgtm', 'Perfect, send it please'])
      expect(GO_AHEAD.test(yes), yes).toBe(true);
    for (const no of ['send it to Venkat instead', 'make it shorter', 'what is waiting on me', 'no', 'send a reply to Jay'])
      expect(GO_AHEAD.test(no), no).toBe(false);
  });
});

describe('Assistant: a revised draft', () => {
  it('replaces the one still waiting, so "send it" sends the new text', async () => {
    let n = 0;
    vi.stubGlobal('fetch', vi.fn(async () => {
      n++;
      const text = n === 1 ? 'Hi Mei, I will send the 3.2 notes by tomorrow noon. Thanks!' : 'Will send the 3.2 notes by noon tomorrow.';
      return new Response(JSON.stringify({ reply: 'Draft', actions: [{ type: 'inbox.reply', params: { id: 'm', text }, label: 'Reply to Mei' }], tookMs: 5 }), { status: 200 });
    }));
    const run = vi.fn(async () => 'Sent');
    function P() {
      useAssistantProvider({ id: 'rev', page: 'Inbox', context: () => ({}), actions: [{ type: 'inbox.reply', description: 'Reply', params: { id: 'id', text: 'text' }, run }] });
      return null;
    }
    render(<QueryClientProvider client={new QueryClient()}><P /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = screen.getByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'draft a reply to Mei' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await screen.findByTestId('assistant-proposal');
    fireEvent.change(box, { target: { value: 'make it one sentence' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(screen.getAllByTestId('assistant-proposal')).toHaveLength(2));
    expect(screen.getByText('Replaced by the new draft')).toBeTruthy();
    fireEvent.change(box, { target: { value: 'send it' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(run).toHaveBeenCalledWith({ id: 'm', text: 'Will send the 3.2 notes by noon tomorrow.' }));
    expect(run).toHaveBeenCalledTimes(1);
  });
});

describe('Assistant: each question keeps where it was asked', () => {
  it('sends the context of the moment, tags the answer, and runs its action on that page after you moved', async () => {
    let release: (r: Response) => void = () => {};
    const bodies: { page: string; context: { page: unknown } }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_u: string, init: RequestInit) => {
      bodies.push(JSON.parse(String(init.body)));
      return new Promise<Response>((res) => (release = res));
    }));
    const inboxRun = vi.fn(async () => 'Sent');
    const tasksRun = vi.fn(async () => 'Nope');
    function P({ where }: { where: 'inbox' | 'tasks' }) {
      useAssistantProvider(
        where === 'inbox'
          ? { id: 'inbox', page: 'Inbox', focus: () => 'Priya Nair: Acme SSO', context: () => ({ subject: 'Acme SSO' }), actions: [{ type: 'inbox.reply', description: 'Reply', params: { id: 'id', text: 'text' }, run: inboxRun }] }
          : { id: 'tasks', page: 'Tasks', context: () => ({ tasks: [] }), actions: [{ type: 'inbox.reply', description: 'Other', params: {}, run: tasksRun }] },
      );
      return null;
    }
    const qc = new QueryClient();
    const view = render(<QueryClientProvider client={qc}><P where="inbox" /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = screen.getByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'draft a reply' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    expect(screen.getByTestId('chat-context').textContent).toContain('Priya Nair: Acme SSO');
    // Move to Tasks while it thinks.
    view.rerender(<QueryClientProvider client={qc}><P where="tasks" /><Assistant /></QueryClientProvider>);
    await screen.findByText('Still working on this. You can keep browsing.');
    expect(bodies[0].page).toBe('Inbox · Priya Nair: Acme SSO');
    expect(bodies[0].context.page).toEqual({ subject: 'Acme SSO' });
    release(new Response(JSON.stringify({ reply: 'Here is a draft', actions: [{ type: 'inbox.reply', params: { id: 'm', text: 'Hi' }, label: 'Reply to Priya' }], tookMs: 5 }), { status: 200 }));
    await screen.findByText('About: Priya Nair: Acme SSO');
    expect(screen.getByTestId('assistant-looking-at').textContent).toContain('Tasks');
    fireEvent.change(box, { target: { value: 'send it' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    await waitFor(() => expect(inboxRun).toHaveBeenCalledWith({ id: 'm', text: 'Hi' }));
    expect(tasksRun).not.toHaveBeenCalled();
  });

  it('shows answers as Markdown, and keeps the buttons out of the text box', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ reply: '**Two** to do:\n\n- Reply to Priya\n- Sign the NDA', actions: [], tookMs: 5 }), { status: 200 })));
    const run = vi.fn(async () => '');
    render(<QueryClientProvider client={new QueryClient()}><Page run={run} /><Assistant /></QueryClientProvider>);
    fireEvent.click(screen.getByTestId('assistant-launcher'));
    const box = await screen.findByLabelText('Ask the assistant');
    fireEvent.change(box, { target: { value: 'what is left?' } });
    fireEvent.keyDown(box, { key: 'Enter' });
    const md = await screen.findByTestId('chat-answer-md');
    await waitFor(() => expect(md.querySelector('strong')?.textContent).toBe('Two'));
    expect(md.querySelectorAll('li')).toHaveLength(2);
    expect(md.textContent).not.toContain('**');
    // The text box spans the composer; the buttons are in their own row, not beside it.
    const composer = screen.getByTestId('chat-composer');
    expect(composer.firstElementChild).toBe(box);
    const send = composer.querySelector('button[type=submit]');
    expect(send?.parentElement).not.toBe(composer);
    expect(send?.parentElement).toBe(box.nextElementSibling);
  });
});

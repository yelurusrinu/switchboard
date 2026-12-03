import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Spinner, UIcon } from '@equal-work/ui';
import { api } from '../lib/api';

/**
 * Toolkit → Writing, the part about greetings: how you open a message to each person ("Hi
 * Lijesh Sir", a bare "Hi", "Hi Senthil"). It is learned from what you send, and from your Sent mail
 * once if you ask; drafts then open that way for that person. Here you can read your Sent mail, look
 * up what is known about one person (and forget it), and list people and domains it must not learn
 * from or shape drafts for.
 */
export function GreetingsSection() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ['writing-exclude'], queryFn: api.writingExclude });
  const items = list.data?.items ?? [];
  const save = useMutation({
    mutationFn: (next: string[]) => api.writingExcludeSet(next),
    onSuccess: (d) => queryClient.setQueryData(['writing-exclude'], d),
  });
  const [draft, setDraft] = useState('');
  const learn = useMutation({ mutationFn: () => api.writingLearnSent('gmail') });
  const [who, setWho] = useState('');
  const look = useQuery({
    queryKey: ['writing-greetings', who],
    queryFn: () => api.writingGreetings(who),
    enabled: /@/.test(who),
    retry: 0,
  });
  const [pin, setPin] = useState('');
  const pinned = useMutation({
    mutationFn: (form: string) => api.writingGreetingPin(who, form),
    onSuccess: () => {
      setPin('');
      void queryClient.invalidateQueries({ queryKey: ['writing-greetings'] });
    },
  });
  const forget = useMutation({
    mutationFn: (to?: string) => api.writingGreetingsForget(to),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['writing-greetings'] }),
  });

  const addItem = () => {
    const v = draft.trim().toLowerCase();
    if (!v || items.includes(v)) return setDraft('');
    save.mutate([...items, v], { onSuccess: () => setDraft('') });
  };

  return (
    <div className="space-y-4" data-testid="greetings">
      <div>
        <h3 className="text-[13px] font-medium text-fg">Greetings</h3>
        <p className="mt-0.5 text-[12px] text-fg-muted">
          Drafts open the way you open for each person ("Hi Lijesh Sir", just "Hi", "Hi Senthil"), learned from what you send. Only the opening line is kept, never the message.
        </p>
      </div>

      <div className="rounded-xl border border-border/70 p-3">
        <p className="text-[12.5px] font-medium text-fg">Start from my sent mail</p>
        <p className="mt-0.5 text-[12px] text-fg-muted">Reads your recent Gmail Sent folder once (up to 400 messages), keeps how each one opens for its one recipient, and nothing else.</p>
        <div className="mt-2 flex items-center gap-2">
          <Button size="sm" variant="primary" onClick={() => learn.mutate()} disabled={learn.isPending} data-testid="learn-sent">
            {learn.isPending ? 'Reading…' : 'Learn from my sent mail'}
          </Button>
          {learn.isPending && <Spinner size="sm" />}
          {learn.data && (
            <span className="text-[12px] text-fg-muted" data-testid="learn-sent-result">
              Read {learn.data.read}, learned {learn.data.learned} greeting{learn.data.learned === 1 ? '' : 's'} for {learn.data.people} {learn.data.people === 1 ? 'person' : 'people'}.
            </span>
          )}
          {learn.error && <span className="text-[12px] text-danger">{(learn.error as Error).message}</span>}
        </div>
      </div>

      <div className="rounded-xl border border-border/70 p-3">
        <p className="text-[12.5px] font-medium text-fg">How do I open for someone?</p>
        <input
          value={who}
          onChange={(e) => setWho(e.target.value.trim())}
          placeholder="their email address"
          aria-label="Email address to look up"
          className="mt-1.5 h-8 w-full rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          data-testid="greeting-who"
        />
        {/@/.test(who) && look.data && (
          <div className="mt-2" data-testid="greeting-result">
            {look.data.pinned && (
              <p className="mb-1 text-[12px] text-fg" data-testid="greeting-pinned">
                Set by you: always “{look.data.pinned},”.{' '}
                <button type="button" onClick={() => pinned.mutate('')} className="text-fg-subtle hover:text-fg" data-testid="greeting-unpin">Remove</button>
              </p>
            )}
            {look.data.excluded ? (
              <p className="text-[12px] text-fg-muted">On the exclude list: nothing is learned about them.</p>
            ) : look.data.greetings.length === 0 ? (
              <p className="text-[12px] text-fg-muted">Nothing learned yet.</p>
            ) : (
              <>
                <ul className="space-y-0.5 text-[12.5px]">
                  {look.data.greetings.map((g) => (
                    <li key={g.form} className="flex items-center gap-2">
                      <span className="font-medium">{g.form}</span>
                      <span className="text-fg-subtle">used {g.uses} time{g.uses === 1 ? '' : 's'}</span>
                    </li>
                  ))}
                </ul>
                <p className="mt-1 text-[12px] text-fg-muted" data-testid="greeting-chosen">
                  {look.data.settled ? `Drafts to them open with “${look.data.chosen},”.` : 'Not settled yet: drafts are left to the writer until one way is used at least twice.'}
                </p>
                <button type="button" onClick={() => forget.mutate(who)} className="mt-1 text-[12px] text-fg-subtle hover:text-danger" data-testid="greeting-forget">
                  Forget this person
                </button>
              </>
            )}
            {!look.data.excluded && (
              <form
                className="mt-2 flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (pin.trim()) pinned.mutate(pin.trim());
                }}
              >
                <input
                  value={pin}
                  onChange={(e) => setPin(e.target.value)}
                  placeholder="Always open with… e.g. Hi Lijesh Sir"
                  aria-label="Always open with"
                  className="h-8 min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
                  data-testid="greeting-pin-input"
                />
                <Button size="sm" variant="outline" type="submit" disabled={!pin.trim() || pinned.isPending} data-testid="greeting-pin">
                  Set
                </Button>
              </form>
            )}
            {pinned.error && <p className="mt-1 text-[12px] text-danger" data-testid="greeting-pin-error">{(pinned.error as Error).message}</p>}
          </div>
        )}
      </div>

      <div>
        <p className="text-[12.5px] font-medium text-fg">Do not learn from, or change drafts for</p>
        <p className="mt-0.5 text-[12px] text-fg-muted">An address (a@b.in), a domain (@hdfc.bank.in), or a company domain. Adding an address also forgets what was learned about it.</p>
        {items.length > 0 && (
          <ul className="mt-2 flex flex-wrap gap-1.5" data-testid="exclude-list">
            {items.map((it) => (
              <li key={it} className="inline-flex items-center gap-1 rounded-full border border-border/70 bg-bg-subtle/60 px-2.5 py-0.5 text-[12px]">
                {it}
                <button type="button" aria-label={`Remove ${it}`} onClick={() => save.mutate(items.filter((x) => x !== it))} className="text-fg-subtle hover:text-fg">
                  <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
                </button>
              </li>
            ))}
          </ul>
        )}
        <form
          className="mt-2 flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            addItem();
          }}
        >
          <input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="@company.com or name@company.com"
            aria-label="Add to the exclude list"
            className="h-8 min-w-0 flex-1 rounded-lg border border-border/70 bg-bg px-2.5 text-[12.5px] placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
            data-testid="exclude-input"
          />
          <Button size="sm" variant="outline" type="submit" disabled={!draft.trim() || save.isPending} data-testid="exclude-add">
            Add
          </Button>
        </form>
        {save.error && <p className="mt-1 text-[12px] text-danger">{(save.error as Error).message}</p>}
      </div>
    </div>
  );
}

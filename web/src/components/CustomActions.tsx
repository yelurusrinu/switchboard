import { useIsCompact } from '../lib/useIsCompact';
import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Modal, Popover, UIcon } from '@equal-work/ui';
import { api, type CustomAction, type CustomActionSuggestion, type InboxItem } from '../lib/api';

/**
 * Custom message actions (docs/PENDING.md -14): a saved reply-all or forward
 * that adds the same people with the same ask, run from the message's action
 * buttons. Running one opens the composer filled in; nothing is sent until
 * Send. Doing the same thing by hand three times offers to save it.
 */

/** Open the action editor: { initial?: Partial<CustomAction>, sig?, itemId? }. */
export const EDIT_ACTION_EVENT = 'inbox:edit-action';
/** A suggestion just came up after a send: { itemId, suggestion }. */
export const ACTION_SUGGESTION_EVENT = 'inbox:action-suggestion';
/** Run an action on the open message: { itemId, actionId }. */
export const RUN_ACTION_EVENT = 'inbox:run-action';

const addrOf = (a: string) => (/<([^>]+)>/.exec(a)?.[1] ?? a).trim().toLowerCase();

/**
 * Reply-all plus the action's people: To gets addTo, Cc the rest plus addCc.
 * Nobody twice; someone the action puts in To leaves Cc.
 */
export function mergeAdded(to: string[], cc: string[], addTo: string[], addCc: string[]): [string[], string[]] {
  const seen = new Set<string>();
  const inTo = new Set(addTo.map(addrOf));
  const outTo: string[] = [];
  const outCc: string[] = [];
  for (const a of [...to, ...addTo]) {
    const k = addrOf(a);
    if (!k || seen.has(k)) continue;
    seen.add(k);
    outTo.push(a);
  }
  for (const a of [...cc, ...addCc]) {
    const k = addrOf(a);
    if (!k || seen.has(k) || inTo.has(k)) continue;
    seen.add(k);
    outCc.push(a);
  }
  return [outTo, outCc];
}

const short = (a: string) => {
  const name = /^\s*"?([^"<]+?)"?\s*</.exec(a)?.[1];
  return name ? name.split(' ')[0] : addrOf(a).split('@')[0];
};

/** "To Priya · Cc Dan, Ravi": who an action adds, in a few words. */
export function actionPeople(a: Pick<CustomAction, 'addTo' | 'addCc' | 'mode'>): string {
  const to = (a.addTo ?? []).map(short);
  const cc = (a.addCc ?? []).map(short);
  const parts = [to.length ? `${a.mode === 'forward' ? 'Forward to' : 'To'} ${to.join(', ')}` : '', cc.length ? `Cc ${cc.join(', ')}` : ''].filter(Boolean);
  return parts.join(' · ') || (a.mode === 'forward' ? 'Forward' : 'Reply all');
}

export function useCustomActions(itemId?: string) {
  return useQuery({
    queryKey: ['inbox-actions', itemId ?? ''],
    queryFn: () => api.inboxActions(itemId),
    staleTime: 60_000,
    retry: 1,
  });
}

/**
 * The thread toolbar's actions: the ones that fit this message as buttons,
 * the rest (and New action, Edit) in a menu. Email only.
 */
export function ThreadActionButtons({ item, active, onRun }: { item: InboxItem; active?: string; onRun: (a: CustomAction) => void }) {
  const q = useCustomActions(item.id);
  const actions = q.data?.actions ?? [];
  const fit = new Set(q.data?.matching ?? []);
  const shown = actions.filter((a) => fit.has(a.id)).slice(0, 3);
  const rest = actions.filter((a) => !shown.includes(a));
  const phone = useIsCompact();
  const tool = (on: boolean) =>
    `inline-flex ${phone ? 'h-8 w-9 justify-center' : 'max-w-[12rem] px-2 py-1'} items-center gap-1 rounded-md text-[12px] transition-colors ${on ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`;
  const edit = (a?: CustomAction) => window.dispatchEvent(new CustomEvent(EDIT_ACTION_EVENT, { detail: { initial: a, itemId: item.id } }));
  return (
    <>
      {shown.map((a) => (
        <button key={a.id} type="button" onClick={() => onRun(a)} className={tool(active === a.id)} title={`${a.name}: ${actionPeople(a)}`} aria-label={phone ? a.name : undefined} data-testid="custom-action">
          <UIcon name="solar:bolt-linear" size={phone ? 18 : 14} className="shrink-0 text-brand-400" aria-hidden />
          {!phone && <span className="truncate">{a.name}</span>}
        </button>
      ))}
      <Popover
        align="end"
        trigger={({ toggle, ref }) => (
          <button ref={ref as React.RefObject<HTMLButtonElement>} type="button" onClick={toggle} className={tool(false)} aria-label="Actions" title="Your saved actions" data-testid="custom-actions-menu">
            <UIcon name={shown.length ? 'solar:alt-arrow-down-linear' : 'solar:bolt-linear'} size={phone ? 18 : 14} aria-hidden />
            {!shown.length && !phone && 'Actions'}
          </button>
        )}
      >
        {(close: () => void) => (
          <div className="w-72 p-1" role="menu" data-testid="custom-actions-list">
            {rest.length === 0 && shown.length === 0 && (
              <p className="px-2.5 py-2 text-[12px] text-fg-subtle">
                Save a reply you send often (who to add, what to say) and run it here in one click. After you add the same people three times, Switchboard offers to save it.
              </p>
            )}
            {[...shown, ...rest].map((a) => (
              <div key={a.id} className="group flex items-center gap-1 rounded-md hover:bg-bg-muted">
                <button type="button" role="menuitem" onClick={() => (close(), onRun(a))} className="min-w-0 flex-1 px-2.5 py-1.5 text-left">
                  <span className="block truncate text-[12.5px] text-fg">{a.name}</span>
                  <span className="block truncate text-[11.5px] text-fg-subtle">{actionPeople(a)}</span>
                </button>
                <button type="button" onClick={() => (close(), edit(a))} aria-label={`Edit ${a.name}`} title="Edit" className="mr-1 grid h-6 w-6 shrink-0 place-items-center rounded text-fg-subtle opacity-0 hover:text-fg group-hover:opacity-100 focus:opacity-100">
                  <UIcon name="solar:pen-linear" size={13} aria-hidden />
                </button>
              </div>
            ))}
            <div className="my-1 h-px bg-border/60" />
            <button type="button" role="menuitem" onClick={() => (close(), edit())} className="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-[12.5px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="custom-action-new">
              <UIcon name="solar:add-circle-linear" size={14} aria-hidden />
              New action
            </button>
          </div>
        )}
      </Popover>
    </>
  );
}

/** The editor: name, reply or forward, who to add, what to say, when to offer it. */
export function ActionEditor() {
  const [open, setOpen] = useState<{ initial?: Partial<CustomAction>; sig?: string; itemId?: string } | null>(null);
  useEffect(() => {
    const on = (e: Event) => setOpen((e as CustomEvent).detail ?? {});
    window.addEventListener(EDIT_ACTION_EVENT, on);
    return () => window.removeEventListener(EDIT_ACTION_EVENT, on);
  }, []);
  if (!open) return null;
  return <ActionForm key={open.initial?.id ?? open.sig ?? 'new'} {...open} onClose={() => setOpen(null)} />;
}

const list = (s: string) =>
  s
    .split(/[,;\n]+/)
    .map((x) => x.trim())
    .filter(Boolean);

function ActionForm({ initial, sig, onClose }: { initial?: Partial<CustomAction>; sig?: string; itemId?: string; onClose: () => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState(initial?.name ?? '');
  const [mode, setMode] = useState<'reply' | 'forward'>(initial?.mode ?? 'reply');
  const [to, setTo] = useState((initial?.addTo ?? []).join(', '));
  const [cc, setCc] = useState((initial?.addCc ?? []).join(', '));
  const [text, setText] = useState(initial?.text ?? '');
  const [generate, setGenerate] = useState(!!initial?.generate);
  const [keywords, setKeywords] = useState((initial?.keywords ?? []).join(', '));
  const save = useMutation({
    mutationFn: () =>
      api.inboxActionSave({ id: initial?.id, name, mode, addTo: list(to), addCc: list(cc), text, generate, keywords: list(keywords), sig }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['inbox-actions'] });
      onClose();
    },
  });
  const del = useMutation({
    mutationFn: () => api.inboxActionDelete(initial!.id!),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['inbox-actions'] });
      onClose();
    },
  });
  const field = 'h-8 w-full rounded-md border border-border/60 bg-transparent px-2.5 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none';
  const label = 'mb-1 block text-[12px] text-fg-muted';
  return (
    <Modal open onClose={onClose} title={initial?.id ? 'Edit action' : 'New action'} size="md">
      <form
        className="space-y-3"
        data-testid="action-editor"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <div>
          <label className={label} htmlFor="act-name">Name</label>
          <input id="act-name" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. Document pendency" className={field} maxLength={60} />
        </div>
        <div className="flex gap-1.5" role="radiogroup" aria-label="What it does">
          {(['reply', 'forward'] as const).map((m) => (
            <button key={m} type="button" role="radio" aria-checked={mode === m} onClick={() => setMode(m)} className={`rounded-md border px-2.5 py-1 text-[12px] ${mode === m ? 'border-brand-500/60 bg-brand-500/15 text-fg' : 'border-border/70 text-fg-muted hover:text-fg'}`}>
              {m === 'reply' ? 'Reply all, and add' : 'Forward to'}
            </button>
          ))}
        </div>
        <div className="grid grid-cols-2 gap-2">
          <div>
            <label className={label} htmlFor="act-to">To</label>
            <input id="act-to" value={to} onChange={(e) => setTo(e.target.value)} placeholder="colleague@company.com" className={field} />
          </div>
          <div>
            <label className={label} htmlFor="act-cc">Cc</label>
            <input id="act-cc" value={cc} onChange={(e) => setCc(e.target.value)} placeholder="lead@company.com, ops@company.com" className={field} />
          </div>
        </div>
        <div>
          <label className={label} htmlFor="act-text">{generate ? 'What the draft should say' : 'Message'}</label>
          <textarea
            id="act-text"
            value={text}
            onChange={(e) => setText(e.target.value)}
            rows={3}
            placeholder={generate ? 'Ask them to check and respond' : 'Hi, could you check this and respond? Thanks'}
            className="w-full resize-y rounded-md border border-border/60 bg-transparent px-2.5 py-1.5 text-[12.5px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
          />
          <label className="mt-1 flex items-center gap-1.5 text-[12px] text-fg-muted">
            <input type="checkbox" checked={generate} onChange={(e) => setGenerate(e.target.checked)} />
            Write a fresh draft from this each time (in your voice, for that message)
          </label>
        </div>
        <div>
          <label className={label} htmlFor="act-kw">Offer it on messages that mention</label>
          <input id="act-kw" value={keywords} onChange={(e) => setKeywords(e.target.value)} placeholder="pendency, document pending" className={field} />
          <p className="mt-1 text-[11.5px] text-fg-subtle">It shows as a button on those messages, and is always in the Actions menu. Running it fills the reply; you still press Send.</p>
        </div>
        {save.error && <p className="text-[12px] text-danger">{(save.error as Error).message}</p>}
        <div className="flex items-center gap-2 pt-1">
          {initial?.id && (
            <Button type="button" size="sm" variant="ghost" onClick={() => del.mutate()} disabled={del.isPending} className="text-danger">
              Delete
            </Button>
          )}
          <span className="flex-1" />
          <Button type="button" size="sm" variant="ghost" onClick={onClose}>Cancel</Button>
          <Button type="submit" size="sm" variant="primary" disabled={save.isPending || !name.trim()} data-testid="action-save">
            {save.isPending ? 'Saving…' : 'Save action'}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

/**
 * "You've done this 3 times": after a send, or on any message while a
 * suggestion is open. Save (opens the editor, filled in) or Not now.
 */
export function ActionSuggestionCard({ itemId }: { itemId: string }) {
  const qc = useQueryClient();
  const q = useCustomActions(itemId);
  const [fresh, setFresh] = useState<CustomActionSuggestion | null>(null);
  useEffect(() => {
    const on = (e: Event) => {
      const d = (e as CustomEvent<{ itemId: string; suggestion: CustomActionSuggestion }>).detail;
      if (d?.itemId === itemId) setFresh(d.suggestion);
    };
    window.addEventListener(ACTION_SUGGESTION_EVENT, on);
    return () => window.removeEventListener(ACTION_SUGGESTION_EVENT, on);
  }, [itemId]);
  const sg = fresh ?? q.data?.suggestions?.[0];
  const dismiss = useMutation({
    mutationFn: (sig: string) => api.inboxActionDismiss(sig),
    onSuccess: () => {
      setFresh(null);
      void qc.invalidateQueries({ queryKey: ['inbox-actions'] });
    },
  });
  if (!sg) return null;
  return (
    <div className="mx-8 mt-4 rounded-xl border border-brand-500/30 bg-brand-500/[0.05] px-4 py-2.5 text-[12.5px]" data-testid="action-suggestion">
      <p className="text-fg">
        <UIcon name="solar:bolt-linear" size={13} className="mr-1 inline text-brand-400" aria-hidden />
        You have done this {sg.count} times: {sg.mode === 'forward' ? 'forwarded' : 'replied'} adding {actionPeople(sg)}. Save it as an action?
      </p>
      <div className="mt-1.5 flex gap-2">
        <Button
          size="sm"
          variant="primary"
          onClick={() => {
            setFresh(null);
            window.dispatchEvent(
              new CustomEvent(EDIT_ACTION_EVENT, {
                detail: { sig: sg.sig, itemId, initial: { name: sg.name, mode: sg.mode, addTo: sg.addTo, addCc: sg.addCc, text: sg.text, keywords: sg.keywords } },
              }),
            );
          }}
          data-testid="suggestion-save"
        >
          Save as action
        </Button>
        <Button size="sm" variant="ghost" onClick={() => dismiss.mutate(sg.sig)} disabled={dismiss.isPending}>
          Not now
        </Button>
      </div>
    </div>
  );
}

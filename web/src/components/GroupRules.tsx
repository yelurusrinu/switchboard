import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, UIcon } from '@equal-work/ui';
import { api, type GroupRule } from '../lib/api';
import { QUERY_HELP } from '../lib/inboxQuery';

/**
 * Filters that file mail into a group: the group you point it at gets every mail the filter catches, in code,
 * before any guess. Built on the Inbox's own filter language, so what works in the search box works here:
 * from:, domain:, subject:, body:, to:, in: and -term for "not".
 *
 * Mail you moved yourself stays where you put it, and a filter beats the model's guess. While you type, the
 * Inbox is checked and you see how many mails the filter would catch and which would move. Nothing is written
 * until you press Add.
 */
const SHORT_HELP = QUERY_HELP.filter((h) => /^(from|domain|subject|body|word|to|-from)/.test(h.example));

export function GroupRulesBlock({ space, issue }: { space: string; issue: string }) {
  const qc = useQueryClient();
  const rules = useQuery({ queryKey: ['group-rules'], queryFn: api.groupRules, staleTime: 15_000 });
  const mine = (rules.data?.rules ?? []).filter((r) => r.space === space && (r.issue ?? '') === issue);
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const [typed, setTyped] = useState('');
  // The preview waits for you to pause typing: one cheap read per pause.
  useEffect(() => {
    const t = window.setTimeout(() => setTyped(filter.trim()), 350);
    return () => window.clearTimeout(t);
  }, [filter]);
  const preview = useQuery({
    queryKey: ['group-rule-preview', space, issue, typed],
    queryFn: () => api.groupRulePreview(space, issue, typed),
    enabled: open && typed.length > 1,
    staleTime: 0,
    retry: 0,
  });
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['group-rules'] });
    void qc.invalidateQueries({ queryKey: ['inbox'] });
  };
  const add = useMutation({
    mutationFn: (applyNow: boolean) => api.groupRuleSave({ space, issue, filter: filter.trim(), enabled: true, applyNow }),
    onSuccess: () => {
      setFilter('');
      setTyped('');
      setOpen(false);
      refresh();
    },
  });
  const toggle = useMutation({ mutationFn: (r: GroupRule) => api.groupRuleSave({ id: r.id, space: r.space, issue: r.issue, filter: r.filter, enabled: !r.enabled }), onSuccess: refresh });
  const del = useMutation({ mutationFn: (id: string) => api.groupRuleDelete(id), onSuccess: refresh });
  const p = preview.data;
  const settled = typed === filter.trim();
  return (
    <div className="mt-1.5" data-testid="group-rules" data-group={`${space}${issue ? ' > ' + issue : ''}`}>
      {mine.length > 0 && (
        <ul className="space-y-0.5" data-testid="group-rule-list">
          {mine.map((r) => (
            <li key={r.id} className="flex items-center gap-1.5 text-[12px] text-fg-muted" data-testid="group-rule" data-enabled={r.enabled ? '1' : '0'}>
              <UIcon name="solar:filter-linear" size={12} className={`shrink-0 ${r.enabled ? 'text-brand-400' : 'text-fg-subtle'}`} aria-hidden />
              <code className={`min-w-0 flex-1 truncate font-mono text-[11.5px] ${r.enabled ? 'text-fg' : 'text-fg-subtle line-through'}`} title={r.filter}>{r.filter}</code>
              <span className="shrink-0 text-[11px] text-fg-subtle" data-testid="group-rule-count">{r.applied} filed</span>
              <button type="button" onClick={() => toggle.mutate(r)} className="shrink-0 text-[11px] text-fg-subtle hover:text-fg" data-testid="group-rule-toggle">{r.enabled ? 'Pause' : 'Resume'}</button>
              <button type="button" onClick={() => del.mutate(r.id)} aria-label={`Delete the filter ${r.filter}`} className="shrink-0 text-fg-subtle hover:text-danger" data-testid="group-rule-delete">
                <UIcon name="solar:close-circle-linear" size={13} aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      <button type="button" onClick={() => setOpen((o) => !o)} className="mt-0.5 inline-flex items-center gap-1 text-[11.5px] text-fg-subtle hover:text-fg" data-testid="group-rule-new">
        <UIcon name="solar:filter-linear" size={12} aria-hidden />
        {open ? 'Cancel' : 'Add a filter: mail that matches is filed here'}
      </button>
      {open && (
        <div className="mt-1.5 space-y-1.5 rounded-lg border border-border/70 p-2" data-testid="group-rule-form">
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            maxLength={400}
            placeholder='e.g. domain:hdfc.bank.in subject:kit'
            aria-label="Filter"
            className="h-8 w-full rounded-lg border border-border/70 bg-bg px-2.5 font-mono text-[12px] placeholder:font-sans placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
            data-testid="group-rule-input"
          />
          <p className="text-[11px] text-fg-subtle" data-testid="group-rule-help">
            {SHORT_HELP.map((h) => h.example).join('  ·  ')}. Several words in one filter must all match; add another filter for “or”.
          </p>
          {typed.length > 1 && (
            <div className="text-[11.5px] text-fg-muted" data-testid="group-rule-preview" aria-live="polite">
              {!settled || preview.isFetching ? (
                'Checking your Inbox…'
              ) : preview.isError ? (
                <span className="text-danger">Could not check.</span>
              ) : p?.empty || !p ? null : p.total === 0 ? (
                'Catches no mail in your Inbox yet.'
              ) : (
                <>
                  <span className="text-fg">Catches {p.total} mail{p.total === 1 ? '' : 's'}</span>
                  {p.wouldChange !== undefined && p.wouldChange > 0 ? `, ${p.wouldChange} would move here` : ', none would move'}
                  {p.rows.some((r) => r.byYou) ? '. Mail you moved yourself stays where you put it.' : '.'}
                  <ul className="mt-1 space-y-0.5">
                    {p.rows.slice(0, 5).map((r) => (
                      <li key={r.id} className="flex gap-1.5 truncate text-[11px] text-fg-subtle" data-testid="group-rule-row">
                        <span className="min-w-0 flex-1 truncate">{r.title || '(no subject)'}</span>
                        <span className="shrink-0">{r.byYou ? `yours: ${r.now}` : r.changes ? (r.now ? `from ${r.now}` : 'not filed yet') : 'already here'}</span>
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </div>
          )}
          {add.error && <p className="text-[12px] text-danger" role="alert">{(add.error as Error).message}</p>}
          <div className="flex justify-end gap-1.5">
            <Button size="sm" variant="outline" disabled={filter.trim().length < 2 || add.isPending} onClick={() => add.mutate(false)} data-testid="group-rule-add">
              Add for new mail
            </Button>
            <Button size="sm" disabled={filter.trim().length < 2 || add.isPending} onClick={() => add.mutate(true)} data-testid="group-rule-add-now">
              Add and file what it catches now
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

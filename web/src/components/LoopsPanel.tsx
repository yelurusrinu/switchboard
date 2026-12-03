import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { UIcon } from '@equal-work/ui';
import { api, type Loop } from '../lib/api';
import { BY_LABEL, DECIDING, STATE, loopProgress, type By } from './Loops';

/**
 * Loops, in the Sessions sidebar: a fold above the groups, because a loop is a few agents' sessions working together
 * and belongs beside the sessions, not in a separate library. Closed it is one line ("Loops · 2 need you"); open it
 * lists the loops, "Needs you" first, finished ones folded away. Clicking one opens it in a tab beside the sessions.
 *
 * Nothing shows until there is a loop, so someone who never uses them sees no new furniture. "New loop" is always
 * reachable from the Groups header ("loop"), and from here once the fold is open.
 */

const LOOPS_OPEN_KEY = 'jcode-manager.loops.open';
const LOOPS_BY_KEY = 'jcode-manager.loops.by';

function remembered<T extends string>(key: string, allowed: readonly T[], fallback: T): T {
  try {
    const v = window.localStorage.getItem(key);
    return (allowed as readonly string[]).includes(v ?? '') ? (v as T) : fallback;
  } catch {
    return fallback;
  }
}
function remember(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    /* storage refused: it just will not be remembered */
  }
}

/** The section a loop sits in for a way of grouping. Grouping by state is the default and the only one that shows no headings when everything is in one place. */
function sectionOf(l: Loop, by: By): string {
  if (by === 'project') return l.project || 'No project';
  if (by === 'group') return l.groups?.[0] || 'No group';
  if (DECIDING.includes(l.state)) return 'Needs you';
  if (l.state === 'running') return 'Working';
  return 'Finished';
}

export function groupForSidebar(loops: Loop[], by: By): { title: string; loops: Loop[] }[] {
  const order: string[] = by === 'state' ? ['Needs you', 'Working', 'Finished'] : [];
  const map = new Map<string, Loop[]>();
  for (const l of loops) {
    const k = sectionOf(l, by);
    if (!map.has(k)) map.set(k, []);
    map.get(k)!.push(l);
    if (!order.includes(k)) order.push(k);
  }
  if (by !== 'state') {
    const none = by === 'project' ? 'No project' : 'No group';
    const needs = (k: string) => (map.get(k) ?? []).some((l) => DECIDING.includes(l.state));
    order.sort((a, b) => (a === none ? 1 : b === none ? -1 : Number(needs(b)) - Number(needs(a))));
  }
  return order.filter((k) => map.has(k)).map((k) => ({ title: k, loops: map.get(k)! }));
}

function Dot({ l }: { l: Loop }) {
  const asks = DECIDING.includes(l.state);
  return (
    <span className="relative grid h-4 w-4 shrink-0 place-items-center">
      <UIcon name="solar:refresh-circle-bold-duotone" size={15} className={`${STATE[l.state].tone} ${l.state === 'running' ? 'animate-spin [animation-duration:3s]' : ''}`} aria-hidden />
      {asks && <span className="absolute -right-0.5 -top-0.5 h-1.5 w-1.5 rounded-full bg-warning" aria-hidden />}
    </span>
  );
}

export function LoopsPanel({ selectedKey, onOpen, onNew }: { selectedKey?: string | null; onOpen: (loopId: string) => void; onNew: () => void }) {
  const list = useQuery({ queryKey: ['loops'], queryFn: api.loops, refetchInterval: 5000 });
  const loops = useMemo(() => list.data?.loops ?? [], [list.data]);
  const [open, setOpenState] = useState(() => remembered(LOOPS_OPEN_KEY, ['1', '0'] as const, '1') === '1');
  const [by, setByState] = useState<By>(() => remembered(LOOPS_BY_KEY, ['state', 'project', 'group'] as const, 'state'));
  const [showFinished, setShowFinished] = useState(false);
  const groups = useMemo(() => groupForSidebar(loops, by), [loops, by]);
  const needYou = loops.filter((l) => DECIDING.includes(l.state)).length;
  const working = loops.filter((l) => l.state === 'running').length;
  if (loops.length === 0) return null;
  const toggle = () => {
    setOpenState(!open);
    remember(LOOPS_OPEN_KEY, open ? '0' : '1');
  };
  const setBy = (b: By) => {
    setByState(b);
    remember(LOOPS_BY_KEY, b);
  };
  const summary = [needYou && `${needYou} need${needYou === 1 ? 's' : ''} you`, working && `${working} working`].filter(Boolean).join(', ');
  return (
    <section className="mb-3 border-b border-border pb-3" data-testid="loops-panel" aria-label="Loops">
      <div className="flex items-center gap-1">
        <button type="button" onClick={toggle} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-1.5 rounded px-1.5 py-1 text-left hover:bg-bg-muted" data-testid="loops-fold">
          <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={12} className="text-fg-subtle" aria-hidden />
          <span className="text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Loops</span>
          <span className="truncate text-[11.5px] text-fg-muted" data-testid="loops-summary">{summary || `${loops.length} in all`}</span>
          {!open && needYou > 0 && <span className="ml-auto h-2 w-2 shrink-0 rounded-full bg-warning" aria-hidden />}
        </button>
        {open && (
          <button type="button" onClick={onNew} aria-label="New loop" title="New loop: agents that hand work back and forth" className="grid h-6 w-6 shrink-0 place-items-center rounded text-fg-muted hover:bg-bg-muted hover:text-brand-300" data-testid="loops-new">
            <UIcon name="solar:add-circle-linear" size={15} aria-hidden />
          </button>
        )}
      </div>
      {open && (
        <div className="mt-1 space-y-1.5">
          {loops.length > 2 && (
            <div className="flex gap-1 px-1" role="group" aria-label="Group loops" data-testid="loops-by">
              {(Object.keys(BY_LABEL) as By[]).map((k) => (
                <button key={k} type="button" aria-pressed={by === k} onClick={() => setBy(k)} className={`rounded-full px-2 py-0.5 text-[11px] ${by === k ? 'bg-brand-500/15 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg'}`} data-testid={`loops-by-${k}`}>
                  {BY_LABEL[k].replace('By ', '')}
                </button>
              ))}
            </div>
          )}
          {groups.map((g) => {
            const finished = by === 'state' && g.title === 'Finished';
            const hide = finished && !showFinished;
            // With one section and grouping by state, a heading says nothing the rows do not.
            const heading = !(by === 'state' && groups.length === 1 && !finished);
            return (
              <div key={g.title} data-testid="loops-group" data-title={g.title}>
                {heading && (
                  <p className="flex items-center gap-1.5 px-2 pb-0.5 pt-1 text-[10.5px] font-medium uppercase tracking-wider text-fg-subtle">
                    {g.title}
                    <span className="font-normal normal-case tracking-normal">{g.loops.length}</span>
                    {finished && (
                      <button type="button" onClick={() => setShowFinished((v) => !v)} className="ml-1 font-normal normal-case tracking-normal text-fg-muted hover:text-fg" data-testid="loops-finished-toggle">
                        {showFinished ? 'Hide' : 'Show'}
                      </button>
                    )}
                  </p>
                )}
                {!hide && (
                  <ul>
                    {g.loops.map((l) => (
                      <li key={l.id}>
                        <button
                          type="button"
                          onClick={() => onOpen(l.id)}
                          aria-current={selectedKey === `loop:${l.id}` ? 'true' : undefined}
                          className={`flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left hover:bg-bg-muted ${selectedKey === `loop:${l.id}` ? 'bg-bg-muted' : ''}`}
                          data-testid="loops-row"
                          data-state={l.state}
                        >
                          <span className="mt-0.5"><Dot l={l} /></span>
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-[12.5px] text-fg">{l.name}</span>
                            <span className={`block truncate text-[11px] ${DECIDING.includes(l.state) ? 'text-warning' : 'text-fg-subtle'}`}>{loopProgress(l)}</span>
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

import { useMemo, useState, type ReactNode } from 'react';
import { Spinner, UIcon, cx } from '@equal-work/ui';

interface Stat {
  key: string;
  count: number;
}
export interface OrgPerson {
  id: string;
  name: string;
  role: string;
  lang: string;
  focus: string;
  turns: number;
  topics: Stat[] | null;
}
interface Asset {
  id: string;
  name: string;
  location: string;
  status: string;
  notes: string;
}
interface Stock {
  sku: string;
  name: string;
  location: string;
  qty: number;
  unit: string;
  reorderAt: number;
}
interface Customer {
  id: string;
  name: string;
  product: string;
  notes: string;
}
interface OrgDoc {
  id: string;
  title: string;
  kind: string;
  lang: string;
  source: string;
}
interface Rec {
  id: string;
  title: string;
  priority: string;
  status: string;
  createdAt: string;
}
interface Recurrence {
  key: string;
  count: number;
  ids: string[] | null;
  note: string;
}
export interface OrgUnit {
  id: string;
  parent?: string;
  name: string;
  kind: string;
  about?: string;
  lead?: OrgPerson;
  people: OrgPerson[];
  assets: Asset[];
  stock: Stock[];
  customers: Customer[];
  docs: OrgDoc[];
  open: Rec[];
  history: Rec[];
  recurring: Recurrence[];
  systems: string[] | null;
  alerts: string[];
  rollup: { people: number; assets: number; open: number; alerts: number };
}

const LANG: Record<string, string> = {
  en: 'English',
  hi: 'Hindi',
  ta: 'Tamil',
  'hi-en': 'Hinglish',
  'ta-en': 'Tanglish',
};

const KIND_ICON: Record<string, string> = {
  organisation: 'solar:buildings-2-linear',
  division: 'solar:layers-linear',
  department: 'solar:layers-linear',
  team: 'solar:users-group-rounded-linear',
  line: 'solar:cpu-bolt-linear',
  office: 'solar:buildings-linear',
  region: 'solar:map-point-linear',
  crew: 'solar:delivery-linear',
  depot: 'solar:box-linear',
};

export function OrgTree({ units, personId, onAsk }: { units?: OrgUnit[] | null; personId?: string; onAsk?: (q: string) => void }) {
  const list = units ?? [];
  const byId = useMemo(() => new Map(list.map((u) => [u.id, u])), [list]);
  const kids = useMemo(() => {
    const m = new Map<string, OrgUnit[]>();
    for (const u of list) m.set(u.parent ?? '', [...(m.get(u.parent ?? '') ?? []), u]);
    return m;
  }, [list]);
  const homeOf = useMemo(() => {
    const m = new Map<string, string>();
    for (const u of list) for (const p of u.people) if (!m.has(p.id)) m.set(p.id, u.id);
    return m;
  }, [list]);
  const roots = kids.get('') ?? [];
  const [picked, setPicked] = useState('');
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const selected = byId.get(picked) ?? roots[0];

  if (!units)
    return (
      <div className="grid flex-1 place-items-center">
        <Spinner label="Loading organisation" />
      </div>
    );
  if (list.length === 0) return <p className="p-6 text-[13px] text-fg-muted">Pick an organisation type first.</p>;

  const pathTo = (id?: string) => {
    const out: OrgUnit[] = [];
    let cur = id ? byId.get(id) : undefined;
    while (cur) {
      out.unshift(cur);
      cur = cur.parent ? byId.get(cur.parent) : undefined;
    }
    return out;
  };
  const youPath = new Set(pathTo(personId ? homeOf.get(personId) : undefined).map((u) => u.id));

  const row = (u: OrgUnit, depth: number): ReactNode => {
    const children = kids.get(u.id) ?? [];
    const open = !closed.has(u.id);
    return (
      <li key={u.id}>
        <div
          className={cx(
            'group flex items-center gap-1.5 rounded-lg py-1.5 pr-2 text-[13px] transition-colors',
            selected?.id === u.id ? 'bg-brand-500/10 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
          )}
          style={{ paddingLeft: 6 + depth * 16 }}
        >
          <button
            type="button"
            aria-label={open ? `Collapse ${u.name}` : `Expand ${u.name}`}
            disabled={children.length === 0}
            onClick={() =>
              setClosed((s) => {
                const n = new Set(s);
                if (n.has(u.id)) n.delete(u.id);
                else n.add(u.id);
                return n;
              })
            }
            className="grid h-5 w-5 shrink-0 place-items-center rounded text-fg-subtle disabled:opacity-0"
          >
            <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={13} aria-hidden />
          </button>
          <button type="button" onClick={() => setPicked(u.id)} className="flex min-w-0 flex-1 items-center gap-2 text-left" data-testid={`org-row-${u.id}`}>
            <span className="grid h-6 w-6 shrink-0 place-items-center rounded-md bg-bg-muted text-fg-muted">
              <UIcon name={KIND_ICON[u.kind] ?? 'solar:folder-linear'} size={14} aria-hidden />
            </span>
            <span className="min-w-0 flex-1 truncate font-medium">{u.name}</span>
            {youPath.has(u.id) && <span className="rounded-full bg-sky-500/15 px-1.5 text-[10.5px] font-semibold text-sky-600 dark:text-sky-300">you</span>}
            {u.rollup.alerts > 0 && <span className="rounded-full bg-danger/15 px-1.5 text-[10.5px] font-semibold text-danger">{u.rollup.alerts}</span>}
            <span className="hidden text-[11px] text-fg-subtle sm:inline">{u.rollup.people}</span>
            <UIcon name="solar:user-linear" size={11} className="hidden text-fg-subtle sm:inline" aria-hidden />
          </button>
        </div>
        {open && children.length > 0 && <ul>{children.map((c) => row(c, depth + 1))}</ul>}
      </li>
    );
  };

  const path = pathTo(selected?.id);
  const sub = selected ? (kids.get(selected.id) ?? []) : [];
  return (
    <div className="flex min-h-0 flex-1 flex-col lg:flex-row" data-testid="org-tree">
      <aside className="max-h-[45%] shrink-0 overflow-y-auto border-b border-border/60 p-2 lg:max-h-none lg:w-80 lg:border-b-0 lg:border-r">
        <p className="px-2 pb-1 pt-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Organisation</p>
        <ul>{roots.map((r) => row(r, 0))}</ul>
        <p className="mt-3 px-2 text-[11px] leading-relaxed text-fg-subtle">
          Red numbers are alerts inside that unit: faulty machines or services, low stock, repeat problems. “you” marks where the selected speaker sits.
        </p>
      </aside>
      {selected && (
        <section className="min-h-0 flex-1 overflow-y-auto p-4 lg:p-6" data-testid="org-detail">
          <nav className="mb-1 flex flex-wrap items-center gap-1 text-[12px] text-fg-subtle">
            {path.map((u, i) => (
              <span key={u.id} className="flex items-center gap-1">
                {i > 0 && <UIcon name="solar:alt-arrow-right-linear" size={11} aria-hidden />}
                <button type="button" className={cx('hover:text-fg', u.id === selected.id && 'text-fg')} onClick={() => setPicked(u.id)}>
                  {u.name}
                </button>
              </span>
            ))}
          </nav>
          <div className="flex flex-wrap items-start gap-3">
            <div className="min-w-0 flex-1">
              <h2 className="text-[20px] font-semibold tracking-tight">{selected.name}</h2>
              <p className="text-[12.5px] capitalize text-fg-muted">
                {selected.kind}
                {selected.lead && <span className="normal-case"> · led by {selected.lead.name}</span>}
              </p>
              {selected.about && <p className="mt-1 text-[13px] text-fg-muted">{selected.about}</p>}
            </div>
            {onAsk && (
              <button
                type="button"
                onClick={() => onAsk(`What's going on in ${selected.name}? Anything I should act on?`)}
                className="flex items-center gap-1.5 rounded-lg border border-brand-500/40 px-3 py-1.5 text-[12.5px] font-medium text-brand-600 hover:bg-brand-500/10 dark:text-brand-300"
              >
                <UIcon name="solar:microphone-3-linear" size={14} aria-hidden />
                Ask about this
              </button>
            )}
          </div>

          <div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-4">
            <Tile n={selected.rollup.people} label="people" />
            <Tile n={selected.rollup.assets} label="machines / services" />
            <Tile n={selected.rollup.open} label="open work" />
            <Tile n={selected.rollup.alerts} label="alerts" bad={selected.rollup.alerts > 0} />
          </div>

          {selected.alerts.length > 0 && (
            <Block title="Needs attention here">
              <ul className="space-y-1">
                {selected.alerts.map((a) => (
                  <li key={a} className="flex items-start gap-2 rounded-lg bg-danger/10 px-3 py-1.5 text-[12.5px] text-danger">
                    <UIcon name="solar:danger-triangle-linear" size={14} className="mt-0.5 shrink-0" aria-hidden />
                    {a}
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {sub.length > 0 && (
            <Block title="Inside this unit">
              <div className="grid gap-2 sm:grid-cols-2">
                {sub.map((u) => (
                  <button
                    key={u.id}
                    type="button"
                    onClick={() => setPicked(u.id)}
                    className="flex items-center gap-2.5 rounded-xl border border-border/60 bg-bg-subtle/60 p-3 text-left hover:border-brand-500/40"
                  >
                    <span className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-bg-muted text-fg-muted">
                      <UIcon name={KIND_ICON[u.kind] ?? 'solar:folder-linear'} size={16} aria-hidden />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[13px] font-medium">{u.name}</span>
                      <span className="block text-[11.5px] text-fg-subtle">
                        {u.rollup.people} people · {u.rollup.assets} machines · {u.rollup.open} open
                      </span>
                    </span>
                    {u.rollup.alerts > 0 && <span className="rounded-full bg-danger/15 px-2 text-[11px] font-semibold text-danger">{u.rollup.alerts}</span>}
                  </button>
                ))}
              </div>
            </Block>
          )}

          {selected.people.length > 0 && (
            <Block title="People">
              <div className="grid gap-2 sm:grid-cols-2">
                {selected.people.map((p) => (
                  <div key={p.id} className={cx('rounded-xl border bg-bg-subtle/60 p-3', p.id === personId ? 'border-sky-500/50' : 'border-border/60')}>
                    <p className="text-[13px] font-semibold">
                      {p.name}
                      {p.id === personId && <span className="ml-1.5 text-[11px] font-medium text-sky-600 dark:text-sky-300">speaking</span>}
                    </p>
                    <p className="text-[12px] text-fg-muted">{p.role}</p>
                    <div className="mt-1.5 flex flex-wrap gap-1 text-[11px]">
                      <span className="rounded-full bg-bg px-2 py-0.5 text-fg-muted">{LANG[p.lang] ?? p.lang}</span>
                      <span className="rounded-full bg-bg px-2 py-0.5 text-fg-muted">{p.turns} questions</span>
                    </div>
                    <p className="mt-1.5 text-[11.5px] text-fg-subtle">
                      Knows: {p.focus}
                      {(p.topics ?? []).length > 0 && (
                        <>
                          {' '}
                          · asks about{' '}
                          {(p.topics ?? [])
                            .slice(0, 3)
                            .map((t) => t.key)
                            .join(', ')}
                        </>
                      )}
                    </p>
                  </div>
                ))}
              </div>
            </Block>
          )}

          {selected.assets.length > 0 && (
            <Block title="Machines / services">
              <ul className="space-y-1.5">
                {selected.assets.map((a) => (
                  <li key={a.id} className="flex items-start gap-2 text-[12.5px]">
                    <Tag tone={a.status === 'degraded' || a.status === 'down' ? 'bad' : 'good'}>{a.status}</Tag>
                    <span className="min-w-0">
                      <span className="font-medium">{a.name}</span>{' '}
                      <span className="text-fg-subtle">
                        · {a.location}
                        {a.notes ? ` · ${a.notes}` : ''}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {selected.recurring.length > 0 && (
            <Block title="Repeat problems">
              <ul className="space-y-1.5">
                {selected.recurring.map((r) => (
                  <li key={r.key} className="flex items-start gap-2 text-[12.5px]">
                    <UIcon name="solar:repeat-linear" size={14} className="mt-0.5 shrink-0 text-warning" aria-hidden />
                    <span>
                      {r.note} <span className="text-fg-subtle">({(r.ids ?? []).join(', ')})</span>
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {(selected.open.length > 0 || selected.history.length > 0) && (
            <Block title="Work">
              <ul className="space-y-1.5">
                {[...selected.open, ...selected.history].map((r) => (
                  <li key={r.id} className="flex items-start gap-2 text-[12.5px]">
                    <Tag tone={selected.open.includes(r) ? 'warn' : 'muted'}>{r.status}</Tag>
                    <span className="min-w-0">
                      <span className="font-mono text-[11.5px] text-fg-subtle">{r.id}</span> <span className="font-medium">{r.title}</span>{' '}
                      <span className="text-fg-subtle">
                        · {r.priority} · {r.createdAt.slice(0, 10)}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {selected.stock.length > 0 && (
            <Block title="Stock / flags">
              <ul className="space-y-1">
                {selected.stock.map((i) => (
                  <li key={i.sku} className="flex items-center gap-2 text-[12.5px]">
                    <span className={cx('w-16 shrink-0 text-right font-semibold tabular-nums', i.reorderAt > 0 && i.qty <= i.reorderAt && 'text-danger')}>
                      {i.qty} {i.unit}
                    </span>
                    <span className="min-w-0 truncate">
                      {i.name} <span className="text-fg-subtle">· {i.location}</span>
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {selected.customers.length > 0 && (
            <Block title="Customers">
              <ul className="space-y-1.5">
                {selected.customers.map((c) => (
                  <li key={c.id} className="text-[12.5px]">
                    <span className="font-medium">{c.name}</span>{' '}
                    <span className="text-fg-subtle">
                      · {c.product}
                      {c.notes ? ` · ${c.notes}` : ''}
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {selected.docs.length > 0 && (
            <Block title="Knowledge owned here">
              <ul className="space-y-1.5">
                {selected.docs.map((d) => (
                  <li key={d.id} className="flex items-start gap-2 text-[12.5px]">
                    <UIcon name="solar:document-text-linear" size={14} className="mt-0.5 shrink-0 text-fg-subtle" aria-hidden />
                    <span className="min-w-0">
                      <span className="font-medium">{d.title}</span>{' '}
                      <span className="text-fg-subtle">
                        · {d.kind} · {LANG[d.lang] ?? d.lang} · {d.source}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {(selected.systems ?? []).length > 0 && (
            <Block title="Connected systems">
              <div className="flex flex-wrap gap-1.5">
                {(selected.systems ?? []).map((s) => (
                  <span key={s} className="flex items-center gap-1 rounded-full border border-border/70 px-2.5 py-0.5 text-[12px] text-fg-muted">
                    <UIcon name="solar:plug-circle-linear" size={13} aria-hidden />
                    {s}
                  </span>
                ))}
              </div>
            </Block>
          )}
        </section>
      )}
    </div>
  );
}

function Tile({ n, label, bad }: { n: number; label: string; bad?: boolean }) {
  return (
    <div className={cx('rounded-xl border p-3', bad ? 'border-danger/30 bg-danger/5' : 'border-border/60 bg-bg-subtle/60')}>
      <p className={cx('text-[22px] font-semibold tabular-nums leading-none', bad && 'text-danger')}>{n}</p>
      <p className="mt-1 text-[11.5px] text-fg-muted">{label}</p>
    </div>
  );
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="mt-5">
      <h3 className="mb-2 text-[11.5px] font-semibold uppercase tracking-wide text-fg-subtle">{title}</h3>
      {children}
    </section>
  );
}

function Tag({ tone, children }: { tone: 'good' | 'bad' | 'warn' | 'muted'; children: ReactNode }) {
  const cls = {
    good: 'bg-success/15 text-success',
    bad: 'bg-danger/15 text-danger',
    warn: 'bg-warning/15 text-warning',
    muted: 'bg-bg-muted text-fg-muted',
  }[tone];
  return <span className={cx('shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium', cls)}>{children}</span>;
}

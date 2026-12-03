import { useMemo, useState } from 'react';
import { Spinner, UIcon, cx } from '@equal-work/ui';

interface Stat {
  key: string;
  count: number;
}
interface Contact {
  id: string;
  name: string;
  sent: number;
  received: number;
  topics: string[] | null;
  calls?: string;
  lang?: string;
}
interface Msg {
  id: string;
  from: string;
  to: string;
  text: string;
  lang: string;
  createdAt: string;
}
export interface CommProfile {
  id: string;
  name: string;
  role: string;
  messages: number;
  channels: Stat[] | null;
  langs: Stat[] | null;
  avgWords: number;
  length: string;
  questionsPct: number;
  instructsPct: number;
  urgentPct: number;
  hours: number[];
  shift: string;
  replyMins: number;
  contacts: Contact[] | null;
  topics: Stat[] | null;
  summary: string;
  replyAdvice: string;
  recent: Msg[] | null;
}
export interface Comms {
  profiles: CommProfile[] | null;
  edges: { a: string; b: string; count: number; topics: string[] | null }[] | null;
  experts: { topic: string; people: Stat[] | null }[] | null;
  sources: Record<string, number> | null;
}

const LANG: Record<string, string> = {
  en: 'English',
  hi: 'Hindi',
  ta: 'Tamil',
  'hi-en': 'Hinglish',
  'ta-en': 'Tanglish',
};
const LANG_COLOR: Record<string, string> = {
  en: '#64748b',
  hi: '#f59e0b',
  ta: '#ec4899',
  'hi-en': '#0ea5e9',
  'ta-en': '#8b5cf6',
};

export function CommsView({ data, personId, onSend }: { data?: Comms; personId?: string; onSend: (from: string, to: string, text: string) => Promise<void> }) {
  const profiles = data?.profiles ?? [];
  const [picked, setPicked] = useState('');
  const sel = profiles.find((p) => p.id === (picked || personId)) ?? profiles[0];
  const name = useMemo(() => new Map(profiles.map((p) => [p.id, p.name])), [profiles]);
  if (!data)
    return (
      <div className="grid flex-1 place-items-center">
        <Spinner label="Learning how people communicate" />
      </div>
    );
  if (profiles.length === 0) return <p className="p-6 text-[13px] text-fg-muted">Pick an organisation type first.</p>;
  const total = Object.values(data.sources ?? {}).reduce((a, b) => a + b, 0);

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-4 lg:p-6" data-testid="comms-view">
      <div className="flex flex-wrap items-end gap-3">
        <div className="min-w-0 flex-1">
          <h2 className="text-[20px] font-semibold tracking-tight">People &amp; communication</h2>
          <p className="text-[12.5px] text-fg-muted">
            Learned from {total} messages and questions: how each person talks, to whom, and about what. Switchboard uses this to answer in their style and to know who to ask.
          </p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {Object.entries(data.sources ?? {}).map(([k, v]) => (
            <span key={k} className="rounded-full border border-border/70 px-2.5 py-0.5 text-[11.5px] text-fg-muted">
              {k}: {v}
            </span>
          ))}
        </div>
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-[minmax(0,26rem)_1fr]">
        <section className="rounded-2xl border border-border/60 bg-bg-subtle/40 p-3">
          <h3 className="mb-1 text-[11.5px] font-semibold uppercase tracking-wide text-fg-subtle">Who talks to whom</h3>
          <Network profiles={profiles} edges={data.edges ?? []} selected={sel?.id} onPick={setPicked} />
          <p className="text-[11px] text-fg-subtle">Thicker line, more messages. Click a person.</p>
        </section>
        {sel && <Profile p={sel} name={name} speaking={sel.id === personId} people={profiles} onSend={onSend} />}
      </div>

      <section className="mt-5">
        <h3 className="mb-2 text-[11.5px] font-semibold uppercase tracking-wide text-fg-subtle">Go-to people, learned from who answers what</h3>
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {(data.experts ?? []).slice(0, 9).map((e) => (
            <div key={e.topic} className="rounded-xl border border-border/60 bg-bg-subtle/60 px-3 py-2">
              <p className="text-[12.5px] font-semibold">{e.topic}</p>
              <p className="text-[12px] text-fg-muted">
                {(e.people ?? []).map((p, i) => (
                  <span key={p.key}>
                    {i > 0 && ' · '}
                    <span className={i === 0 ? 'font-medium text-fg' : ''}>{name.get(p.key) ?? p.key}</span>
                  </span>
                ))}
              </p>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

function Network({ profiles, edges, selected, onPick }: { profiles: CommProfile[]; edges: { a: string; b: string; count: number }[]; selected?: string; onPick: (id: string) => void }) {
  const W = 400;
  const H = 300;
  const pos = new Map(
    profiles.map((p, i) => {
      const a = (i / profiles.length) * Math.PI * 2 - Math.PI / 2;
      return [p.id, { x: W / 2 + Math.cos(a) * 110, y: H / 2 + Math.sin(a) * 100 }];
    }),
  );
  const maxC = Math.max(1, ...edges.map((e) => e.count));
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="w-full" role="img" aria-label="Who talks to whom">
      {edges.map((e) => {
        const a = pos.get(e.a);
        const b = pos.get(e.b);
        if (!a || !b) return null;
        const on = selected === e.a || selected === e.b;
        return (
          <g key={e.a + e.b}>
            <line
              x1={a.x}
              y1={a.y}
              x2={b.x}
              y2={b.y}
              stroke={on ? 'rgb(var(--c-brand-500))' : 'rgb(var(--c-fg-subtle))'}
              strokeOpacity={on ? 0.8 : 0.35}
              strokeWidth={1.5 + (e.count / maxC) * 5}
              strokeLinecap="round"
            />
            <text x={(a.x + b.x) / 2} y={(a.y + b.y) / 2 - 4} textAnchor="middle" fontSize="10" fill="rgb(var(--c-fg-muted))">
              {e.count}
            </text>
          </g>
        );
      })}
      {profiles.map((p) => {
        const c = pos.get(p.id)!;
        const lang = p.langs?.[0]?.key ?? 'en';
        const on = selected === p.id;
        return (
          <g key={p.id} onClick={() => onPick(p.id)} className="cursor-pointer">
            <circle cx={c.x} cy={c.y} r={on ? 24 : 20} fill={LANG_COLOR[lang] ?? '#64748b'} fillOpacity={0.18} stroke={LANG_COLOR[lang] ?? '#64748b'} strokeWidth={on ? 3 : 1.5} />
            <text x={c.x} y={c.y + 4} textAnchor="middle" fontSize="12" fontWeight="600" fill="rgb(var(--c-fg))">
              {p.name
                .split(' ')
                .map((w) => w[0])
                .join('')
                .slice(0, 2)}
            </text>
            <text x={c.x} y={c.y + 38} textAnchor="middle" fontSize="11" fill="rgb(var(--c-fg-muted))">
              {p.name.split(' ')[0]}
            </text>
          </g>
        );
      })}
    </svg>
  );
}

function Profile({
  p,
  name,
  speaking,
  people,
  onSend,
}: {
  p: CommProfile;
  name: Map<string, string>;
  speaking: boolean;
  people: CommProfile[];
  onSend: (from: string, to: string, text: string) => Promise<void>;
}) {
  const maxH = Math.max(1, ...p.hours);
  const [to, setTo] = useState('');
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  return (
    <section className="rounded-2xl border border-border/60 bg-bg-subtle/40 p-4" data-testid="comms-profile">
      <div className="flex flex-wrap items-baseline gap-2">
        <h3 className="text-[16px] font-semibold">{p.name}</h3>
        <span className="text-[12px] text-fg-muted">{p.role}</span>
        {speaking && <span className="rounded-full bg-sky-500/15 px-2 text-[11px] font-medium text-sky-600 dark:text-sky-300">speaking now</span>}
      </div>
      <p className="mt-2 text-[13px] leading-relaxed">{p.summary}</p>
      {p.replyAdvice && (
        <p className="mt-1.5 flex items-center gap-1.5 text-[12px] text-brand-600 dark:text-brand-300">
          <UIcon name="solar:magic-stick-3-linear" size={14} aria-hidden />
          Switchboard will: {p.replyAdvice}
        </p>
      )}

      <div className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
        <Num n={p.messages} label="messages and questions" />
        <Num n={p.avgWords} label="words per message" />
        <Num n={p.questionsPct} label="% questions" />
        <Num n={p.instructsPct} label="% instructions" />
      </div>

      {(p.langs ?? []).length > 0 && (
        <div className="mt-3">
          <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-fg-subtle">Languages</p>
          <div className="flex h-2.5 overflow-hidden rounded-full bg-bg-muted">
            {(p.langs ?? []).map((l) => (
              <span
                key={l.key}
                style={{
                  width: `${(l.count / p.messages) * 100}%`,
                  background: LANG_COLOR[l.key] ?? '#64748b',
                }}
                title={`${LANG[l.key] ?? l.key} ${l.count}`}
              />
            ))}
          </div>
          <p className="mt-1 text-[11.5px] text-fg-muted">{(p.langs ?? []).map((l) => `${LANG[l.key] ?? l.key} ${Math.round((l.count / p.messages) * 100)}%`).join(' · ')}</p>
        </div>
      )}

      <div className="mt-3">
        <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-fg-subtle">Active hours (IST){p.shift && ` · ${p.shift} shift`}</p>
        <div className="flex h-10 items-end gap-[2px]">
          {p.hours.map((h, i) => (
            <span key={i} className={cx('flex-1 rounded-sm', h ? 'bg-brand-500/70' : 'bg-bg-muted')} style={{ height: `${Math.max(8, (h / maxH) * 100)}%` }} title={`${i}:00 · ${h}`} />
          ))}
        </div>
        <div className="flex justify-between text-[10px] text-fg-subtle">
          <span>0</span>
          <span>6</span>
          <span>12</span>
          <span>18</span>
          <span>23</span>
        </div>
      </div>

      {(p.contacts ?? []).length > 0 && (
        <div className="mt-3">
          <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-fg-subtle">How they talk to each person</p>
          <ul className="space-y-1">
            {(p.contacts ?? []).map((c) => (
              <li key={c.id} className="flex flex-wrap items-baseline gap-x-2 text-[12.5px]">
                <span className="font-medium">{c.name || c.id}</span>
                <span className="text-fg-subtle">
                  sent {c.sent} · got {c.received}
                  {c.lang && ` · writes ${LANG[c.lang] ?? c.lang}`}
                  {c.calls && ` · calls them “${c.calls}”`}
                  {(c.topics ?? []).length > 0 && ` · about ${(c.topics ?? []).slice(0, 3).join(', ')}`}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {(p.recent ?? []).length > 0 && (
        <div className="mt-3">
          <p className="mb-1 text-[11px] font-semibold uppercase tracking-wide text-fg-subtle">Recent messages</p>
          <ul className="space-y-1">
            {(p.recent ?? []).map((m) => (
              <li key={m.id} className="text-[12px]">
                <span className="text-fg-subtle">
                  {name.get(m.from) ?? m.from} → {m.to ? (name.get(m.to) ?? m.to) : 'team'}:
                </span>{' '}
                {m.text}
              </li>
            ))}
          </ul>
        </div>
      )}

      <form
        className="mt-3 flex flex-wrap items-center gap-1.5"
        onSubmit={async (e) => {
          e.preventDefault();
          if (!text.trim()) return;
          setBusy(true);
          try {
            await onSend(p.id, to, text.trim());
            setText('');
          } finally {
            setBusy(false);
          }
        }}
      >
        <span className="text-[12px] text-fg-muted">Message as {p.name.split(' ')[0]} to</span>
        <select value={to} onChange={(e) => setTo(e.target.value)} aria-label="To" className="h-7 rounded-md border border-border bg-bg-subtle/60 px-1.5 text-[12px]">
          <option value="">team</option>
          {people
            .filter((x) => x.id !== p.id)
            .map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
        </select>
        <input
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Type in any language; it learns from it"
          aria-label="Message"
          className="h-7 min-w-0 flex-1 rounded-md border border-border bg-bg-subtle/60 px-2 text-[12px]"
        />
        <button type="submit" disabled={busy || !text.trim()} className="h-7 rounded-md bg-brand-500 px-3 text-[12px] font-medium text-white disabled:opacity-50">
          Send
        </button>
      </form>
    </section>
  );
}

function Num({ n, label }: { n: number; label: string }) {
  return (
    <div className="rounded-xl border border-border/60 bg-bg px-3 py-2">
      <p className="text-[18px] font-semibold tabular-nums leading-none">{n}</p>
      <p className="mt-1 text-[11px] text-fg-muted">{label}</p>
    </div>
  );
}

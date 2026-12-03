import { useEffect, useMemo, useRef, useState } from 'react';
import { Spinner, UIcon, cx } from '@equal-work/ui';

export interface GraphNode {
  id: string;
  type: 'person' | 'asset' | 'item' | 'topic' | 'doc' | 'record' | 'customer' | 'message' | 'action';
  label: string;
  sub?: string;
  status?: string;
  recurring?: number;
  lang?: string;
}

export interface GraphEdge {
  source: string;
  target: string;
  kind: string;
  weight?: number;
}

const TYPE_META: Record<GraphNode['type'], { label: string; color: string; ring: number; r: number }> = {
  asset: {
    label: 'Services / machines',
    color: 'rgb(var(--c-brand-500))',
    ring: 0,
    r: 11,
  },
  item: {
    label: 'Parts / flags',
    color: 'rgb(var(--c-accent))',
    ring: 150,
    r: 7,
  },
  topic: { label: 'Topics', color: 'rgb(var(--c-warning))', ring: 150, r: 7 },
  action: { label: 'Actions', color: 'rgb(var(--c-success))', ring: 210, r: 8 },
  record: {
    label: 'Tickets / incidents',
    color: 'rgb(var(--c-fg-muted))',
    ring: 270,
    r: 6.5,
  },
  doc: { label: 'Documents', color: '#6d5dfc', ring: 290, r: 7.5 },
  customer: { label: 'Customers', color: '#e0659b', ring: 330, r: 8 },
  person: { label: 'People', color: '#0ea5e9', ring: 360, r: 9.5 },
  message: {
    label: 'Mail / meetings',
    color: 'rgb(var(--c-fg-subtle))',
    ring: 400,
    r: 5.5,
  },
};

const EDGE_STYLE: Record<string, { dash?: string; color?: string }> = {
  supersedes: { dash: '5 4', color: 'rgb(var(--c-warning))' },
  'based on': { color: 'rgb(var(--c-success))' },
  created: { color: 'rgb(var(--c-success))' },
  changed: { color: 'rgb(var(--c-success))' },
  'lists expert': { dash: '2 3' },
};

interface P {
  x: number;
  y: number;
  vx: number;
  vy: number;
}

// A plain spring-and-repulsion layout: ~100 nodes settle in a few hundred steps, so no layout library is needed.
function layout(nodes: GraphNode[], edges: GraphEdge[]): Record<string, P> {
  const pos: Record<string, P> = {};
  const byType: Record<string, GraphNode[]> = {};
  nodes.forEach((n) => (byType[n.type] ??= []).push(n));
  Object.entries(byType).forEach(([type, list]) => {
    const ring = TYPE_META[type as GraphNode['type']].ring;
    list.forEach((n, i) => {
      const a = (i / list.length) * Math.PI * 2 + ring / 97;
      const r = ring + (i % 3) * 18 + 20;
      pos[n.id] = { x: Math.cos(a) * r, y: Math.sin(a) * r, vx: 0, vy: 0 };
    });
  });
  const ids = nodes.map((n) => n.id);
  const links = edges.filter((e) => pos[e.source] && pos[e.target]);
  for (let step = 0; step < 320; step++) {
    const cool = 1 - step / 320;
    for (let i = 0; i < ids.length; i++) {
      const a = pos[ids[i]];
      for (let j = i + 1; j < ids.length; j++) {
        const b = pos[ids[j]];
        let dx = a.x - b.x;
        let dy = a.y - b.y;
        let d2 = dx * dx + dy * dy;
        if (d2 < 1) {
          dx = Math.random() - 0.5;
          dy = Math.random() - 0.5;
          d2 = 1;
        }
        const f = 2600 / d2;
        const d = Math.sqrt(d2);
        a.vx += (dx / d) * f;
        a.vy += (dy / d) * f;
        b.vx -= (dx / d) * f;
        b.vy -= (dy / d) * f;
      }
    }
    for (const e of links) {
      const a = pos[e.source];
      const b = pos[e.target];
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const d = Math.max(1, Math.sqrt(dx * dx + dy * dy));
      const f = (d - 115) * 0.02;
      a.vx += (dx / d) * f;
      a.vy += (dy / d) * f;
      b.vx -= (dx / d) * f;
      b.vy -= (dy / d) * f;
    }
    for (const id of ids) {
      const p = pos[id];
      p.vx -= p.x * 0.003;
      p.vy -= p.y * 0.003;
      p.x += Math.max(-12, Math.min(12, p.vx)) * cool;
      p.y += Math.max(-12, Math.min(12, p.vy)) * cool;
      p.vx *= 0.55;
      p.vy *= 0.55;
    }
  }
  return pos;
}

export function ContextMap({
  graph,
  highlight,
  people,
  personId,
}: {
  graph?: { nodes: GraphNode[] | null; edges: GraphEdge[] | null };
  highlight: string[];
  people: { id: string; name: string }[];
  personId?: string;
}) {
  const nodes = useMemo(() => graph?.nodes ?? [], [graph]);
  const edges = useMemo(() => graph?.edges ?? [], [graph]);
  const pos = useMemo(() => layout(nodes, edges), [nodes, edges]);
  const [hidden, setHidden] = useState<Set<string>>(() => new Set(['message']));
  const [selected, setSelected] = useState<string | null>(null);
  const [hover, setHover] = useState<string | null>(null);
  const [focus, setFocus] = useState<'answer' | 'person' | 'all'>(highlight.length ? 'answer' : 'person');
  const [view, setView] = useState({ x: 0, y: 0, k: 1 });
  const drag = useRef<{ x: number; y: number; vx: number; vy: number } | null>(null);
  const svg = useRef<SVGSVGElement>(null);

  useEffect(() => {
    if (highlight.length) setFocus('answer');
  }, [highlight.join(',')]); // eslint-disable-line react-hooks/exhaustive-deps

  const byId = useMemo(() => Object.fromEntries(nodes.map((n) => [n.id, n])), [nodes]);
  const visible = useMemo(() => new Set(nodes.filter((n) => !hidden.has(n.type)).map((n) => n.id)), [nodes, hidden]);
  const adj = useMemo(() => {
    const m: Record<string, Set<string>> = {};
    edges.forEach((e) => {
      (m[e.source] ??= new Set()).add(e.target);
      (m[e.target] ??= new Set()).add(e.source);
    });
    return m;
  }, [edges]);

  const lit = useMemo(() => {
    const seeds =
      selected || hover
        ? [selected ?? hover!]
        : focus === 'answer'
          ? highlight.filter((id) => byId[id])
          : focus === 'person' && personId
            ? [`person:${personId}`]
            : [];
    if (!seeds.length) return null;
    const s = new Set<string>(seeds);
    seeds.forEach((id) => adj[id]?.forEach((n) => s.add(n)));
    if (focus === 'person' && !selected && !hover) [...s].forEach((id) => byId[id]?.type === 'asset' && adj[id]?.forEach((n) => s.add(n)));
    return s;
  }, [selected, hover, focus, highlight, personId, adj, byId]);

  const bounds = useMemo(() => {
    const ps = Object.values(pos);
    if (!ps.length) return { x: -300, y: -300, w: 600, h: 600 };
    const xs = ps.map((p) => p.x);
    const ys = ps.map((p) => p.y);
    const pad = 60;
    return {
      x: Math.min(...xs) - pad,
      y: Math.min(...ys) - pad,
      w: Math.max(...xs) - Math.min(...xs) + pad * 2,
      h: Math.max(...ys) - Math.min(...ys) + pad * 2,
    };
  }, [pos]);

  if (!graph) return <Spinner label="Building the context map" />;
  const counts = nodes.reduce<Record<string, number>>((m, n) => ((m[n.type] = (m[n.type] ?? 0) + 1), m), {});
  const sel = selected ? byId[selected] : null;
  const vb = `${bounds.x + view.x} ${bounds.y + view.y} ${bounds.w / view.k} ${bounds.h / view.k}`;
  const showLabel = (n: GraphNode) => n.type === 'asset' || n.type === 'person' || (lit?.has(n.id) && n.type !== 'message') || n.id === hover;

  return (
    <div className="relative flex min-h-0 flex-1 flex-col" data-testid="context-map">
      <div className="flex flex-wrap items-center gap-1.5 border-b border-border/60 px-4 py-2">
        <div className="mr-2 flex rounded-lg border border-border/70 p-0.5 text-[12px]">
          {(
            [
              ['answer', 'Last answer'],
              ['person', 'Speaker'],
              ['all', 'Everything'],
            ] as const
          ).map(([k, label]) => (
            <button
              key={k}
              type="button"
              onClick={() => (setFocus(k), setSelected(null))}
              disabled={k === 'answer' && !highlight.length}
              className={cx('rounded-md px-2 py-0.5 disabled:opacity-40', focus === k ? 'bg-brand-500 text-white' : 'text-fg-muted hover:text-fg')}
            >
              {label}
            </button>
          ))}
        </div>
        {(Object.keys(TYPE_META) as GraphNode['type'][])
          .filter((t) => counts[t])
          .map((t) => (
            <button
              key={t}
              type="button"
              aria-pressed={!hidden.has(t)}
              onClick={() =>
                setHidden((h) => {
                  const n = new Set(h);
                  if (n.has(t)) n.delete(t);
                  else n.add(t);
                  return n;
                })
              }
              className={cx('flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px]', hidden.has(t) ? 'border-border/50 text-fg-subtle opacity-60' : 'border-border/80 text-fg-muted')}
            >
              <span className="h-2 w-2 rounded-full" style={{ background: TYPE_META[t].color }} />
              {TYPE_META[t].label} {counts[t]}
            </button>
          ))}
        <span className="ml-auto text-[11px] text-fg-subtle">
          {nodes.length} nodes · {edges.length} links · drag to pan, scroll to zoom
        </span>
      </div>

      <svg
        ref={svg}
        viewBox={vb}
        className="min-h-0 w-full flex-1 cursor-grab touch-none select-none active:cursor-grabbing"
        onWheel={(e) =>
          setView((v) => ({
            ...v,
            k: Math.max(0.5, Math.min(4, v.k * (e.deltaY < 0 ? 1.12 : 0.89))),
          }))
        }
        onPointerDown={(e) => {
          if ((e.target as Element).tagName === 'svg') {
            drag.current = {
              x: e.clientX,
              y: e.clientY,
              vx: view.x,
              vy: view.y,
            };
            setSelected(null);
          }
        }}
        onPointerMove={(e) => {
          if (!drag.current || !svg.current) return;
          const scale = bounds.w / view.k / svg.current.clientWidth;
          setView((v) => ({
            ...v,
            x: drag.current!.vx - (e.clientX - drag.current!.x) * scale,
            y: drag.current!.vy - (e.clientY - drag.current!.y) * scale,
          }));
        }}
        onPointerUp={() => (drag.current = null)}
        onPointerLeave={() => (drag.current = null)}
        role="img"
        aria-label="Context map of people, systems, sources, records and actions"
      >
        <defs>
          <marker id="cm-arrow" viewBox="0 0 10 10" refX="16" refY="5" markerWidth="5" markerHeight="5" orient="auto-start-reverse">
            <path d="M0,0 L10,5 L0,10 z" fill="rgb(var(--c-warning))" />
          </marker>
        </defs>
        {edges.map((e, i) => {
          const a = pos[e.source];
          const b = pos[e.target];
          if (!a || !b || !visible.has(e.source) || !visible.has(e.target)) return null;
          const on = !lit || (lit.has(e.source) && lit.has(e.target));
          const st = EDGE_STYLE[e.kind] ?? {};
          return (
            <line
              key={i}
              x1={a.x}
              y1={a.y}
              x2={b.x}
              y2={b.y}
              stroke={st.color ?? 'rgb(var(--c-border))'}
              strokeWidth={on && lit ? 1.6 : 1}
              strokeDasharray={st.dash}
              markerEnd={e.kind === 'supersedes' ? 'url(#cm-arrow)' : undefined}
              opacity={on ? (lit ? 0.95 : 0.55) : 0.08}
            />
          );
        })}
        {nodes.map((n) => {
          const p = pos[n.id];
          if (!p || !visible.has(n.id)) return null;
          const m = TYPE_META[n.type];
          const on = !lit || lit.has(n.id);
          const r = m.r + Math.min(6, (adj[n.id]?.size ?? 0) * 0.35);
          const bad = n.status === 'degraded' || n.status === 'down';
          return (
            <g
              key={n.id}
              transform={`translate(${p.x},${p.y})`}
              opacity={on ? 1 : 0.15}
              onPointerEnter={() => setHover(n.id)}
              onPointerLeave={() => setHover(null)}
              onClick={(ev) => (ev.stopPropagation(), setSelected(n.id === selected ? null : n.id))}
              className="cursor-pointer"
              data-node={n.id}
            >
              {(n.recurring ?? 0) >= 2 && <circle r={r + 6} fill="none" stroke="rgb(var(--c-warning))" strokeWidth={2} strokeDasharray="3 2" />}
              {highlight.includes(n.id) && <circle r={r + 4} fill="none" stroke="rgb(var(--c-success))" strokeWidth={2.5} />}
              <circle r={r} fill={bad ? 'rgb(var(--c-danger))' : m.color} stroke="rgb(var(--c-bg))" strokeWidth={1.5} />
              {n.lang && n.lang !== 'en' && n.type === 'doc' && (
                <text y={3} textAnchor="middle" fontSize={7} fontWeight={700} fill="white">
                  {n.lang === 'hi' ? 'हि' : n.lang === 'ta' ? 'த' : n.lang.slice(0, 2).toUpperCase()}
                </text>
              )}
              {showLabel(n) && (
                <text
                  y={-r - 5}
                  textAnchor="middle"
                  fontSize={n.type === 'asset' ? 11 : 9.5}
                  fontWeight={n.type === 'asset' ? 700 : 500}
                  className="fill-fg"
                  style={{
                    paintOrder: 'stroke',
                    stroke: 'rgb(var(--c-bg))',
                    strokeWidth: 3,
                  }}
                >
                  {n.label.length > 34 ? n.label.slice(0, 32) + '…' : n.label}
                </text>
              )}
            </g>
          );
        })}
      </svg>

      <div className="pointer-events-none absolute bottom-3 left-3 flex flex-col gap-1 rounded-lg border border-border/60 bg-bg/90 px-2.5 py-2 text-[10.5px] text-fg-muted backdrop-blur">
        <span className="flex items-center gap-1.5">
          <svg width="22" height="6" aria-hidden>
            <line x1="0" y1="3" x2="22" y2="3" stroke="rgb(var(--c-warning))" strokeDasharray="5 4" strokeWidth="1.5" />
          </svg>
          newer source supersedes older
        </span>
        <span className="flex items-center gap-1.5">
          <span className="h-3 w-3 rounded-full border-2 border-dashed border-warning" /> recurring problem
        </span>
        <span className="flex items-center gap-1.5">
          <span className="h-3 w-3 rounded-full border-2 border-success" /> used in the last answer
        </span>
        <span className="flex items-center gap-1.5">
          <span className="h-3 w-3 rounded-full bg-danger" /> degraded now
        </span>
      </div>

      {(sel || (focus === 'person' && personId && !selected)) && (
        <NodeDetail
          node={sel ?? byId[`person:${personId}`]}
          edges={edges}
          byId={byId}
          onPick={(id) => setSelected(id)}
          personName={people.find((p) => p.id === personId)?.name}
        />
      )}
    </div>
  );
}

function NodeDetail({
  node,
  edges,
  byId,
  onPick,
}: {
  node?: GraphNode;
  edges: GraphEdge[];
  byId: Record<string, GraphNode>;
  onPick: (id: string) => void;
  personName?: string;
}) {
  if (!node) return null;
  const groups: Record<string, { id: string; out: boolean }[]> = {};
  edges.forEach((e) => {
    if (e.source === node.id) (groups[e.kind] ??= []).push({ id: e.target, out: true });
    if (e.target === node.id) (groups[e.kind] ??= []).push({ id: e.source, out: false });
  });
  return (
    <div className="absolute right-3 top-14 max-h-[70%] w-72 overflow-y-auto rounded-xl border border-border/70 bg-bg/95 p-3 shadow-elevated backdrop-blur" data-testid="map-detail">
      <div className="flex items-center gap-2">
        <span className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: TYPE_META[node.type].color }} />
        <p className="min-w-0 text-[13px] font-semibold">{node.label}</p>
      </div>
      {node.sub && <p className="mt-0.5 text-[11.5px] text-fg-muted">{node.sub}</p>}
      <div className="mt-1 flex flex-wrap gap-1">
        {node.status && <span className="rounded bg-bg-muted px-1.5 py-px text-[10.5px] text-fg-muted">{node.status}</span>}
        {(node.recurring ?? 0) >= 2 && <span className="rounded bg-warning/15 px-1.5 py-px text-[10.5px] text-warning">recurring ×{node.recurring}</span>}
      </div>
      {Object.entries(groups).map(([kind, list]) => (
        <div key={kind} className="mt-2.5">
          <p className="text-[10.5px] font-semibold uppercase tracking-wide text-fg-subtle">
            {list[0].out ? kind : `← ${kind}`}
          </p>
          <ul className="mt-1 space-y-0.5">
            {list.slice(0, 8).map(({ id }) => (
              <li key={id}>
                <button type="button" onClick={() => onPick(id)} className="flex w-full items-center gap-1.5 rounded px-1 py-0.5 text-left text-[12px] hover:bg-bg-muted">
                  <span
                    className="h-1.5 w-1.5 shrink-0 rounded-full"
                    style={{
                      background: byId[id] ? TYPE_META[byId[id].type].color : 'gray',
                    }}
                  />
                  <span className="min-w-0 truncate">{byId[id]?.label ?? id}</span>
                </button>
              </li>
            ))}
          </ul>
        </div>
      ))}
      <p className="mt-2 flex items-center gap-1 text-[10.5px] text-fg-subtle">
        <UIcon name="solar:cursor-linear" size={11} aria-hidden /> Click any link to walk the map.
      </p>
    </div>
  );
}

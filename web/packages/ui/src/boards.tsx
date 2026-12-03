import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { cx } from './cx';
import { UIcon } from './icons';

export type MindMapTone = 'neutral' | 'brand' | 'danger' | 'warning' | 'success';

export interface MindMapNode {
  id: string;
  label: ReactNode;
  detail?: ReactNode;
  tone?: MindMapTone;
  badge?: number | string;
  dim?: boolean;
  icon?: ReactNode;
  children?: MindMapNode[];
}

type Offsets = Record<string, { x: number; y: number }>;

export interface MindMapProps {
  root: MindMapNode;
  label?: string;
  className?: string;
  selectedId?: string;
  onSelect?: (node: MindMapNode) => void;
  onPick?: (node: MindMapNode, range: boolean) => void;
  pickedIds?: Set<string>;
  canDrag?: (node: MindMapNode) => boolean;
  canDrop?: (dragged: MindMapNode, target: MindMapNode) => boolean;
  onMove?: (dragged: MindMapNode, target: MindMapNode) => void;
  canRename?: (node: MindMapNode) => boolean;
  onRename?: (node: MindMapNode, name: string) => void;
  startCollapsed?: (node: MindMapNode, depth: number) => boolean;
  offsets?: Offsets;
  onOffsets?: (offsets: Offsets) => void;
  fitKey?: string;
}

const COL = 260;
const ROW = 46;
const NODE_W = 220;

const toneDot: Record<MindMapTone, string> = {
  neutral: 'bg-fg-subtle',
  brand: 'bg-brand-500',
  danger: 'bg-danger',
  warning: 'bg-warning',
  success: 'bg-success',
};

interface Placed {
  node: MindMapNode;
  depth: number;
  x: number;
  y: number;
  parent?: string;
}

export function MindMap({
  root,
  label,
  className,
  selectedId,
  onSelect,
  onPick,
  pickedIds,
  canDrag,
  canDrop,
  onMove,
  canRename,
  onRename,
  startCollapsed,
  offsets = {},
  fitKey,
}: MindMapProps) {
  const [collapsed, setCollapsed] = useState<Set<string>>(() => {
    const s = new Set<string>();
    const walk = (n: MindMapNode, d: number) => {
      if (n.children?.length && startCollapsed?.(n, d)) s.add(n.id);
      n.children?.forEach((c) => walk(c, d + 1));
    };
    walk(root, 0);
    return s;
  });
  const [view, setView] = useState({ x: 24, y: 24, k: 1 });
  const [renaming, setRenaming] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<string | null>(null);
  const dragging = useRef<MindMapNode | null>(null);
  const foldTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const renameDone = useRef(false);
  useEffect(() => () => void (foldTimer.current && clearTimeout(foldTimer.current)), []);
  const startRename = (id: string) => {
    if (foldTimer.current) clearTimeout(foldTimer.current);
    foldTimer.current = null;
    renameDone.current = false;
    setRenaming(id);
  };
  const finishRename = (node: MindMapNode, name: string | null) => {
    if (renameDone.current) return;
    renameDone.current = true;
    setRenaming(null);
    const next = name?.trim();
    if (next && next !== node.label) onRename?.(node, next);
  };
  const pan = useRef<{ x: number; y: number; vx: number; vy: number } | null>(null);
  const box = useRef<HTMLDivElement>(null);

  const placed = useMemo(() => {
    const out: Placed[] = [];
    let row = 0;
    const walk = (n: MindMapNode, depth: number, parent?: string): number => {
      const kids = collapsed.has(n.id) ? [] : (n.children ?? []);
      let y: number;
      if (kids.length === 0) {
        y = row * ROW;
        row += 1;
      } else {
        const ys = kids.map((k) => walk(k, depth + 1, n.id));
        y = (ys[0] + ys[ys.length - 1]) / 2;
      }
      const off = offsets[n.id];
      out.push({ node: n, depth, x: depth * COL + (off?.x ?? 0), y: y + (off?.y ?? 0), parent });
      return y;
    };
    walk(root, 0);
    return out;
  }, [root, collapsed, offsets]);

  const byId = useMemo(() => new Map(placed.map((p) => [p.node.id, p])), [placed]);

  useEffect(() => {
    const el = box.current;
    if (!el || placed.length === 0) return;
    const maxX = Math.max(...placed.map((p) => p.x)) + NODE_W;
    const maxY = Math.max(...placed.map((p) => p.y)) + ROW;
    const k = Math.max(0.4, Math.min(1, (el.clientWidth - 48) / maxX, (el.clientHeight - 48) / maxY));
    setView({ x: 24, y: 24, k });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fitKey, root]);

  const toggle = (id: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <div
      ref={box}
      role="tree"
      aria-label={label}
      className={cx('relative overflow-hidden', className)}
      onWheel={(e) => {
        if (e.ctrlKey || e.metaKey) {
          e.preventDefault();
          setView((v) => ({ ...v, k: Math.max(0.3, Math.min(2, v.k * (e.deltaY > 0 ? 0.9 : 1.1))) }));
        } else {
          setView((v) => ({ ...v, x: v.x - e.deltaX, y: v.y - e.deltaY }));
        }
      }}
      onPointerDown={(e) => {
        if ((e.target as HTMLElement).closest('[data-node]')) return;
        pan.current = { x: e.clientX, y: e.clientY, vx: view.x, vy: view.y };
      }}
      onPointerMove={(e) => {
        const p = pan.current;
        if (p) setView((v) => ({ ...v, x: p.vx + e.clientX - p.x, y: p.vy + e.clientY - p.y }));
      }}
      onPointerUp={() => (pan.current = null)}
      onPointerLeave={() => (pan.current = null)}
    >
      <div className="absolute left-0 top-0 origin-top-left" style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})` }}>
        <svg className="pointer-events-none absolute left-0 top-0 overflow-visible" width={1} height={1} aria-hidden>
          {placed
            .filter((p) => p.parent)
            .map((p) => {
              const from = byId.get(p.parent!)!;
              const x1 = from.x + NODE_W;
              const y1 = from.y + ROW / 2 - 4;
              const x2 = p.x;
              const y2 = p.y + ROW / 2 - 4;
              const mx = (x1 + x2) / 2;
              return <path key={p.node.id} d={`M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`} fill="none" className="stroke-border" strokeWidth={1.5} />;
            })}
        </svg>
        {placed.map(({ node, x, y }) => {
          const hasKids = !!node.children?.length;
          const selected = node.id === selectedId;
          const picked = pickedIds?.has(node.id);
          const draggable = !!canDrag?.(node);
          return (
            <div
              key={node.id}
              data-node={node.id}
              data-testid="map-node"
              data-node-id={node.id}
              role="treeitem"
              aria-selected={selected}
              aria-expanded={hasKids ? !collapsed.has(node.id) : undefined}
              draggable={draggable}
              onDragStart={(e) => {
                dragging.current = node;
                e.dataTransfer.effectAllowed = 'move';
              }}
              onDragEnd={() => {
                dragging.current = null;
                setDropTarget(null);
              }}
              onDragOver={(e) => {
                const d = dragging.current;
                if (d && d.id !== node.id && canDrop?.(d, node)) {
                  e.preventDefault();
                  setDropTarget(node.id);
                }
              }}
              onDragLeave={() => setDropTarget((t) => (t === node.id ? null : t))}
              onDrop={(e) => {
                e.preventDefault();
                const d = dragging.current;
                setDropTarget(null);
                if (d && canDrop?.(d, node)) onMove?.(d, node);
              }}
              onClick={(e) => {
                if (renaming === node.id) return;
                if ((e.metaKey || e.ctrlKey || e.shiftKey) && onPick) {
                  onPick(node, e.shiftKey);
                  return;
                }
                onSelect?.(node);
                if (!hasKids) return;
                if (foldTimer.current) clearTimeout(foldTimer.current);
                foldTimer.current = setTimeout(() => {
                  foldTimer.current = null;
                  toggle(node.id);
                }, 250);
              }}
              onDoubleClick={() => canRename?.(node) && startRename(node.id)}
              className={cx(
                'absolute flex cursor-pointer items-center gap-2 rounded-lg border px-2.5 py-1.5 text-[12.5px] shadow-sm transition-colors',
                selected || picked ? 'border-brand-500/70 bg-brand-500/10' : 'border-border/70 bg-bg-elevated hover:border-border',
                dropTarget === node.id && 'ring-2 ring-brand-500/60',
                node.dim && 'opacity-60',
              )}
              style={{ left: x, top: y, width: NODE_W, height: ROW - 8 }}
            >
              {onPick && node.id !== root.id && (
                <button
                  type="button"
                  role="checkbox"
                  aria-checked={!!picked}
                  aria-label={`${picked ? 'Unpick' : 'Pick'} ${typeof node.label === 'string' ? node.label : node.id}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onPick(node, false);
                  }}
                  className={cx('grid h-4 w-4 shrink-0 place-items-center rounded border', picked ? 'border-brand-500 bg-brand-500 text-white' : 'border-border bg-bg')}
                >
                  {picked && <UIcon name="solar:check-read-linear" size={11} aria-hidden />}
                </button>
              )}
              <span className={cx('h-2 w-2 shrink-0 rounded-full', toneDot[node.tone ?? 'neutral'])} aria-hidden />
              {node.icon}
              <span className="min-w-0 flex-1">
                {renaming === node.id ? (
                  <input
                    autoFocus
                    defaultValue={typeof node.label === 'string' ? node.label : ''}
                    data-testid="map-rename-input"
                    onClick={(e) => e.stopPropagation()}
                    onDoubleClick={(e) => e.stopPropagation()}
                    onBlur={(e) => finishRename(node, e.currentTarget.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') finishRename(node, e.currentTarget.value);
                      else if (e.key === 'Escape') finishRename(node, null);
                    }}
                    className="w-full rounded border border-border bg-bg px-1 text-[12.5px] text-fg focus:outline-none"
                  />
                ) : (
                  <span className="block truncate font-medium text-fg">{node.label}</span>
                )}
                {node.detail && <span className="block truncate text-[11px] text-fg-subtle">{node.detail}</span>}
              </span>
              {node.badge !== undefined && <span className="rounded-full bg-bg-muted px-1.5 text-[11px] font-semibold text-fg-muted">{node.badge}</span>}
              {canRename?.(node) && renaming !== node.id && (
                <button
                  type="button"
                  data-testid="map-rename"
                  aria-label="Rename"
                  onClick={(e) => {
                    e.stopPropagation();
                    startRename(node.id);
                  }}
                  className="grid h-5 w-5 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg"
                >
                  <UIcon name="solar:pen-2-linear" size={12} aria-hidden />
                </button>
              )}
              {hasKids && (
                <span data-testid="map-fold-state" data-folded={collapsed.has(node.id) ? 'true' : 'false'} aria-hidden className="text-fg-subtle">
                  <UIcon name={collapsed.has(node.id) ? 'solar:alt-arrow-right-linear' : 'solar:alt-arrow-left-linear'} size={12} aria-hidden />
                </span>
              )}
            </div>
          );
        })}
      </div>
      <div className="absolute bottom-2 right-2 flex gap-1">
        {[
          { label: 'Zoom in', icon: 'solar:magnifer-zoom-in-linear', f: (k: number) => Math.min(2, k * 1.2) },
          { label: 'Zoom out', icon: 'solar:magnifer-zoom-out-linear', f: (k: number) => Math.max(0.3, k / 1.2) },
        ].map((b) => (
          <button
            key={b.label}
            type="button"
            aria-label={b.label}
            onClick={() => setView((v) => ({ ...v, k: b.f(v.k) }))}
            className="grid h-7 w-7 place-items-center rounded-md border border-border/70 bg-bg-elevated text-fg-muted hover:text-fg"
          >
            <UIcon name={b.icon} size={14} aria-hidden />
          </button>
        ))}
      </div>
    </div>
  );
}

type KanbanTone = 'neutral' | 'brand' | 'danger' | 'warning' | 'success';

export interface KanbanColumn {
  id: string;
  title: ReactNode;
  tone?: KanbanTone;
  acceptDrop?: boolean;
  hint?: ReactNode;
}

export interface KanbanSwimlane {
  id: string;
  title: ReactNode;
  description?: ReactNode;
  noAdd?: boolean;
}

interface KanbanItem {
  id: string;
  columnId: string;
}

function useDragCard(onMove: (id: string, to: string) => void) {
  const [over, setOver] = useState<string | null>(null);
  const dragged = useRef<string | null>(null);
  const cardProps = (id: string) => ({
    draggable: true,
    onDragStart: (e: React.DragEvent) => {
      dragged.current = id;
      e.dataTransfer.effectAllowed = 'move';
    },
    onDragEnd: () => {
      dragged.current = null;
      setOver(null);
    },
  });
  const dropProps = (key: string, col: KanbanColumn) => ({
    onDragOver: (e: React.DragEvent) => {
      if (col.acceptDrop === false || !dragged.current) return;
      e.preventDefault();
      setOver(key);
    },
    onDragLeave: () => setOver((o) => (o === key ? null : o)),
    onDrop: (e: React.DragEvent) => {
      e.preventDefault();
      setOver(null);
      if (col.acceptDrop !== false && dragged.current) onMove(dragged.current, col.id);
    },
  });
  return { over, cardProps, dropProps };
}

function ColumnHead({ col, count }: { col: KanbanColumn; count: number }) {
  return (
    <div className="flex items-center gap-2 px-1 pb-2">
      <span className={cx('h-2 w-2 rounded-full', toneDot[col.tone ?? 'neutral'])} aria-hidden />
      <span className="text-[12.5px] font-semibold text-fg">{col.title}</span>
      <span className="text-[12px] text-fg-subtle">{count}</span>
    </div>
  );
}

export function KanbanBoard<T extends KanbanItem>({
  columns,
  items,
  renderCard,
  onMove,
  emptyHint,
  fitColumns,
  className,
}: {
  columns: readonly KanbanColumn[];
  items: readonly T[];
  renderCard: (item: T) => ReactNode;
  onMove: (id: string, toColumn: string) => void;
  emptyHint?: (columnId: string) => ReactNode;
  fitColumns?: boolean;
  className?: string;
}) {
  const { over, cardProps, dropProps } = useDragCard(onMove);
  return (
    <div className={cx('flex h-full gap-3 overflow-x-auto p-1', className)}>
      {columns.map((col) => {
        const cards = items.filter((i) => i.columnId === col.id);
        return (
          <section
            key={col.id}
            aria-label={typeof col.title === 'string' ? col.title : col.id}
            {...dropProps(col.id, col)}
            className={cx('flex min-h-0 flex-col rounded-xl border border-border/50 bg-bg-subtle/40 p-2', fitColumns ? 'min-w-[200px] flex-1' : 'w-72 shrink-0', over === col.id && 'ring-2 ring-brand-500/50')}
          >
            <ColumnHead col={col} count={cards.length} />
            <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto">
              {cards.map((c) => (
                <div key={c.id} {...cardProps(c.id)}>
                  {renderCard(c)}
                </div>
              ))}
              {cards.length === 0 && <p className="px-1 py-3 text-center text-[12px] text-fg-subtle">{emptyHint?.(col.id) ?? col.hint}</p>}
            </div>
          </section>
        );
      })}
    </div>
  );
}

export function KanbanSwimlanes<T extends KanbanItem & { swimlaneId: string }>({
  columns,
  swimlanes,
  items,
  renderCard,
  onMove,
  columnWidth = 260,
  collapsibleLanes,
  className,
}: {
  columns: readonly KanbanColumn[];
  swimlanes: readonly KanbanSwimlane[];
  items: readonly T[];
  renderCard: (item: T) => ReactNode;
  onMove: (id: string, toColumn: string) => void;
  columnWidth?: number;
  collapsibleLanes?: boolean;
  className?: string;
}) {
  const { over, cardProps, dropProps } = useDragCard(onMove);
  const [folded, setFolded] = useState<Set<string>>(new Set());
  return (
    <div className={cx('h-full overflow-auto p-1', className)}>
      <div className="sticky top-0 z-10 flex gap-3 bg-bg/80 pb-1 pl-48 backdrop-blur">
        {columns.map((col) => (
          <div key={col.id} style={{ width: columnWidth }} className="shrink-0">
            <ColumnHead col={col} count={items.filter((i) => i.columnId === col.id).length} />
          </div>
        ))}
      </div>
      {swimlanes.map((lane) => {
        const shut = folded.has(lane.id);
        return (
          <div key={lane.id} className="flex gap-3 border-t border-border/50 py-2">
            <div className="w-44 shrink-0 pr-1">
              <button
                type="button"
                disabled={!collapsibleLanes}
                onClick={() =>
                  setFolded((prev) => {
                    const next = new Set(prev);
                    if (next.has(lane.id)) next.delete(lane.id);
                    else next.add(lane.id);
                    return next;
                  })
                }
                className="flex w-full items-center gap-1 text-left text-[13px] font-semibold text-fg"
              >
                {collapsibleLanes && <UIcon name={shut ? 'solar:alt-arrow-right-linear' : 'solar:alt-arrow-down-linear'} size={12} aria-hidden />}
                <span className="truncate">{lane.title}</span>
              </button>
              {lane.description && <p className="pl-4 text-[11.5px] text-fg-subtle">{lane.description}</p>}
            </div>
            {!shut &&
              columns.map((col) => {
                const key = `${lane.id}|${col.id}`;
                const cards = items.filter((i) => i.swimlaneId === lane.id && i.columnId === col.id);
                return (
                  <div
                    key={col.id}
                    {...dropProps(key, col)}
                    style={{ width: columnWidth }}
                    className={cx('flex shrink-0 flex-col gap-2 rounded-lg bg-bg-subtle/30 p-1.5', over === key && 'ring-2 ring-brand-500/50')}
                  >
                    {cards.map((c) => (
                      <div key={c.id} {...cardProps(c.id)}>
                        {renderCard(c)}
                      </div>
                    ))}
                  </div>
                );
              })}
          </div>
        );
      })}
    </div>
  );
}

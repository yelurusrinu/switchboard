import { useRef, type ReactNode } from 'react';
import { cx } from './cx';
import { Tooltip } from './overlays';

export function Dock({ orientation = 'horizontal', label, className, children }: { orientation?: 'horizontal' | 'vertical'; label?: string; className?: string; children?: ReactNode }) {
  return (
    <nav
      aria-label={label}
      className={cx(
        'flex items-center gap-1 rounded-2xl border border-border/60 bg-bg-elevated/80 px-2 py-1.5 shadow-elevated backdrop-blur',
        orientation === 'vertical' && 'flex-col',
        className,
      )}
    >
      {children}
    </nav>
  );
}

export function DockSeparator() {
  return <div aria-hidden className="mx-1 h-8 w-px self-center bg-border/70" />;
}

export function DockSlot({ label, hint, active, badge, onClick, children }: { label: string; hint?: string; active?: boolean; badge?: ReactNode; onClick?: () => void; children?: ReactNode }) {
  return (
    <div className="relative flex h-14 w-14 items-center justify-center">
      <Tooltip content={hint ? `${label}  ${hint}` : label} side="top">
        <button
          type="button"
          aria-label={label}
          aria-current={active ? 'page' : undefined}
          onClick={onClick}
          className={cx('relative grid h-12 w-12 place-items-center rounded-xl transition-colors', active ? 'bg-bg-muted' : 'hover:bg-bg-muted/60')}
        >
          {children}
          {badge !== undefined && badge !== null && badge !== 0 && badge !== false && (
            <span className="absolute -right-1 -top-1 grid h-4 min-w-[16px] place-items-center rounded-full bg-danger px-1 text-[10.5px] font-semibold leading-none text-white">{badge}</span>
          )}
        </button>
      </Tooltip>
      {active && <span className="pointer-events-none absolute bottom-[-3px] left-1/2 h-1 w-1 -translate-x-1/2 rounded-full bg-brand-500" />}
    </div>
  );
}

export interface ResizeHandleProps {
  value: number;
  onChange: (value: number) => void;
  onCommit?: (value: number) => void;
  min: number;
  max: number;
  defaultValue?: number;
  label?: string;
  grow?: 'left' | 'right';
  className?: string;
}

export function ResizeHandle({ value, onChange, onCommit, min, max, defaultValue, label = 'panel', grow = 'right', className }: ResizeHandleProps) {
  const start = useRef<{ x: number; v: number } | null>(null);
  const last = useRef(value);
  last.current = value;
  const clamp = (n: number) => Math.max(min, Math.min(max, Math.round(n)));
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={`Resize ${label}`}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      tabIndex={0}
      onPointerDown={(e) => {
        e.preventDefault();
        (e.target as HTMLElement).setPointerCapture(e.pointerId);
        start.current = { x: e.clientX, v: value };
      }}
      onPointerMove={(e) => {
        if (!start.current) return;
        const dx = e.clientX - start.current.x;
        onChange(clamp(start.current.v + (grow === 'left' ? -dx : dx)));
      }}
      onPointerUp={() => {
        if (!start.current) return;
        start.current = null;
        onCommit?.(last.current);
      }}
      onDoubleClick={() => {
        if (defaultValue === undefined) return;
        onChange(defaultValue);
        onCommit?.(defaultValue);
      }}
      onKeyDown={(e) => {
        const step = e.shiftKey ? 40 : 10;
        const dir = e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowRight' ? 1 : 0;
        if (!dir) return;
        e.preventDefault();
        const next = clamp(value + (grow === 'left' ? -dir : dir) * step);
        onChange(next);
        onCommit?.(next);
      }}
      className={cx('group relative z-10 w-1.5 shrink-0 cursor-col-resize select-none', className)}
    >
      <div className="absolute inset-y-0 left-1/2 w-px -translate-x-1/2 bg-border/60 transition-colors group-hover:bg-brand-500/60" />
    </div>
  );
}

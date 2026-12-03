import {
  Fragment,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react';
import { createPortal } from 'react-dom';
import { cx } from './cx';
import { Button, Kbd, Spinner, type Size } from './basics';
import { UIcon } from './icons';

function useEscape(active: boolean, onEscape: () => void) {
  const latest = useRef(onEscape);
  latest.current = onEscape;
  useEffect(() => {
    if (!active) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        latest.current();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active]);
}

function useOutside(refs: RefObject<HTMLElement>[], active: boolean, onOutside: () => void) {
  const latest = useRef(onOutside);
  latest.current = onOutside;
  useEffect(() => {
    if (!active) return;
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node;
      if (refs.some((r) => r.current?.contains(t))) return;
      latest.current();
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [active, refs]);
}

function Portal({ children }: { children: ReactNode }) {
  if (typeof document === 'undefined') return null;
  return createPortal(children, document.body);
}

const modalSizes: Record<string, string> = {
  xs: 'max-w-xs',
  sm: 'max-w-sm',
  md: 'max-w-lg',
  lg: 'max-w-2xl',
  xl: 'max-w-4xl',
  full: 'max-w-[calc(100vw-2rem)]',
};

export interface ModalProps {
  open: boolean;
  onClose: () => void;
  title?: ReactNode;
  description?: ReactNode;
  footer?: ReactNode;
  size?: Size | 'xl' | 'full';
  className?: string;
  closeOnEscape?: boolean;
  closeOnBackdrop?: boolean;
  hideClose?: boolean;
  children?: ReactNode;
}

export function Modal({ open, onClose, title, description, footer, size = 'md', className, closeOnEscape = true, closeOnBackdrop = true, hideClose, children }: ModalProps) {
  const titleId = useId();
  useEscape(open && closeOnEscape, onClose);
  if (!open) return null;
  return (
    <Portal>
      <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ animation: 'ew-fade-in 120ms ease-out' }}>
        <div className="absolute inset-0 bg-black/45 backdrop-blur-[2px]" onClick={closeOnBackdrop ? onClose : undefined} aria-hidden />
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby={title ? titleId : undefined}
          className={cx('relative flex max-h-[calc(100vh-2rem)] w-full flex-col overflow-hidden rounded-xl border border-border/70 bg-bg-elevated shadow-elevated', modalSizes[size], className)}
          style={{ animation: 'ew-pop-in 140ms ease-out' }}
        >
          {(title || !hideClose) && (
            <div className="flex items-start gap-3 border-b border-border/60 px-5 py-3.5">
              <div className="min-w-0 flex-1">
                {title && <h2 id={titleId} className="text-[15px] font-semibold text-fg">{title}</h2>}
                {description && <p className="mt-0.5 text-[13px] text-fg-muted">{description}</p>}
              </div>
              {!hideClose && (
                <button type="button" aria-label="Close" onClick={onClose} className="-mr-1 grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg">
                  <UIcon name="solar:close-circle-linear" size={18} aria-hidden />
                </button>
              )}
            </div>
          )}
          <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
          {footer && <div className="flex items-center justify-end gap-2 border-t border-border/60 px-5 py-3">{footer}</div>}
        </div>
      </div>
    </Portal>
  );
}

const drawerSizes: Record<string, string> = { sm: 'w-[22rem]', md: 'w-[30rem]', lg: 'w-[44rem]', xl: 'w-[60rem]', full: 'w-screen' };

export interface DrawerProps {
  open: boolean;
  onClose: () => void;
  title?: ReactNode;
  header?: ReactNode;
  footer?: ReactNode;
  side?: 'left' | 'right';
  size?: Size | 'xl' | 'full';
  closeOnEscape?: boolean;
  padding?: boolean;
  className?: string;
  children?: ReactNode;
}

export function Drawer({ open, onClose, title, header, footer, side = 'right', size = 'md', closeOnEscape = true, padding = true, className, children }: DrawerProps) {
  const titleId = useId();
  useEscape(open && closeOnEscape, onClose);
  if (!open) return null;
  return (
    <Portal>
      <div className="fixed inset-0 z-50" style={{ animation: 'ew-fade-in 120ms ease-out' }}>
        <div className="absolute inset-0 bg-black/40" onClick={onClose} aria-hidden />
        <aside
          role="dialog"
          aria-modal="true"
          aria-labelledby={title ? titleId : undefined}
          className={cx(
            'absolute top-0 flex h-full max-w-full flex-col border-border/70 bg-bg-elevated shadow-elevated',
            side === 'right' ? 'right-0 border-l' : 'left-0 border-r',
            drawerSizes[size],
            className,
          )}
        >
          <div className="flex items-center gap-3 border-b border-border/60 px-4 py-3">
            <div className="min-w-0 flex-1">{header ?? (title && <h2 id={titleId} className="truncate text-[15px] font-semibold text-fg">{title}</h2>)}</div>
            <button type="button" aria-label="Close" onClick={onClose} className="grid h-7 w-7 place-items-center rounded-md text-fg-subtle hover:bg-bg-muted hover:text-fg">
              <UIcon name="solar:close-circle-linear" size={18} aria-hidden />
            </button>
          </div>
          <div className={cx('min-h-0 flex-1 overflow-y-auto', padding && 'p-4')}>{children}</div>
          {footer && <div className="flex items-center justify-end gap-2 border-t border-border/60 px-4 py-3">{footer}</div>}
        </aside>
      </div>
    </Portal>
  );
}

export interface ConfirmDialogProps {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void;
  title: ReactNode;
  description?: ReactNode;
  confirmLabel?: ReactNode;
  cancelLabel?: ReactNode;
  tone?: 'danger' | 'warning' | 'brand';
  pending?: boolean;
}

export function ConfirmDialog({ open, onClose, onConfirm, title, description, confirmLabel = 'Confirm', cancelLabel = 'Cancel', tone = 'brand', pending }: ConfirmDialogProps) {
  return (
    <Modal
      open={open}
      onClose={onClose}
      title={title}
      size="sm"
      footer={
        <>
          <Button size="sm" variant="ghost" onClick={onClose} disabled={pending}>
            {cancelLabel}
          </Button>
          <Button size="sm" variant={tone === 'danger' ? 'danger' : 'primary'} onClick={onConfirm} loading={pending}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      {description && <div className="text-[13.5px] text-fg-muted">{description}</div>}
    </Modal>
  );
}

export interface PopoverTriggerArgs {
  open: boolean;
  toggle: () => void;
  close: () => void;
  ref: RefObject<HTMLElement>;
}

export interface PopoverProps {
  trigger: ReactNode | ((args: PopoverTriggerArgs) => ReactNode);
  children: ReactNode | ((close: () => void) => ReactNode);
  align?: 'start' | 'end' | 'center';
  side?: 'top' | 'bottom';
  className?: string;
  panelClassName?: string;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}

export function Popover({ trigger, children, align = 'start', side = 'bottom', className, panelClassName, open: controlled, onOpenChange }: PopoverProps) {
  const [inner, setInner] = useState(false);
  const open = controlled ?? inner;
  const set = useCallback(
    (v: boolean) => {
      if (controlled === undefined) setInner(v);
      onOpenChange?.(v);
    },
    [controlled, onOpenChange],
  );
  const wrap = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLElement>(null);
  const refs = useMemo(() => [wrap as RefObject<HTMLElement>], []);
  const close = useCallback(() => set(false), [set]);
  const toggle = useCallback(() => set(!open), [set, open]);
  useOutside(refs, open, close);
  useEscape(open, close);
  return (
    <div ref={wrap} className={cx('relative inline-flex', className)}>
      {typeof trigger === 'function' ? (
        trigger({ open, toggle, close, ref: triggerRef })
      ) : (
        <span onClick={toggle} className="inline-flex">
          {trigger}
        </span>
      )}
      {open && (
        <div
          className={cx(
            'absolute z-50 min-w-[10rem] rounded-lg border border-border/70 bg-bg-elevated shadow-elevated',
            side === 'bottom' ? 'top-full mt-1.5' : 'bottom-full mb-1.5',
            align === 'end' ? 'right-0' : align === 'center' ? 'left-1/2 -translate-x-1/2' : 'left-0',
            panelClassName,
          )}
          style={{ animation: 'ew-pop-in 120ms ease-out' }}
        >
          {typeof children === 'function' ? children(close) : children}
        </div>
      )}
    </div>
  );
}

export function Tooltip({ content, side = 'top', children, className }: { content: ReactNode; side?: 'top' | 'bottom' | 'left' | 'right'; children: ReactNode; className?: string }) {
  const [show, setShow] = useState(false);
  const pos =
    side === 'top'
      ? 'bottom-full left-1/2 mb-1.5 -translate-x-1/2'
      : side === 'bottom'
        ? 'top-full left-1/2 mt-1.5 -translate-x-1/2'
        : side === 'left'
          ? 'right-full top-1/2 mr-1.5 -translate-y-1/2'
          : 'left-full top-1/2 ml-1.5 -translate-y-1/2';
  return (
    <span
      className={cx('relative inline-flex', className)}
      onMouseEnter={() => setShow(true)}
      onMouseLeave={() => setShow(false)}
      onFocus={() => setShow(true)}
      onBlur={() => setShow(false)}
    >
      {children}
      {show && content && (
        <span role="tooltip" className={cx('pointer-events-none absolute z-50 whitespace-pre rounded-md bg-fg px-2 py-1 text-[11.5px] font-medium text-bg shadow-elevated', pos)}>
          {content}
        </span>
      )}
    </span>
  );
}

export interface DropdownOption {
  value: string;
  label: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  disabled?: boolean;
  keywords?: string[];
}

export interface DropdownProps {
  value: string;
  onChange: (value: string) => void;
  options: readonly DropdownOption[];
  placeholder?: ReactNode;
  className?: string;
  panelClassName?: string;
  triggerSize?: Size;
  align?: 'start' | 'end';
  searchable?: boolean;
  disabled?: boolean;
  'aria-label'?: string;
}

function textOf(node: ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  if (Array.isArray(node)) return node.map(textOf).join(' ');
  if (node && typeof node === 'object' && 'props' in node) return textOf((node as { props: { children?: ReactNode } }).props.children);
  return '';
}

export function Dropdown({ value, onChange, options, placeholder = 'Select…', className, panelClassName, triggerSize = 'md', align = 'start', searchable, disabled, ...rest }: DropdownProps) {
  const [query, setQuery] = useState('');
  const current = options.find((o) => o.value === value);
  const q = query.trim().toLowerCase();
  const shown = q ? options.filter((o) => [textOf(o.label), ...(o.keywords ?? [])].join(' ').toLowerCase().includes(q)) : options;
  return (
    <Popover
      align={align}
      className={cx('block', className)}
      panelClassName={cx('max-h-80 w-full min-w-[12rem] overflow-y-auto py-1', panelClassName)}
      onOpenChange={(o) => !o && setQuery('')}
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as RefObject<HTMLButtonElement>}
          type="button"
          disabled={disabled}
          onClick={toggle}
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-label={rest['aria-label']}
          className={cx(
            'btn-elevated flex w-full items-center gap-2 rounded-md border border-border bg-bg-subtle/60 text-left text-fg transition-colors hover:bg-bg-muted disabled:opacity-50',
            triggerSize === 'sm' || triggerSize === 'xs' ? 'h-7 px-2.5 text-[12.5px]' : 'h-9 px-3 text-[13.5px]',
          )}
        >
          {current?.icon}
          <span className={cx('min-w-0 flex-1 truncate', !current && 'text-fg-subtle')}>{current ? current.label : placeholder}</span>
          <UIcon name="solar:alt-arrow-down-linear" size={13} aria-hidden className="text-fg-subtle" />
        </button>
      )}
    >
      {(close) => (
        <div role="listbox">
          {searchable && (
            <div className="px-2 pb-1 pt-1">
              <input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search…"
                aria-label="Search options"
                className="h-7 w-full rounded-md border border-border bg-bg-subtle/60 px-2 text-[12.5px] text-fg placeholder:text-fg-subtle focus:outline-none"
              />
            </div>
          )}
          {shown.map((o) => (
            <button
              key={o.value}
              type="button"
              role="option"
              aria-selected={o.value === value}
              disabled={o.disabled}
              onClick={() => {
                onChange(o.value);
                close();
              }}
              className={cx(
                'flex w-full items-start gap-2 px-3 py-1.5 text-left text-[13px] transition-colors hover:bg-bg-muted disabled:opacity-50',
                o.value === value ? 'text-fg' : 'text-fg-muted',
              )}
            >
              {o.icon}
              <span className="min-w-0 flex-1">
                <span className="block truncate">{o.label}</span>
                {o.description && <span className="block text-[11.5px] text-fg-subtle">{o.description}</span>}
              </span>
              {o.value === value && <UIcon name="solar:check-read-linear" size={14} aria-hidden className="mt-0.5 text-brand-500" />}
            </button>
          ))}
          {shown.length === 0 && <p className="px-3 py-2 text-[12.5px] text-fg-subtle">No matches.</p>}
        </div>
      )}
    </Popover>
  );
}

export interface IconDropdownItem {
  label: ReactNode;
  icon?: ReactNode;
  description?: ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  destructive?: boolean;
  checked?: boolean;
  separator?: boolean;
}

export function IconDropdown({
  items,
  icon,
  ariaLabel,
  align = 'end',
  disabled,
  className,
  triggerClassName,
}: {
  items: readonly (IconDropdownItem | 'separator' | false | null | undefined)[];
  icon?: ReactNode;
  ariaLabel: string;
  align?: 'start' | 'end';
  disabled?: boolean;
  className?: string;
  triggerClassName?: string;
}) {
  const list = items.filter(Boolean).map((it) => (it === 'separator' ? { label: '', separator: true } : it)) as IconDropdownItem[];
  return (
    <Popover
      align={align}
      className={className}
      panelClassName="w-60 py-1"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as RefObject<HTMLButtonElement>}
          type="button"
          disabled={disabled}
          aria-label={ariaLabel}
          title={ariaLabel}
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={toggle}
          className={cx('grid h-8 w-8 place-items-center rounded-lg text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg disabled:opacity-50', open && 'bg-bg-muted text-fg', triggerClassName)}
        >
          {icon ?? <UIcon name="solar:menu-dots-bold" size={16} aria-hidden />}
        </button>
      )}
    >
      {(close) => (
        <div role="menu">
          {list.map((it, i) =>
            it.separator ? (
              <div key={i} role="separator" className="my-1 border-t border-border/60" />
            ) : (
              <button
                key={i}
                type="button"
                role={it.checked === undefined ? 'menuitem' : 'menuitemcheckbox'}
                aria-checked={it.checked}
                disabled={it.disabled}
                onClick={() => {
                  close();
                  it.onClick?.();
                }}
                className={cx(
                  'flex w-full items-start gap-2.5 px-3 py-1.5 text-left text-[13px] transition-colors disabled:opacity-50',
                  it.destructive ? 'text-danger hover:bg-danger/10' : 'text-fg hover:bg-bg-muted',
                )}
              >
                {it.icon && <span className="mt-0.5 shrink-0">{it.icon}</span>}
                <span className="min-w-0 flex-1">
                  <span className="block">{it.label}</span>
                  {it.description && <span className="block text-[11.5px] text-fg-subtle">{it.description}</span>}
                </span>
                {it.checked && <UIcon name="solar:check-read-linear" size={14} aria-hidden className="mt-0.5 text-brand-500" />}
              </button>
            ),
          )}
        </div>
      )}
    </Popover>
  );
}

export interface CommandPaletteItem {
  id: string;
  label: string;
  section?: string;
  description?: string;
  shortcut?: string;
  keywords?: string[];
  icon?: ReactNode;
  onSelect: () => void;
}

function shortcutText(s: string): string {
  const mac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);
  return s
    .split('+')
    .map((k) => (k === 'mod' ? (mac ? '⌘' : 'Ctrl') : k === 'shift' ? '⇧' : k === 'alt' ? (mac ? '⌥' : 'Alt') : k.toUpperCase()))
    .join(mac ? '' : '+');
}

export function CommandPalette({ open, onClose, items, placeholder = 'Search…', empty = 'Nothing matches.' }: { open: boolean; onClose: () => void; items: readonly CommandPaletteItem[]; placeholder?: string; empty?: ReactNode }) {
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  useEffect(() => {
    if (open) {
      setQuery('');
      setActive(0);
    }
  }, [open]);
  const q = query.trim().toLowerCase();
  const shown = useMemo(
    () => (q ? items.filter((it) => [it.label, it.section ?? '', it.description ?? '', ...(it.keywords ?? [])].join(' ').toLowerCase().includes(q)) : items),
    [items, q],
  );
  const run = (it: CommandPaletteItem | undefined) => {
    if (!it) return;
    onClose();
    it.onSelect();
  };
  let lastSection: string | undefined;
  return (
    <Modal open={open} onClose={onClose} size="md" hideClose className="!max-w-xl">
      <div className="-mx-5 -my-4">
        <div className="flex items-center gap-2 border-b border-border/60 px-4">
          <UIcon name="solar:magnifer-linear" size={16} aria-hidden className="text-fg-subtle" />
          <input
            autoFocus
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
            }}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setActive((a) => Math.min(a + 1, shown.length - 1));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setActive((a) => Math.max(a - 1, 0));
              } else if (e.key === 'Enter') {
                e.preventDefault();
                run(shown[active]);
              }
            }}
            placeholder={placeholder}
            aria-label={placeholder}
            className="h-12 flex-1 bg-transparent text-[14px] text-fg placeholder:text-fg-subtle focus:outline-none"
          />
        </div>
        <div role="listbox" className="max-h-[60vh] overflow-y-auto py-1.5">
          {shown.length === 0 && <p className="px-4 py-6 text-center text-[13px] text-fg-subtle">{empty}</p>}
          {shown.map((it, i) => {
            const head = it.section && it.section !== lastSection ? it.section : undefined;
            lastSection = it.section;
            return (
              <Fragment key={it.id}>
                {head && <p className="px-4 pb-1 pt-2 text-[11px] font-semibold uppercase tracking-wide text-fg-subtle">{head}</p>}
                <button
                  type="button"
                  role="option"
                  aria-selected={i === active}
                  data-cmd-flat={i}
                  onMouseEnter={() => setActive(i)}
                  onClick={() => run(it)}
                  className={cx('flex w-full items-center gap-2.5 px-4 py-2 text-left text-[13.5px]', i === active ? 'bg-bg-muted text-fg' : 'text-fg-muted')}
                >
                  {it.icon}
                  <span className="min-w-0 flex-1 truncate">{it.label}</span>
                  {it.shortcut && <Kbd size="sm">{shortcutText(it.shortcut)}</Kbd>}
                </button>
              </Fragment>
            );
          })}
        </div>
      </div>
    </Modal>
  );
}

export interface TabItem {
  value: string;
  label: ReactNode;
  icon?: ReactNode;
  badge?: ReactNode;
  disabled?: boolean;
}

export function Tabs({ items, value, onChange, variant = 'underline', className }: { items: readonly TabItem[]; value: string; onChange: (value: string) => void; variant?: 'underline' | 'pill'; className?: string }) {
  return (
    <div role="tablist" className={cx('flex items-center gap-1', variant === 'pill' ? 'rounded-lg bg-bg-muted/60 p-1' : 'border-b border-border/70', className)}>
      {items.map((it) => {
        const on = it.value === value;
        return (
          <button
            key={it.value}
            type="button"
            role="tab"
            aria-selected={on}
            disabled={it.disabled}
            onClick={() => onChange(it.value)}
            className={cx(
              'inline-flex items-center gap-1.5 whitespace-nowrap px-3 text-[13px] font-medium transition-colors disabled:opacity-50',
              variant === 'pill'
                ? cx('h-7 rounded-md', on ? 'bg-bg-elevated text-fg shadow-sm' : 'text-fg-muted hover:text-fg')
                : cx('-mb-px h-9 border-b-2', on ? 'border-brand-500 text-fg' : 'border-transparent text-fg-muted hover:text-fg'),
            )}
          >
            {it.icon}
            {it.label}
            {it.badge}
          </button>
        );
      })}
    </div>
  );
}

export function LoadingOverlay({ label }: { label?: string }) {
  return (
    <div className="absolute inset-0 grid place-items-center bg-bg/60">
      <Spinner label={label} />
    </div>
  );
}

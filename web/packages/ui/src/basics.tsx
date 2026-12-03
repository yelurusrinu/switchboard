import {
  forwardRef,
  useEffect,
  useRef,
  type ButtonHTMLAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type TextareaHTMLAttributes,
} from 'react';
import { cx } from './cx';
import { UIcon } from './icons';

export type ButtonVariant = 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
export type Size = 'xs' | 'sm' | 'md' | 'lg';
export type Tone = 'neutral' | 'brand' | 'success' | 'warning' | 'danger' | 'info';

const buttonVariants: Record<ButtonVariant, string> = {
  primary: 'btn-elevated-primary bg-brand-500 text-white hover:bg-brand-600 active:bg-brand-700',
  secondary: 'btn-elevated bg-bg-muted text-fg hover:bg-bg-muted/70',
  outline: 'btn-elevated border border-border bg-bg-subtle/60 text-fg hover:bg-bg-muted',
  ghost: 'text-fg-muted hover:bg-bg-muted hover:text-fg',
  danger: 'bg-danger text-white hover:bg-danger/90',
};

const buttonSizes: Record<Size, string> = {
  xs: 'h-6 gap-1 rounded-md px-2 text-[11px]',
  sm: 'h-7 gap-1.5 rounded-md px-2.5 text-[12.5px]',
  md: 'h-9 gap-2 rounded-lg px-3.5 text-[13.5px]',
  lg: 'h-11 gap-2 rounded-lg px-5 text-[15px]',
};

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: Size;
  loading?: boolean;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'primary', size = 'md', loading, className, children, disabled, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      className={cx(
        'inline-flex select-none items-center justify-center whitespace-nowrap font-medium transition-colors',
        'focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brand-500',
        'disabled:pointer-events-none disabled:opacity-50',
        buttonVariants[variant],
        buttonSizes[size],
        className,
      )}
      {...rest}
    >
      {loading && <Spinner size="sm" />}
      {children}
    </button>
  );
});

const spinnerSizes: Record<Size, number> = { xs: 10, sm: 14, md: 18, lg: 24 };

export function Spinner({ size = 'md', label, className }: { size?: Size; label?: string; className?: string }) {
  const px = spinnerSizes[size];
  return (
    <span role="status" aria-label={label ?? 'Loading'} className={cx('inline-flex shrink-0 items-center', className)}>
      <svg width={px} height={px} viewBox="0 0 24 24" fill="none" style={{ animation: 'ew-spin 0.8s linear infinite' }} aria-hidden>
        <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.2" strokeWidth="3" />
        <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="3" strokeLinecap="round" />
      </svg>
      {label && <span className="sr-only">{label}</span>}
    </span>
  );
}

const inputSizes: Record<Size, string> = {
  xs: 'h-6 px-2 text-[11px]',
  sm: 'h-7 px-2.5 text-[12.5px]',
  md: 'h-9 px-3 text-[13.5px]',
  lg: 'h-11 px-3.5 text-[15px]',
};

const fieldBase =
  'w-full rounded-md border border-border bg-bg-subtle/60 text-fg placeholder:text-fg-subtle transition-colors focus:border-brand-500/50 focus:outline-none focus:ring-2 focus:ring-brand-500/20 disabled:opacity-50';

export interface InputProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> {
  inputSize?: Size;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input({ inputSize = 'md', className, ...rest }, ref) {
  return <input ref={ref} className={cx(fieldBase, inputSizes[inputSize], className)} {...rest} />;
});

export interface SearchInputProps extends InputProps {
  onClear?: () => void;
}

export const SearchInput = forwardRef<HTMLInputElement, SearchInputProps>(function SearchInput(
  { inputSize = 'md', className, onClear, value, ...rest },
  ref,
) {
  return (
    <div className={cx('relative', className)}>
      <UIcon name="solar:magnifer-linear" size={14} aria-hidden className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-subtle" />
      <input ref={ref} type="search" value={value} className={cx(fieldBase, inputSizes[inputSize], 'pl-8 pr-7')} {...rest} />
      {onClear && value !== undefined && value !== '' && (
        <button type="button" aria-label="Clear" onClick={onClear} className="absolute right-1.5 top-1/2 grid h-5 w-5 -translate-y-1/2 place-items-center rounded text-fg-subtle hover:text-fg">
          <UIcon name="solar:close-circle-bold" size={14} aria-hidden />
        </button>
      )}
    </div>
  );
});

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement>>(function Textarea({ className, ...rest }, ref) {
  return <textarea ref={ref} className={cx(fieldBase, 'px-3 py-2 text-[13.5px] leading-relaxed', className)} {...rest} />;
});

export function Field({ label, hint, error, children, className }: { label?: ReactNode; hint?: ReactNode; error?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <label className={cx('block space-y-1', className)}>
      {label && <span className="block text-[12.5px] font-medium text-fg">{label}</span>}
      {children}
      {error ? <span className="block text-[12px] text-danger">{error}</span> : hint ? <span className="block text-[12px] text-fg-subtle">{hint}</span> : null}
    </label>
  );
}

export interface SwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  switchSize?: 'sm' | 'md';
  className?: string;
  'aria-label'?: string;
  id?: string;
}

export function Switch({ checked, onChange, disabled, switchSize = 'md', className, ...rest }: SwitchProps) {
  const sm = switchSize === 'sm';
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cx(
        'relative inline-flex shrink-0 items-center rounded-full transition-colors disabled:opacity-50',
        sm ? 'h-4 w-7' : 'h-5 w-9',
        checked ? 'bg-brand-500' : 'bg-bg-muted ring-1 ring-inset ring-border',
        className,
      )}
      {...rest}
    >
      <span
        className={cx('inline-block rounded-full bg-white shadow transition-transform', sm ? 'h-3 w-3' : 'h-4 w-4')}
        style={{ transform: `translateX(${checked ? (sm ? 14 : 18) : 2}px)` }}
      />
    </button>
  );
}

export interface CheckboxProps {
  checked: boolean;
  indeterminate?: boolean;
  onChange: (checked: boolean) => void;
  label?: ReactNode;
  disabled?: boolean;
  className?: string;
  'aria-label'?: string;
}

export function Checkbox({ checked, indeterminate, onChange, label, disabled, className, ...rest }: CheckboxProps) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = !!indeterminate;
  }, [indeterminate]);
  return (
    <label className={cx('inline-flex cursor-pointer items-center gap-2 text-[13px] text-fg', disabled && 'cursor-not-allowed opacity-50', className)}>
      <input
        ref={ref}
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
        className="h-4 w-4 rounded border-border accent-brand-500"
        {...rest}
      />
      {label}
    </label>
  );
}

const toneSoft: Record<Tone, string> = {
  neutral: 'bg-bg-muted text-fg-muted ring-border/60',
  brand: 'bg-brand-500/15 text-brand-600 dark:text-brand-300 ring-brand-500/30',
  success: 'bg-success/15 text-success ring-success/30',
  warning: 'bg-warning/15 text-warning ring-warning/30',
  danger: 'bg-danger/15 text-danger ring-danger/30',
  info: 'bg-accent/15 text-accent ring-accent/30',
};

const toneSolid: Record<Tone, string> = {
  neutral: 'bg-fg-subtle text-bg',
  brand: 'bg-brand-500 text-white',
  success: 'bg-success text-white',
  warning: 'bg-warning text-white',
  danger: 'bg-danger text-white',
  info: 'bg-accent text-white',
};

export function Chip({
  children,
  tone = 'neutral',
  variant = 'soft',
  size = 'sm',
  className,
  onClick,
}: {
  children?: ReactNode;
  tone?: Tone;
  variant?: 'soft' | 'solid' | 'outline';
  size?: Size;
  className?: string;
  onClick?: () => void;
}) {
  const Tag = onClick ? 'button' : 'span';
  return (
    <Tag
      type={onClick ? 'button' : undefined}
      onClick={onClick}
      className={cx(
        'inline-flex items-center gap-1 whitespace-nowrap rounded-full font-medium',
        size === 'xs' || size === 'sm' ? 'px-2 py-0.5 text-[11.5px]' : 'px-2.5 py-1 text-[12.5px]',
        variant === 'solid' ? toneSolid[tone] : variant === 'outline' ? 'border border-border text-fg-muted' : cx('ring-1 ring-inset', toneSoft[tone]),
        className,
      )}
    >
      {children}
    </Tag>
  );
}

export type StatusPillTone = Tone | 'running' | 'idle' | 'error';

export function StatusPill({ tone = 'neutral', size = 'sm', className, children }: { tone?: StatusPillTone; size?: Size; className?: string; children?: ReactNode }) {
  const t: Tone = tone === 'running' ? 'brand' : tone === 'idle' ? 'neutral' : tone === 'error' ? 'danger' : tone;
  return (
    <span
      className={cx(
        'inline-flex items-center gap-1.5 whitespace-nowrap rounded-full font-medium ring-1 ring-inset',
        size === 'xs' || size === 'sm' ? 'px-2 py-0.5 text-[11.5px]' : 'px-2.5 py-1 text-[12.5px]',
        toneSoft[t],
        className,
      )}
    >
      <span className={cx('h-1.5 w-1.5 rounded-full', toneSolid[t].split(' ')[0])} aria-hidden />
      {children}
    </span>
  );
}

const avatarSizes: Record<Size, string> = { xs: 'h-5 w-5 text-[9px]', sm: 'h-6 w-6 text-[10px]', md: 'h-8 w-8 text-[12px]', lg: 'h-10 w-10 text-[14px]' };

export function Avatar({ name, src, size = 'md', className }: { name: string; src?: string; size?: Size; className?: string }) {
  const initials = name.trim().split(/\s+/).slice(0, 2).map((w) => w[0]?.toUpperCase() ?? '').join('') || '?';
  let hue = 0;
  for (const ch of name) hue = (hue * 31 + ch.charCodeAt(0)) % 360;
  return src ? (
    <img src={src} alt={name} className={cx('shrink-0 rounded-full object-cover', avatarSizes[size], className)} />
  ) : (
    <span
      aria-label={name}
      className={cx('inline-grid shrink-0 select-none place-items-center rounded-full font-semibold text-white', avatarSizes[size], className)}
      style={{ backgroundColor: `hsl(${hue} 55% 45%)` }}
    >
      {initials}
    </span>
  );
}

export function Kbd({ children, size = 'md', className }: { children?: ReactNode; size?: Size; className?: string }) {
  return (
    <kbd
      className={cx(
        'inline-flex items-center rounded border border-border bg-bg-muted/60 font-mono text-fg-muted',
        size === 'xs' || size === 'sm' ? 'h-[18px] min-w-[18px] px-1 text-[10.5px]' : 'h-6 min-w-[24px] px-1.5 text-[12px]',
        className,
      )}
    >
      {children}
    </kbd>
  );
}

export function ProgressBar({ value, max = 100, size = 'md', tone = 'brand', className }: { value: number; max?: number; size?: Size; tone?: Tone; className?: string }) {
  const pct = Math.max(0, Math.min(100, max > 0 ? (value / max) * 100 : 0));
  return (
    <div
      role="progressbar"
      aria-valuenow={value}
      aria-valuemin={0}
      aria-valuemax={max}
      className={cx('w-full overflow-hidden rounded-full bg-bg-muted', size === 'xs' || size === 'sm' ? 'h-1.5' : 'h-2.5', className)}
    >
      <div className={cx('h-full rounded-full transition-[width]', toneSolid[tone].split(' ')[0])} style={{ width: `${pct}%` }} />
    </div>
  );
}

export function EmptyState({ title, description, action, icon, className }: { title: ReactNode; description?: ReactNode; action?: ReactNode; icon?: ReactNode; className?: string }) {
  return (
    <div className={cx('flex flex-col items-center justify-center gap-2 px-6 py-10 text-center', className)}>
      {icon && <div className="mb-1 text-fg-subtle">{typeof icon === 'string' ? <UIcon name={icon} size={32} aria-hidden /> : icon}</div>}
      <p className="text-[14px] font-semibold text-fg">{title}</p>
      {description && <p className="max-w-sm text-[13px] text-fg-muted">{description}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}

export function InlineBanner({
  message,
  action,
  icon,
  tone = 'info',
  className,
  children,
  ...rest
}: {
  message?: ReactNode;
  action?: ReactNode;
  icon?: ReactNode;
  tone?: Tone;
  className?: string;
  children?: ReactNode;
  'data-testid'?: string;
}) {
  const shown = icon ?? (tone === 'warning' || tone === 'danger' ? 'solar:danger-triangle-linear' : 'solar:info-circle-linear');
  return (
    <div role="status" className={cx('flex items-start gap-2.5 rounded-lg px-3 py-2 text-[13px] ring-1 ring-inset', toneSoft[tone], className)} {...rest}>
      <span className="mt-0.5 shrink-0">{typeof shown === 'string' ? <UIcon name={shown} size={15} aria-hidden /> : shown}</span>
      <div className="min-w-0 flex-1 text-fg">{message ?? children}</div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  );
}

export function GlowEdge({ children, className }: { children?: ReactNode; className?: string }) {
  return <div className={cx('ew-glow-edge', className)}>{children}</div>;
}

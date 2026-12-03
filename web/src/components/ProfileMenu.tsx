import { Avatar, Popover, UIcon } from '@equal-work/ui';
import type { ThemeChoice } from '../lib/theme';
import type { User } from '../lib/api';

/**
 * The account menu behind the avatar.
 *
 * Sign out used to be a bare icon in the header, sitting beside New session:
 * two controls of equal visual weight, one of which creates something and one
 * of which throws you out. Putting it behind an avatar is how every other tool
 * does this, and the reason is that it takes a deliberate second click.
 *
 * The avatar also answers "who am I signed in as", which the header could not
 * say at all before.
 */

interface Props {
  user?: User;
  theme: ThemeChoice;
  onThemeChange: (choice: ThemeChoice) => void;
  onPreferences: () => void;
  onSignOut: () => void;
}

const THEMES: { value: ThemeChoice; label: string; icon: string }[] = [
  { value: 'light', label: 'Light', icon: 'solar:sun-bold-duotone' },
  { value: 'dark', label: 'Dark', icon: 'solar:moon-bold-duotone' },
  // Following the machine is the default, and it is not the same as choosing
  // dark: a laptop that switches at sunset should take the app with it.
  { value: 'system', label: 'System', icon: 'solar:monitor-bold-duotone' },
];

export function ProfileMenu({
  user,
  theme,
  onThemeChange,
  onPreferences,
  onSignOut,
}: Props) {
  return (
    <Popover
      align="end"
      trigger={({ open, toggle, ref }) => (
        <button
          ref={ref as React.RefObject<HTMLButtonElement>}
          type="button"
          onClick={toggle}
          aria-haspopup="menu"
          aria-expanded={open}
          aria-label={user ? `Account: ${user.name}` : 'Account'}
          title={user ? user.name : 'Account'}
          className={[
            'grid h-8 w-8 place-items-center rounded-full transition-shadow',
            open ? 'ring-2 ring-brand-500/50' : 'hover:ring-2 hover:ring-border',
          ].join(' ')}
        >
          <Avatar name={user?.name ?? '?'} size="md" />
        </button>
      )}
    >
      {(close) => (
        <div role="menu" className="w-56 py-1">
          {user && (
            <div className="border-b border-border/60 px-3 pb-2 pt-1.5">
              <p className="truncate text-[13px] font-medium text-fg">{user.name}</p>
              {/* The role is the part that actually changes what the app will
                  let you do, so it is worth stating rather than decorative. */}
              <p className="truncate text-[12px] capitalize text-fg-muted">{user.role}</p>
            </div>
          )}

          <MenuItem
            icon="solar:settings-bold-duotone"
            label="Preferences"
            onClick={() => {
              close();
              onPreferences();
            }}
          />

          <div className="my-1 border-t border-border/60" />

          {/* Theme is a choice among three, so it is shown as three options with
              the current one marked, not a switch that hides what it will do. */}
          <p className="px-3 pb-1 pt-1 text-[12px] font-medium uppercase tracking-wide text-fg-subtle">
            Theme
          </p>
          <div role="radiogroup" aria-label="Theme" className="px-1.5 pb-1">
            <div className="flex gap-1">
              {THEMES.map((option) => {
                const active = theme === option.value;
                return (
                  <button
                    key={option.value}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    onClick={() => onThemeChange(option.value)}
                    className={[
                      'flex flex-1 flex-col items-center gap-1 rounded-md border px-1 py-1.5 text-[12px] transition-colors',
                      active
                        ? 'border-brand-500/50 bg-brand-500/10 text-brand-300'
                        : 'border-transparent text-fg-muted hover:bg-bg-muted hover:text-fg',
                    ].join(' ')}
                  >
                    <UIcon name={option.icon} size={16} aria-hidden />
                    {option.label}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="my-1 border-t border-border/60" />

          <MenuItem
            icon="solar:logout-2-bold-duotone"
            label="Sign out"
            destructive
            onClick={() => {
              close();
              onSignOut();
            }}
          />
        </div>
      )}
    </Popover>
  );
}

function MenuItem({
  icon,
  label,
  onClick,
  destructive,
}: {
  icon: string;
  label: string;
  onClick: () => void;
  destructive?: boolean;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className={[
        'flex w-full items-center gap-2 px-3 py-1.5 text-left text-[13px] transition-colors',
        destructive ? 'text-danger hover:bg-danger/10' : 'text-fg hover:bg-bg-muted',
      ].join(' ')}
    >
      <UIcon name={icon} size={16} aria-hidden />
      {label}
    </button>
  );
}

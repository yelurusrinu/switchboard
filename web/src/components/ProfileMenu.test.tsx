/**
 * @vitest-environment jsdom
 */
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProfileMenu } from './ProfileMenu';
import { applyTheme, readThemeChoice, resolveTheme, type ThemeChoice } from '../lib/theme';

/**
 * The account menu and the theme it controls.
 *
 * Two things are worth pinning. Sign out moved behind the avatar, so it must
 * still be reachable rather than merely hidden. And the theme was hardcoded on
 * <html> for the app's whole life, so every part of making it a choice is new
 * and none of it has ever run before.
 */

const user = {
  id: 'u1',
  name: 'Bhargava',
  role: 'admin',
  createdAt: new Date('2026-01-01T10:00:00Z').toISOString(),
};

function renderMenu(overrides: Partial<React.ComponentProps<typeof ProfileMenu>> = {}) {
  const props = {
    user,
    theme: 'system' as ThemeChoice,
    onThemeChange: vi.fn(),
    onPreferences: vi.fn(),
    onSignOut: vi.fn(),
    ...overrides,
  };
  render(<ProfileMenu {...props} />);
  return props;
}

/** matchMedia does not exist in jsdom, so the OS preference is stated per test. */
function stubSystemTheme(prefersDark: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockImplementation((query: string) => ({
      matches: query.includes('dark') ? prefersDark : false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
      onchange: null,
    })),
  );
}

beforeEach(() => {
  stubSystemTheme(true);
  document.documentElement.className = '';
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
  document.documentElement.className = '';
});

describe('ProfileMenu', () => {
  it('opens from the avatar and names who is signed in', async () => {
    renderMenu();

    const trigger = screen.getByRole('button', { name: /account: bhargava/i });
    await userEvent.click(trigger);

    // The header could not say who you were at all before.
    expect(await screen.findByText('Bhargava')).toBeTruthy();
    expect(screen.getByText('admin')).toBeTruthy();
  });

  it('keeps sign out reachable now that it is behind the avatar', async () => {
    const props = renderMenu();

    await userEvent.click(screen.getByRole('button', { name: /account/i }));
    await userEvent.click(await screen.findByRole('menuitem', { name: /sign out/i }));

    expect(props.onSignOut).toHaveBeenCalled();
  });

  it('offers preferences, and no separate account settings', async () => {
    const props = renderMenu();
    await userEvent.click(screen.getByRole('button', { name: /account/i }));
    expect(screen.queryByRole('menuitem', { name: /account settings/i })).toBeNull();
    await userEvent.click(await screen.findByRole('menuitem', { name: /preferences/i }));
    expect(props.onPreferences).toHaveBeenCalled();
  });

  it('shows the three themes with the current one marked', async () => {
    renderMenu({ theme: 'light' });
    await userEvent.click(screen.getByRole('button', { name: /account/i }));

    const light = await screen.findByRole('radio', { name: /light/i });
    // Marked as chosen, not merely tinted: colour alone is not a state.
    expect(light.getAttribute('aria-checked')).toBe('true');
    expect(screen.getByRole('radio', { name: /dark/i }).getAttribute('aria-checked')).toBe('false');
    expect(screen.getByRole('radio', { name: /system/i })).toBeTruthy();
  });

  it('reports a theme choice', async () => {
    const props = renderMenu({ theme: 'system' });
    await userEvent.click(screen.getByRole('button', { name: /account/i }));
    await userEvent.click(await screen.findByRole('radio', { name: /^light/i }));

    expect(props.onThemeChange).toHaveBeenCalledWith('light');
  });
});

describe('theme', () => {
  it('follows the machine by default', () => {
    // Never chosen: the app should take the OS setting rather than the palette
    // it happened to ship with.
    expect(readThemeChoice()).toBe('system');

    stubSystemTheme(true);
    expect(resolveTheme('system')).toBe('dark');
    stubSystemTheme(false);
    expect(resolveTheme('system')).toBe('light');
  });

  it('honours an explicit choice over the machine', () => {
    stubSystemTheme(true);
    // Someone who picked light meant it, whatever the OS says.
    expect(resolveTheme('light')).toBe('light');
    stubSystemTheme(false);
    expect(resolveTheme('dark')).toBe('dark');
  });

  it('puts the resolved palette on the document', () => {
    applyTheme('light');
    expect(document.documentElement.classList.contains('dark')).toBe(false);

    applyTheme('dark');
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    stubSystemTheme(false);
    applyTheme('system');
    expect(document.documentElement.classList.contains('dark')).toBe(false);
  });

  it('reads back a stored choice', () => {
    window.localStorage.setItem('jcode-manager.theme', 'light');
    expect(readThemeChoice()).toBe('light');

    // Anything unrecognised falls back rather than throwing: a stale or hand
    // edited value must not leave the app unusable.
    window.localStorage.setItem('jcode-manager.theme', 'nonsense');
    expect(readThemeChoice()).toBe('system');
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AreaRail, LIBRARY_ADVANCED, PREF_GROUPS, librarySections, preferencesSections, type PreferencesContext } from './Areas';

/**
 * The Toolkit's left panel (Routines, Groups, Schedules, Templates, Writing, Docs, then a folded Advanced group) and Preferences as an area:
 * grouped by what a person is doing, with the people-management sections hidden in the Mac app.
 */
beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 200 })));
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const base: PreferencesContext = { theme: 'dark', onThemeChange: () => {}, notificationsOn: false, onNotificationsChange: () => {}, onSignOut: () => {}, desktop: false, isAdmin: false, isSuperAdmin: false };
const ids = (c: Partial<PreferencesContext> = {}) => preferencesSections({ ...base, ...c }).map((s) => s.id);

function rail(sections: ReturnType<typeof librarySections>, active: string, onSelect = vi.fn()) {
  render(<QueryClientProvider client={new QueryClient()}><AreaRail title="Toolkit" sections={sections} active={active} onSelect={onSelect} foldable={[LIBRARY_ADVANCED]} /></QueryClientProvider>);
  return onSelect;
}
const visible = () => within(screen.getByRole('navigation', { name: 'Toolkit' })).queryAllByRole('button').map((b) => b.getAttribute('data-testid')?.replace('area-nav-', '') ?? (b.textContent ?? '').trim());

describe('the Toolkit left panel', () => {
  it('orders Routines, Groups, Schedules, Templates, Writing, Docs, then Advanced', () => {
    expect(librarySections({ desktop: true }).map((s) => s.id)).toEqual(['routines', 'groups', 'schedules', 'templates', 'writing', 'docs', 'skills', 'memory', 'activity']);
    expect(librarySections({ desktop: true }).filter((s) => s.group === LIBRARY_ADVANCED).map((s) => s.id)).toEqual(['skills', 'memory', 'activity']);
  });
  it('keeps Schedules to the desktop app, as before', () => {
    expect(librarySections().map((s) => s.id)).toEqual(['routines', 'groups', 'templates', 'writing', 'docs', 'skills', 'memory', 'activity']);
  });
  it('shows the six first, and Advanced shut', () => {
    rail(librarySections({ desktop: true }), 'routines');
    expect(visible()).toEqual(['routines', 'groups', 'schedules', 'templates', 'writing', 'docs', 'Advanced']);
    expect(screen.getByText('Advanced').closest('button')!.getAttribute('aria-expanded')).toBe('false');
  });
  it('opens Advanced on a click, and remembers it', () => {
    const { unmount } = render(<QueryClientProvider client={new QueryClient()}><AreaRail title="Toolkit" sections={librarySections({ desktop: true })} active="routines" onSelect={() => {}} foldable={[LIBRARY_ADVANCED]} /></QueryClientProvider>);
    fireEvent.click(screen.getByText('Advanced'));
    expect(visible()).toEqual(['routines', 'groups', 'schedules', 'templates', 'writing', 'docs', 'Advanced', 'skills', 'memory', 'activity']);
    unmount();
    rail(librarySections({ desktop: true }), 'routines');
    expect(visible()).toContain('skills');
  });
  it('opens Advanced by itself when the section being shown is inside it', () => {
    rail(librarySections({ desktop: true }), 'memory');
    expect(visible()).toEqual(expect.arrayContaining(['skills', 'memory', 'activity']));
  });
  it('the old Library links still land on a section (skills, memory, activity exist)', () => {
    for (const id of ['skills', 'memory', 'activity', 'templates', 'docs', 'routines']) expect(librarySections({ desktop: true }).map((s) => s.id)).toContain(id);
  });
  it('Groups and Writing are tools you tune as you work, so they are here and not in Preferences', () => {
    expect(librarySections({ desktop: true }).map((s) => s.id)).toEqual(expect.arrayContaining(['groups', 'writing']));
    expect(preferencesSections(base).map((s) => s.id)).not.toContain('groups');
    expect(preferencesSections(base).map((s) => s.id)).not.toContain('writing');
  });
  it('everything you set once stays in Preferences (accounts, safety, devices, look and feel)', () => {
    expect(ids()).toEqual(expect.arrayContaining(['connectors', 'notifications', 'inbox', 'ai', 'privacy', 'phone', 'appearance', 'account']));
  });
});

describe('Preferences as an area', () => {
  it('has every setting the old dialog had, except Groups and Writing which are tools in the Toolkit now', () => {
    expect(ids()).toEqual(['appearance', 'updates', 'account', 'connectors', 'inbox', 'notifications', 'agents', 'ai', 'pet', 'privacy', 'dictation', 'phone', 'shortcuts']);
  });
  it('groups them as You, Inbox and mail, Agents and AI, Your pet, Privacy, and This Mac and devices', () => {
    const groups = [...new Set(preferencesSections(base).map((s) => s.group))];
    expect(groups).toEqual([PREF_GROUPS.you, PREF_GROUPS.mail, PREF_GROUPS.agents, PREF_GROUPS.pet, PREF_GROUPS.privacy, PREF_GROUPS.devices]);
  });
  it('puts the pet in the pet group, not in General (there is no General any more)', () => {
    expect(ids()).not.toContain('general');
    expect(preferencesSections(base).find((s) => s.id === 'pet')!.group).toBe(PREF_GROUPS.pet);
    expect(preferencesSections(base).find((s) => s.id === 'appearance')!.group).toBe(PREF_GROUPS.you);
  });
  it('shows no Admin group to someone who is not an admin', () => {
    expect(preferencesSections(base).some((s) => s.group === PREF_GROUPS.admin)).toBe(false);
  });
  it('an admin gets Server; a super admin on a shared Switchboard also gets Users, Teams, Hub and AI Providers', () => {
    expect(ids({ isAdmin: true })).toEqual([...ids(), 'server']);
    expect(ids({ isAdmin: true, isSuperAdmin: true })).toEqual([...ids(), 'users', 'teams', 'hub', 'runtimes', 'server']);
  });
  it('hides Users, Teams and Hub in the Mac app (the hub is the hosted Manager\'s), and keeps AI Providers and Server', () => {
    const mac = ids({ isAdmin: true, isSuperAdmin: true, desktop: true });
    expect(mac).not.toContain('users');
    expect(mac).not.toContain('teams');
    expect(mac).not.toContain('hub');
    expect(mac).toEqual(expect.arrayContaining(['runtimes', 'server']));
  });
  it('every section has a label, an icon, a hint and a group', () => {
    for (const s of preferencesSections({ ...base, isAdmin: true, isSuperAdmin: true })) {
      expect(s.label && s.icon && s.hint && s.group, s.id).toBeTruthy();
    }
  });
  it('Sign out is in Account and calls the handler', () => {
    const onSignOut = vi.fn();
    const account = preferencesSections({ ...base, onSignOut }).find((s) => s.id === 'account')!;
    render(<QueryClientProvider client={new QueryClient()}>{account.render()}</QueryClientProvider>);
    fireEvent.click(screen.getByTestId('pref-sign-out'));
    expect(onSignOut).toHaveBeenCalled();
  });
  it('Appearance holds the theme and the Inbox layout; the pet picker is on the pet page', () => {
    const q = (id: string) => preferencesSections(base).find((s) => s.id === id)!;
    const a = render(<QueryClientProvider client={new QueryClient()}>{q('appearance').render()}</QueryClientProvider>);
    expect(a.container.querySelector('[role=radiogroup][aria-label=Theme]')).toBeTruthy();
    expect(screen.getByTestId('simple-inbox-setting')).toBeTruthy();
    expect(screen.queryByTestId('pet-picker')).toBeNull();
    a.unmount();
    render(<QueryClientProvider client={new QueryClient()}>{q('pet').render()}</QueryClientProvider>);
    expect(screen.getByTestId('pet-picker')).toBeTruthy();
  });
  it('Inbox holds how mail opens, and choosing Plain text sets it', () => {
    const inbox = preferencesSections(base).find((s) => s.id === 'inbox')!;
    render(<QueryClientProvider client={new QueryClient()}>{inbox.render()}</QueryClientProvider>);
    expect(screen.getByTestId('mail-view-html').getAttribute('aria-checked')).toBe('true');
    fireEvent.click(screen.getByTestId('mail-view-plain'));
    expect(localStorage.getItem('dispatch.mail-view')).toBe('plain');
    expect(screen.getByTestId('mail-view-plain').getAttribute('aria-checked')).toBe('true');
  });
});

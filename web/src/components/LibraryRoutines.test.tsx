/**
 * @vitest-environment jsdom
 */
import { describe, expect, it } from 'vitest';
import { librarySections, preferencesSections, type PreferencesContext } from './Areas';

const ctx: PreferencesContext = { theme: 'dark', onThemeChange: () => {}, notificationsOn: false, onNotificationsChange: () => {}, onSignOut: () => {}, desktop: false, isAdmin: false, isSuperAdmin: false };

describe('Routines live in the Library', () => {
  it('is a Library section, on the phone too, and not in Preferences', () => {
    expect(librarySections().map((s) => s.id)).toContain('routines');
    expect(librarySections({ desktop: true }).map((s) => s.id)).toContain('routines');
    expect(preferencesSections(ctx).map((s) => s.id)).not.toContain('routines');
  });
});

import { useCallback, useEffect, useState } from 'react';

/**
 * Light, dark, or whatever the machine prefers.
 *
 * The app shipped with `class="dark"` hardcoded in index.html, so the palette
 * was a fact rather than a choice. The design tokens have carried a full light
 * palette all along, keyed on `html.dark`; nothing was using it.
 *
 * "System" is the default and is not the same as picking dark. Someone whose
 * machine switches at sunset expects the app to follow, and a stored "dark"
 * would silently stop that from working.
 */
export type ThemeChoice = 'light' | 'dark' | 'system';

const STORAGE_KEY = 'jcode-manager.theme';

/** Whether the OS is currently asking for a dark palette. */
function systemPrefersDark(): boolean {
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? true;
}

/** The palette a choice resolves to right now. */
export function resolveTheme(choice: ThemeChoice): 'light' | 'dark' {
  if (choice === 'system') return systemPrefersDark() ? 'dark' : 'light';
  return choice;
}

export function readThemeChoice(): ThemeChoice {
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored === 'light' || stored === 'dark' || stored === 'system') return stored;
  } catch {
    /* a browser refusing storage still gets a working app */
  }
  return 'system';
}

/**
 * Put the resolved palette on <html>.
 *
 * Exported so index.html's inline script and React apply it exactly the same
 * way. Two implementations would drift, and the difference would show up as a
 * flash of the wrong colour on load.
 */
export function applyTheme(choice: ThemeChoice): void {
  document.documentElement.classList.toggle('dark', resolveTheme(choice) === 'dark');
}

/**
 * The theme choice, applied and persisted.
 *
 * Also follows the OS while the choice is "system": a user who never opens this
 * menu still gets their machine's setting, including when it changes with the
 * time of day.
 */
export function useTheme(): [ThemeChoice, (choice: ThemeChoice) => void] {
  const [choice, setChoiceState] = useState<ThemeChoice>(readThemeChoice);

  useEffect(() => {
    applyTheme(choice);
    if (choice !== 'system') return;

    const media = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!media) return;
    const onChange = () => applyTheme('system');
    media.addEventListener('change', onChange);
    return () => media.removeEventListener('change', onChange);
  }, [choice]);

  const setChoice = useCallback((next: ThemeChoice) => {
    setChoiceState(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {
      /* the choice still applies for this session */
    }
  }, []);

  return [choice, setChoice];
}

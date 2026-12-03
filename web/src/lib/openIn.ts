import { useEffect, useState } from 'react';

/**
 * The desktop shell's "Open in" bridge (ROADMAP S6).
 *
 * Only the macOS app can launch local apps; a browser gets nothing, and the
 * menu items are simply absent there. The shell reports which of a fixed list
 * of apps are installed, and opens a folder in one of them by key: the page
 * never names a path to an executable.
 */
export const OPEN_IN_LABELS: Record<string, string> = {
  finder: 'Finder',
  vscode: 'VS Code',
  cursor: 'Cursor',
  zed: 'Zed',
  terminal: 'Terminal',
  iterm: 'iTerm',
  ghostty: 'Ghostty',
  warp: 'Warp',
};

export const OPEN_IN_ICONS: Record<string, string> = {
  finder: 'solar:folder-open-bold-duotone',
  vscode: 'solar:code-square-bold-duotone',
  cursor: 'solar:code-square-bold-duotone',
  zed: 'solar:code-square-bold-duotone',
  terminal: 'solar:command-bold-duotone',
  iterm: 'solar:command-bold-duotone',
  ghostty: 'solar:command-bold-duotone',
  warp: 'solar:command-bold-duotone',
};

type Handlers = {
  openPath?: { postMessage: (body: unknown) => void };
  openApps?: { postMessage: (body: unknown) => void };
};

function handlers(): Handlers | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: Handlers } }).webkit?.messageHandlers;
}

export function canOpenLocally(): boolean {
  return Boolean(handlers()?.openPath);
}

/** Open a folder in an app, or reveal it in Finder when `app` is omitted. */
export function openFolderIn(path: string, app?: string) {
  handlers()?.openPath?.postMessage(app ? { path, app } : { path });
}

/**
 * The installed "Open in" editors and terminals. Empty in a browser. Finder is
 * not offered: the folder chip opens the app's own file browser, which works
 * the same everywhere.
 */
export function useOpenInApps(): string[] {
  const [apps, setApps] = useState<string[]>(() => (canOpenLocally() ? readApps() : []));
  useEffect(() => {
    if (!canOpenLocally()) return;
    const update = () => setApps(readApps());
    window.addEventListener('openapps', update);
    handlers()?.openApps?.postMessage({});
    return () => window.removeEventListener('openapps', update);
  }, []);
  return apps;
}

const ORDER = ['vscode', 'cursor', 'zed', 'terminal', 'iterm', 'ghostty', 'warp'];

function readApps(): string[] {
  const raw = (window as unknown as { __openApps?: unknown }).__openApps;
  const list = Array.isArray(raw) ? raw.filter((a): a is string => typeof a === 'string' && a in OPEN_IN_LABELS) : [];
  return ORDER.filter((key) => list.includes(key));
}

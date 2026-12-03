import { afterEach } from 'vitest';
import { cleanup } from '@testing-library/react';
import { addCollection } from '@iconify/react';
// The Solar set as data, loaded from disk. @iconify/react otherwise fetches icon
// definitions from api.iconify.design on first render, which in tests means every
// icon renders as an empty <svg> until a network round-trip that never resolves
// under jsdom. Tests asserting that two states use different glyphs then passed
// or failed depending on which other tests ran first. Registering the collection
// up front makes icon markup synchronous, offline and deterministic.
import solar from '@iconify-json/solar/icons.json';

addCollection(solar as Parameters<typeof addCollection>[0]);

/**
 * jsdom under Vitest exposes a `localStorage` object with no working methods, so
 * anything reading a token from it throws. The app deliberately guards its
 * storage access in try/catch, which would silently turn every test into the
 * "no token" path and hide real failures. A minimal real implementation keeps the
 * tests honest.
 */
const store = new Map<string, string>();

// Methods are non-enumerable, matching a real Storage: Object.keys(localStorage)
// must list stored keys only, so a test can assert that nothing unexpected was
// persisted.
const storage = {} as Storage;
const define = (name: string, value: unknown) =>
  Object.defineProperty(storage, name, { value, enumerable: false, writable: true });

define('clear', () => {
  for (const key of Array.from(store.keys())) delete (storage as never as Record<string, unknown>)[key];
  store.clear();
});
define('getItem', (key: string) => (store.has(key) ? store.get(key)! : null));
define('key', (index: number) => Array.from(store.keys())[index] ?? null);
define('removeItem', (key: string) => {
  store.delete(key);
  delete (storage as never as Record<string, unknown>)[key];
});
define('setItem', (key: string, value: string) => {
  store.set(key, String(value));
  // Real Storage exposes keys as enumerable own properties.
  Object.defineProperty(storage, key, {
    value: String(value),
    enumerable: true,
    configurable: true,
    writable: true,
  });
});
Object.defineProperty(storage, 'length', {
  enumerable: false,
  get: () => store.size,
});

Object.defineProperty(window, 'localStorage', { value: storage, configurable: true });

/**
 * jsdom reports every element as zero-sized, because it does no layout. The
 * virtualized transcript asks the scroll container for its height and would
 * therefore render an empty window, making every transcript assertion fail for a
 * reason that does not exist in a real browser.
 *
 * Giving elements a plausible size lets the virtualizer behave as it does on a
 * real page. Real geometry is verified separately by the Playwright check.
 */
Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
  configurable: true,
  get(): number {
    return 800;
  },
});
Object.defineProperty(HTMLElement.prototype, 'offsetHeight', {
  configurable: true,
  get(): number {
    return 80;
  },
});
Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
  configurable: true,
  get(): number {
    return 1000;
  },
});
Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
  configurable: true,
  get(): number {
    return 2000;
  },
});
/**
 * jsdom has no matchMedia at all, so anything asking about the viewport throws.
 *
 * The stub answers "not compact", which is the desktop layout every existing
 * test was written against. A test that wants the phone layout calls
 * `setViewportWidth` and gets a real answer rather than a silent default, so a
 * responsive assertion cannot pass by accident on a query nobody implemented.
 */
let viewportWidth = 1280;

export function setViewportWidth(width: number): void {
  viewportWidth = width;
}

Object.defineProperty(window, 'matchMedia', {
  configurable: true,
  writable: true,
  value: (query: string): MediaQueryList => {
    // Only the max-width form the app actually uses is interpreted. Anything
    // else returns false rather than guessing, so a query this stub does not
    // understand shows up as a failing test instead of a plausible answer.
    const max = /\(max-width:\s*(\d+)px\)/.exec(query);
    const matches = max ? viewportWidth <= Number(max[1]) : false;
    return {
      matches,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    } as MediaQueryList;
  },
});

afterEach(() => {
  cleanup();
  store.clear();
  // Back to the desktop width, or one responsive test would silently change the
  // layout every test after it runs against.
  viewportWidth = 1280;
  // The selected session lives in the URL now, so the path is global state that
  // leaks between tests: one test selecting a session left the next one mounting
  // straight into that session's detail pane. Reset it like any other global.
  window.history.replaceState(null, '', '/');
});

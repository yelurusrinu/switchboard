import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '@equal-work/ui/tokens.css';
import './index.css';
import { App } from './App';
import { FloatingPet } from './components/FloatingPet';
import { applyPetIcon } from './lib/pet';
import { vouchWhenRunning } from './lib/phoneUpdate';
import { installDropGuard } from './lib/dropGuard';
import { installExternalOpen } from './lib/openExternal';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // A long model turn is not a failure, so retries stay conservative and
      // window refocus does not stampede the harness.
      retry: 1,
      refetchOnWindowFocus: false,
      staleTime: 5_000,
    },
  },
});

// Phone app: keep downloaded screens only if they stay up (lib/phoneUpdate.ts).
vouchWhenRunning();

// A file dropped where nothing takes it must not replace the app with the file (lib/dropGuard.ts).
installDropGuard();

// Windows app only: web links open in the person's browser (lib/openExternal.ts).
installExternalOpen();

// The favicon (and Dock icon) is your pet.
applyPetIcon();

// Pause decorative animation while the window is not in front (see
// .app-inactive in index.css).
{
  const sync = () =>
    document.documentElement.classList.toggle('app-inactive', document.hidden || !document.hasFocus());
  window.addEventListener('focus', sync);
  window.addEventListener('blur', sync);
  document.addEventListener('visibilitychange', sync);
  sync();
}

/*
 * Keystroke latency, measured in the real window: time from each keydown in a
 * text field to the next painted frame. Batched per field and posted to the
 * server log every 25 keys. Cheap (one rAF per key), and it is how "typing
 * is slow here" gets a number instead of a guess.
 */
{
  const batches = new Map<string, number[]>();
  window.addEventListener(
    'keydown',
    (e) => {
      const el = e.target as HTMLElement | null;
      if (!el || !(el.tagName === 'TEXTAREA' || el.tagName === 'INPUT')) return;
      const field = el.getAttribute('aria-label') || el.tagName.toLowerCase();
      const t0 = performance.now();
      requestAnimationFrame(() =>
        setTimeout(() => {
          const list = batches.get(field) ?? [];
          list.push(Math.round(performance.now() - t0));
          batches.set(field, list);
          if (list.length >= 25) {
            batches.set(field, []);
            void fetch('/api/v1/diagnostics/typing', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ field, samples: list, agent: navigator.userAgent.slice(0, 80) }),
            }).catch(() => undefined);
          }
        }, 0),
      );
    },
    true,
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      {/* The Mac app's floating pet panel loads this page with ?pet=1. */}
      {new URLSearchParams(window.location.search).has('pet') ? <FloatingPet /> : <App />}
    </QueryClientProvider>
  </StrictMode>,
);

/**
 * Whether the floating pet is up. The pet and the main window are two web views of the same app and
 * share local storage, so the pet writes the time every couple of seconds and the main window reads
 * it. A pet that is switched off, or was never there (a browser, a phone), writes nothing, so the
 * time goes stale and the main window knows it must show things itself.
 *
 * Used so a request that waits for your yes is shown in ONE place: the pet's bubble when the pet is
 * up, and the corner card (components/ApprovalsTray.tsx) only when it is not, so it is never missed.
 */

const KEY = 'dispatch.pet-alive';
export const BEAT_MS = 2_000;
/** Longer than a few missed beats: a busy page can be late without the pet being gone. */
export const STALE_MS = 7_000;

export function beatPetAlive(now = Date.now()) {
  try {
    localStorage.setItem(KEY, String(now));
  } catch {
    /* not kept */
  }
}

/** The pet stopped (closed or hidden): say so now, not after the stale wait. */
export function clearPetAlive() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* not kept */
  }
}

export function petIsAlive(now = Date.now()): boolean {
  try {
    const at = Number(localStorage.getItem(KEY) ?? 0);
    return at > 0 && now - at < STALE_MS;
  } catch {
    return false;
  }
}

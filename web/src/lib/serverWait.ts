import { needsExternalOpen } from './openExternal';

/**
 * Waiting for the server the Windows app starts itself.
 *
 * The Windows app opens its window and starts the Manager server at the same moment. The server is not listening until
 * it has opened its database and connected to jcode, a few seconds, so the first question the page asks (is a sign-in
 * needed) can land before anyone is there to answer it. Without a retry that one failure was kept, and the person saw
 * "The Manager backend is not reachable" on a perfectly healthy app until they pressed Retry.
 *
 * Only the Tauri app on Windows waits like this. A browser or the Mac app talking to a server that is down should say
 * so at once, as before.
 */
export const SERVER_WAIT_RETRIES = 40;
export const SERVER_WAIT_DELAY_MS = 500;

/** The `retry` option for the first server question: keep trying while the desktop server comes up, and `elsewhere` retries (what the caller did before) everywhere else. */
export function retryWhileServerStarts(failureCount: number, elsewhere = 0): boolean {
  return needsExternalOpen() ? failureCount < SERVER_WAIT_RETRIES : failureCount < elsewhere;
}

/** Half a second between tries in the Windows app, react-query's own backoff everywhere else. */
export function retryDelayWhileServerStarts(attempt: number): number {
  return needsExternalOpen() ? SERVER_WAIT_DELAY_MS : Math.min(1000 * 2 ** attempt, 30_000);
}

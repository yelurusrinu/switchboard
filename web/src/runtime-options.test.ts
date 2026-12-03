import { describe, expect, it } from 'vitest';
import { runtimeOptions } from './runtime-options';

/**
 * Which agents the new-session dialog offers.
 *
 * Tested here rather than only in a browser because the interesting cases are
 * machines this one is not. The bug this exists to prevent was exactly that:
 * the picker was gated on Claude Code being installed, so a machine with Codex
 * and no Claude Code offered no choice at all and Codex was unreachable.
 * Nothing caught it, and a browser check on a machine that has both never
 * could, because both branches render identically there.
 */
describe('the runtimes a machine can offer', () => {
  it('offers jcode alone when nothing else is installed', () => {
    const options = runtimeOptions({});
    expect(options.map((o) => o.label)).toEqual(['jcode']);
  });

  /**
   * The case the bug hid. Codex installed, Claude Code absent: there are two
   * runtimes to choose between, so the choice must be offered.
   */
  it('offers Codex even when Claude Code is missing', () => {
    const options = runtimeOptions({ codex: { available: true, loggedIn: true } });

    expect(options.map((o) => o.label)).toEqual(['jcode', 'Codex']);
    // And selectable, since the CLI is signed in.
    expect(options.find((o) => o.label === 'Codex')?.value).toBe('codex');
  });

  it('offers all three when all three are present', () => {
    const options = runtimeOptions({
      claude: { available: true, version: '2.1.252 (Claude Code)' },
      codex: { available: true, loggedIn: true, version: 'codex-cli 0.146.0' },
    });
    expect(options.map((o) => o.label)).toEqual(['jcode', 'Claude Code', 'Codex']);
  });

  /**
   * Installed but signed out is shown and not selectable, with the fix named.
   * An option that accepts a click and then fails inside a subprocess is worse
   * than one that says what to do.
   */
  it('shows a signed-out Codex without letting it be chosen', () => {
    const options = runtimeOptions({ codex: { available: true, loggedIn: false } });
    const codex = options.find((o) => o.label === 'Codex');

    expect(codex?.value).toBeNull();
    expect(codex?.hint).toMatch(/codex login/i);
  });

  /**
   * Each option carries its own runtime, which is what selects its brand mark.
   *
   * Two options naming the same runtime would render the same logo twice,
   * which is worse than the "CC" lettering this replaced: at least two letters
   * were unambiguous.
   */
  it('gives every option its own runtime, so no two share a mark', () => {
    const options = runtimeOptions({
      claude: { available: true, version: '2.1.252' },
      codex: { available: true, loggedIn: true },
    });
    const runtimes = options.map((o) => o.runtime);
    expect(runtimes).toEqual(['jcode', 'claude-code', 'codex']);
    expect(new Set(runtimes).size).toBe(runtimes.length);
  });
});

describe('the Terminal runtime', () => {
  it('is selectable, and says it is confined, when the server can confine it', () => {
    const option = runtimeOptions({
      terminal: { available: true, confinement: { available: true } },
    }).find((o) => o.runtime === 'terminal');
    expect(option?.value).toBe('terminal');
    expect(option?.hint).toMatch(/limited to your workspace/i);
  });

  it('is shown but not selectable when the server refuses it, with the reason', () => {
    const option = runtimeOptions({
      terminal: { available: false, reason: 'This server cannot confine a shell', confinement: { available: false } },
    }).find((o) => o.runtime === 'terminal');
    expect(option?.value).toBeNull();
    expect(option?.hint).toMatch(/cannot confine/);
  });

  it('is absent until the server has answered', () => {
    expect(runtimeOptions({}).some((o) => o.runtime === 'terminal')).toBe(false);
  });
});

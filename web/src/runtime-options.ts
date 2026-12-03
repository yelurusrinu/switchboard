import type { Runtime } from './lib/api';

/**
 * The runtimes to offer, and which of them can actually be chosen.
 *
 * `value: null` means "shown, not selectable", which is what a runtime whose
 * CLI is installed but not signed in gets: the option says what to do about it
 * rather than accepting a click and failing on the first turn.
 *
 * Modelled as a nullable value rather than cast around the Runtime union. An
 * earlier attempt used `as never` to force a third case in, which was the type
 * system reporting that the design was wrong rather than a nuisance to silence.
 */
export function runtimeOptions({
  claude,
  codex,
  terminal,
}: {
  claude?: { available?: boolean; version?: string };
  codex?: { available: boolean; version?: string; loggedIn?: boolean };
  terminal?: { available: boolean; reason?: string; confinement?: { available: boolean } };
}): { value: Runtime | null; label: string; hint: string; runtime: Runtime }[] {
  /**
   * jcode is always here. It is the runtime the Manager is built around and
   * the one it starts itself, so there is no state in which it is absent.
   */
  const options: { value: Runtime | null; label: string; hint: string; runtime: Runtime }[] = [
    {
      value: 'jcode',
      label: 'jcode',
      hint: 'Steering, queueing, insights',
      runtime: 'jcode',
    },
  ];

  /**
   * The others only when their CLI is on this machine.
   *
   * Claude Code used to be listed unconditionally, which was invisible because
   * the caller only rendered the picker when Claude Code was installed. Two
   * bugs concealing each other: fixing the caller alone would have started
   * offering a runtime that is not there.
   */
  if (claude?.available) {
    options.push({
      value: 'claude-code',
      label: 'Claude Code',
      hint: claude.version ? `CLI ${claude.version.split(' ')[0]}` : 'Claude Code CLI',
      runtime: 'claude-code',
    });
  }

  if (codex?.available) {
    const signedIn = codex.loggedIn !== false;
    options.push({
      // Selectable only once the CLI has credentials. Without them every turn
      // fails inside a subprocess whose stderr the user never sees, so the
      // option names the fix instead.
      value: signedIn ? 'codex' : null,
      label: 'Codex',
      hint: signedIn
        ? codex.version
          ? // The prefix is stripped at the source now (see codex.parseVersion),
            // but an older Manager still answers "codex-cli 0.146.0" and this
            // is the one place a stale server would show through.
            `CLI ${codex.version.replace(/^codex-cli\s*/, '')}`
          : 'Codex CLI'
        : 'Run `codex login` first',
      runtime: 'codex',
    });
  }

  /**
   * A plain shell, last because it is the one that is not an agent.
   *
   * Shown whenever the server answered about it; selectable only when the
   * server will actually open one. On a shared server that means the shell can
   * be confined to the workspace, and the hint says so, because "a terminal"
   * on a multi-user machine is a question about what it can reach.
   */
  if (terminal) {
    const confined = terminal.confinement?.available;
    options.push({
      value: terminal.available ? 'terminal' : null,
      label: 'Terminal',
      hint: !terminal.available
        ? terminal.reason ?? 'Not available on this server'
        : confined
          ? 'Shell, limited to your workspace'
          : 'Shell on this machine',
      runtime: 'terminal',
    });
  }

  return options;
}

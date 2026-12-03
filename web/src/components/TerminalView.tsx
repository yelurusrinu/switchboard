import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { Button, Modal, UIcon } from '@equal-work/ui';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { SessionTasks, useSessionTasks } from './Tasks';
import { api, tokenStore } from '../lib/api';
import { socketBase } from '../lib/server';

/**
 * A Terminal session: a real shell, drawn by xterm.js.
 *
 * Bytes go both ways over /ws/terminal/{id}: binary frames are raw PTY I/O,
 * text frames are control messages (resize from here, exit from the server).
 * The server replays recent scrollback on every attach, so a reload or a
 * dropped connection picks up the same screen instead of a blank one.
 *
 * The header says, in words, what the shell can reach. On a shared server
 * that is the point of the feature: a terminal limited to your workspace is
 * safe to hand out, and one that is not would be a different product.
 */
export function TerminalView({
  sessionId,
  title,
  workingDir,
  confined,
  mechanism,
  onBack,
  onInput,
  onClosed,
}: {
  sessionId: string;
  title: string;
  workingDir?: string;
  confined?: boolean;
  mechanism?: string;
  onBack?: () => void;
  /** The first keystroke keeps this terminal's preview tab open (T1, D3). */
  onInput?: () => void;
  onClosed?: () => void;
}) {
  const host = useRef<HTMLDivElement>(null);
  // A ref, so the socket effect does not reconnect when the callback changes.
  const onInputRef = useRef(onInput);
  onInputRef.current = onInput;
  const [state, setState] = useState<'connecting' | 'open' | 'reconnecting' | 'exited'>('connecting');
  const [closing, setClosing] = useState(false);
  // A terminal is a session like any other (ROADMAP T5): it can be renamed
  // and can carry tasks you add by hand.
  const queryClient = useQueryClient();
  const [renaming, setRenaming] = useState(false);
  const [draft, setDraft] = useState(title);
  const rename = useMutation({
    mutationFn: (next: string) => api.rename(sessionId, next),
    onSuccess: () => {
      setRenaming(false);
      void queryClient.invalidateQueries({ queryKey: ['sessions'] });
    },
  });
  const [showTasks, setShowTasks] = useState(false);
  const tasks = useSessionTasks(sessionId);
  const openTasks = (tasks.data?.items ?? []).filter((t) => t.status === 'open').length;

  useEffect(() => {
    const node = host.current;
    if (!node) return;
    const dark = document.documentElement.classList.contains('dark');
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      lineHeight: 1.2,
      scrollback: 5000,
      allowProposedApi: false,
      theme: dark
        ? { background: '#0f1419', foreground: '#d6dde6', cursor: '#5eead4', selectionBackground: '#334155' }
        : { background: '#fbfcfd', foreground: '#1f2933', cursor: '#0d9488', selectionBackground: '#cbd5e1' },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(node);
    fit.fit();
    term.focus();

    let socket: WebSocket | null = null;
    let disposed = false;
    let exited = false;
    let attempt = 0;
    let retry: number | undefined;
    const encoder = new TextEncoder();

    const sendSize = () => {
      if (socket?.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    const connect = () => {
      if (disposed) return;
      const token = tokenStore.get();
      const url = `${socketBase()}/ws/terminal/${encodeURIComponent(sessionId)}${
        token ? `?token=${encodeURIComponent(token)}` : ''
      }`;
      const ws = new WebSocket(url);
      ws.binaryType = 'arraybuffer';
      socket = ws;
      ws.onopen = () => {
        attempt = 0;
        // The server replays the scrollback on attach, so start from blank
        // rather than drawing it twice after a reconnect.
        term.reset();
        setState('open');
        sendSize();
      };
      ws.onmessage = (event) => {
        if (typeof event.data === 'string') {
          try {
            if (JSON.parse(event.data).type === 'exit') {
              exited = true;
              setState('exited');
              term.write('\r\n\x1b[2m[process exited]\x1b[0m\r\n');
            }
          } catch {
            /* not a control message */
          }
          return;
        }
        term.write(new Uint8Array(event.data as ArrayBuffer));
      };
      ws.onclose = (event) => {
        if (disposed || exited) return;
        // 404 on upgrade shows up as an abnormal close before open; the shell
        // is gone (Manager restarted), so stop rather than retry forever.
        if (event.code === 1006 && attempt > 3) {
          setState('exited');
          term.write('\r\n\x1b[2m[this terminal is no longer running]\x1b[0m\r\n');
          return;
        }
        setState('reconnecting');
        attempt += 1;
        retry = window.setTimeout(connect, Math.min(4000, 300 * attempt));
      };
    };
    connect();

    let engaged = false;
    const input = term.onData((data) => {
      if (!engaged) {
        engaged = true;
        onInputRef.current?.();
      }
      if (socket?.readyState === WebSocket.OPEN) socket.send(encoder.encode(data));
    });
    const binary = term.onBinary((data) => {
      if (socket?.readyState !== WebSocket.OPEN) return;
      const bytes = new Uint8Array(data.length);
      for (let i = 0; i < data.length; i += 1) bytes[i] = data.charCodeAt(i) & 0xff;
      socket.send(bytes);
    });
    const resized = term.onResize(sendSize);

    // Refit on any size change of the pane, not only the window: the side
    // panel opening or the sidebar collapsing changes it too.
    const observer = new ResizeObserver(() => {
      try {
        fit.fit();
      } catch {
        /* detached */
      }
    });
    observer.observe(node);

    return () => {
      disposed = true;
      window.clearTimeout(retry);
      observer.disconnect();
      input.dispose();
      binary.dispose();
      resized.dispose();
      socket?.close();
      term.dispose();
    };
  }, [sessionId]);

  const close = async () => {
    setClosing(true);
    try {
      await api.closeTerminal(sessionId);
      onClosed?.();
    } finally {
      setClosing(false);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col" data-session-id={sessionId} data-testid="terminal-view">
      <header className="relative z-10 flex items-center gap-3 border-b border-border/70 py-3 pl-5 pr-7 pt-2">
        {onBack && (
          <button type="button" onClick={onBack} aria-label="Back to sessions" className="text-fg-muted hover:text-fg">
            <UIcon name="solar:alt-arrow-left-linear" size={18} />
          </button>
        )}
        <UIcon name="solar:programming-bold-duotone" size={18} className="shrink-0 text-fg-muted" aria-hidden />
        <div className="min-w-0 flex-1">
          {renaming ? (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                const next = draft.trim();
                if (next && next !== title) rename.mutate(next);
                else setRenaming(false);
              }}
            >
              <input
                autoFocus
                aria-label="Terminal name"
                value={draft}
                onChange={(event) => setDraft(event.target.value)}
                onBlur={() => setRenaming(false)}
                onKeyDown={(event) => event.key === 'Escape' && setRenaming(false)}
                className="w-full max-w-sm rounded border border-border bg-bg-subtle px-1.5 py-0.5 text-sm font-semibold text-fg focus:outline-none"
              />
            </form>
          ) : (
            <h2
              className="cursor-text truncate text-sm font-semibold text-fg"
              title="Click to rename"
              onClick={() => {
                setDraft(title);
                setRenaming(true);
              }}
            >
              {title}
            </h2>
          )}
          {rename.isError && <p className="text-[11px] text-danger">{(rename.error as Error).message}</p>}
          <p className="truncate font-mono text-[11px] text-fg-subtle" title={workingDir}>
            {workingDir}
          </p>
        </div>
        <span
          className={[
            'inline-flex shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-[12px]',
            confined ? 'border-success/40 text-success' : 'border-warning/40 text-warning',
          ].join(' ')}
          title={
            confined
              ? `Enforced by ${mechanism}: files outside your workspace do not exist for this shell.`
              : 'Not sandboxed: this shell can reach anything your account can. Only allowed in the single-user desktop app.'
          }
        >
          <UIcon name={confined ? 'solar:shield-check-bold-duotone' : 'solar:shield-warning-bold-duotone'} size={13} aria-hidden />
          {confined ? 'Limited to your workspace' : 'Not sandboxed'}
        </span>
        {state !== 'open' && state !== 'exited' && (
          <span className="shrink-0 text-[12px] text-fg-muted">{state === 'connecting' ? 'Connecting…' : 'Reconnecting…'}</span>
        )}
        <Button size="sm" variant="ghost" onClick={() => setShowTasks(true)} aria-label="Tasks">
          <UIcon name="solar:clipboard-check-bold-duotone" size={14} aria-hidden />
          Tasks{openTasks > 0 ? ` ${openTasks}` : ''}
        </Button>
        <Button size="sm" variant="ghost" onClick={close} disabled={closing}>
          {state === 'exited' ? 'Remove' : 'Close terminal'}
        </Button>
      </header>
      <Modal open={showTasks} onClose={() => setShowTasks(false)} title={`Tasks · ${title}`}>
        <SessionTasks sessionId={sessionId} />
      </Modal>
      <div className="min-h-0 flex-1 bg-[#fbfcfd] p-2 dark:bg-[#0f1419]">
        <div ref={host} className="h-full w-full" aria-label="Terminal" />
      </div>
    </div>
  );
}

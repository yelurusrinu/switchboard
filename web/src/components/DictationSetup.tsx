import { Button, InlineBanner, UIcon } from '@equal-work/ui';
import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type SpeechSetup } from '../lib/api';

export function useFnKey() {
  const queryClient = useQueryClient();
  const state = useQuery({ queryKey: ['fn-key'], queryFn: api.fnKey, retry: false, staleTime: 30_000 });
  const free = useMutation({ mutationFn: api.fnKeyFree, onSuccess: (s) => queryClient.setQueryData(['fn-key'], s) });
  const reset = useMutation({ mutationFn: api.fnKeyReset, onSuccess: (s) => queryClient.setQueryData(['fn-key'], s) });
  return { state, free, reset };
}

/** The Fn key line: macOS opens its emoji picker when Fn is held, unless told not to. */
function FnKeyRow() {
  const { state, free, reset } = useFnKey();
  const s = state.data;
  if (!s || !s.supported) return null;
  return (
    <div className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4" data-testid="fn-key">
      <p className="mb-1 flex items-center gap-2 text-[13px] font-medium text-fg">
        <span className={`h-2 w-2 rounded-full ${s.conflict ? 'bg-warning' : 'bg-success'}`} />
        Fn key: {s.conflict ? 'macOS also reacts to it' : 'free for dictation'}
      </p>
      <p className="text-[12.5px] leading-relaxed text-fg-muted">
        {s.conflict
          ? `When you hold Fn, macOS also does its own thing: ${s.action.toLowerCase()}. Set "Press the globe key to" to Do nothing so Fn is only for dictation.`
          : 'macOS does nothing when you press Fn, so holding it only dictates.'}
      </p>
      <div className="mt-2 flex gap-2">
        {s.conflict && (
          <Button size="sm" variant="primary" onClick={() => free.mutate()} disabled={free.isPending} data-testid="fn-free">
            {free.isPending ? 'Changing…' : 'Stop the emoji picker'}
          </Button>
        )}
        {!s.conflict && (
          <Button size="sm" variant="ghost" onClick={() => reset.mutate()} disabled={reset.isPending} data-testid="fn-reset">
            Put it back as macOS had it
          </Button>
        )}
      </div>
      {(free.error || reset.error) && <p className="mt-2 text-[12px] text-danger" role="alert">{((free.error ?? reset.error) as Error).message}</p>}
    </div>
  );
}

/**
 * Dictation, set up for you on first run (the Mac app only).
 *
 * The app carries the speech engine; the server fetches the speech model
 * (about 550 MB) and ffmpeg when the Mac has none, then starts the engine on
 * this Mac. This is its progress: a quiet strip while it works, a plain
 * message with Try again when something fails, nothing once it is ready.
 */

const SKIP_KEY = 'dispatch.dictation-setup-skipped';

function mb(n: number) {
  return `${Math.round(n / 1_000_000)} MB`;
}

export function useSpeechSetup() {
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: ['speech-setup'],
    queryFn: api.speechSetup,
    retry: false,
    // Fast while it works, slow once it is done.
    refetchInterval: (q) => (q.state.data?.busy ? 1500 : q.state.data?.ready ? false : 8000),
  });
  const start = useMutation({
    mutationFn: api.speechSetupStart,
    onSuccess: (s) => queryClient.setQueryData(['speech-setup'], s),
  });
  return { status, start };
}

/** What is done and what is being fetched, as short lines. */
export function SetupParts({ s }: { s: SpeechSetup }) {
  return (
    <ul className="space-y-1.5" data-testid="dictation-parts">
      {s.parts.map((p) => (
        <li key={p.id} className="flex items-center gap-2 text-[12.5px]" data-state={p.state}>
          <UIcon
            name={p.state === 'ready' ? 'solar:check-circle-bold' : p.state === 'error' ? 'solar:danger-triangle-bold' : p.state === 'working' ? 'solar:download-minimalistic-bold' : 'solar:clock-circle-linear'}
            size={15}
            className={p.state === 'ready' ? 'text-success' : p.state === 'error' ? 'text-danger' : 'text-fg-subtle'}
            aria-hidden
          />
          <span className="text-fg">{p.label}</span>
          <span className="ml-auto text-fg-subtle">
            {p.state === 'working' && p.total ? `${mb(p.done ?? 0)} of ${mb(p.total)}` : p.state === 'ready' ? p.note : p.state === 'error' ? p.note : ''}
          </span>
        </li>
      ))}
    </ul>
  );
}

/** The strip in the main shell while dictation is being set up (or failed). */
export function DictationSetupBanner() {
  const { status, start } = useSpeechSetup();
  const [skipped, setSkipped] = useState(() => {
    try {
      return window.localStorage.getItem(SKIP_KEY) === '1';
    } catch {
      return false;
    }
  });
  // The server starts the setup at launch; this only asks if it is idle (an
  // older run was skipped, or the server was started without it).
  const asked = useRef(false);
  const s = status.data;
  useEffect(() => {
    if (!s || asked.current || skipped) return;
    if (s.offered && !s.ready && !s.busy && !s.error) {
      asked.current = true;
      start.mutate();
    }
  }, [s, skipped, start]);
  if (!s || !s.offered || s.ready || skipped) return null;
  const working = s.parts.find((p) => p.state === 'working');
  const total = working?.total ?? 0;
  const failed = !!s.error && !s.busy;
  return (
    <InlineBanner
      className="mx-[6px] mt-[6px] shrink-0"
      icon={<UIcon name={failed ? 'solar:danger-triangle-bold' : 'solar:microphone-3-bold'} size={15} className={failed ? 'text-warning' : 'text-fg-muted'} aria-hidden />}
      message={
        failed ? (
          `Dictation could not be set up: ${s.error}`
        ) : working && total ? (
          `Setting up dictation: downloading ${working.id === 'model' ? 'the speech model' : 'a helper'}, ${Math.round(((working.done ?? 0) / total) * 100)}% (${mb(working.done ?? 0)} of ${mb(total)}). You can keep working.`
        ) : (
          'Setting up dictation… You can keep working.'
        )
      }
      action={
        <div className="flex items-center gap-1">
          {failed && (
            <Button size="sm" variant="ghost" onClick={() => start.mutate()} disabled={start.isPending} data-testid="dictation-retry">
              Try again
            </Button>
          )}
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              try {
                window.localStorage.setItem(SKIP_KEY, '1');
              } catch {
                /* not kept */
              }
              setSkipped(true);
            }}
          >
            Not now
          </Button>
        </div>
      }
    />
  );
}

/** Preferences → Dictation: what is installed, and a way to redo it. */
export function DictationSection() {
  const { status, start } = useSpeechSetup();
  const s = status.data;
  return (
    <div className="space-y-4" data-testid="dictation-section">
      <p className="text-[13px] leading-relaxed text-fg-muted">
        Talk instead of typing: hold Fn in any app, or press the microphone in a message box. Switchboard carries its own speech engine and fetches the
        speech model once. Your voice is turned into text on this Mac and never leaves it.
      </p>
      {!s ? (
        <p className="text-[12.5px] text-fg-subtle">{status.isError ? 'Dictation is set up in the Mac app.' : 'Checking…'}</p>
      ) : (
        <>
          <div className="rounded-xl border border-border/70 bg-bg-subtle/40 p-4">
            <p className="mb-2 flex items-center gap-2 text-[13px] font-medium text-fg">
              <span className={`h-2 w-2 rounded-full ${s.ready ? 'bg-success' : s.error ? 'bg-danger' : 'bg-warning'}`} />
              {s.ready ? 'Ready' : s.busy ? 'Setting up…' : s.error ? 'Not working' : 'Not set up yet'}
            </p>
            <SetupParts s={s} />
            {s.error && <p className="mt-2 text-[12px] text-danger" role="alert">{s.error}</p>}
          </div>
          {!s.ready && !s.busy && s.offered && (
            <Button size="sm" variant="primary" onClick={() => start.mutate()} disabled={start.isPending} data-testid="dictation-setup">
              {s.error ? 'Try again' : 'Set up dictation'}
            </Button>
          )}
          {!s.offered && !s.ready && (
            <p className="text-[12px] text-fg-subtle">This Mac can't run the bundled speech engine (it needs Apple silicon). Run a Whisper server on 127.0.0.1:2022 to use dictation.</p>
          )}
          <FnKeyRow />
          <p className="text-[12px] leading-relaxed text-fg-subtle">
            To dictate with the Fn key in other apps, macOS also asks for Microphone and Accessibility access. Turn Switchboard on under System Settings, Privacy &amp; Security, then reopen the app.
          </p>
        </>
      )}
    </div>
  );
}

const FN_SKIP_KEY = 'dispatch.fn-key-prompt-skipped';

/** Once dictation works: if holding Fn would also open macOS's emoji picker, offer to stop that. */
export function FnKeyBanner() {
  const { status } = useSpeechSetup();
  const { state, free } = useFnKey();
  const [skipped, setSkipped] = useState(() => {
    try {
      return window.localStorage.getItem(FN_SKIP_KEY) === '1';
    } catch {
      return false;
    }
  });
  const s = state.data;
  if (skipped || !status.data?.ready || !s?.supported || !s.conflict) return null;
  return (
    <InlineBanner
      className="mx-[6px] mt-[6px] shrink-0"
      icon={<UIcon name="solar:keyboard-bold" size={15} className="text-fg-muted" aria-hidden />}
      message={`Holding Fn to dictate also makes macOS ${s.action.toLowerCase().replace('opens', 'open').replace('changes', 'change').replace('starts', 'start')}. Stop that so Fn is only for dictation?`}
      action={
        <div className="flex items-center gap-1">
          <Button size="sm" variant="ghost" onClick={() => free.mutate()} disabled={free.isPending} data-testid="fn-banner-free">
            {free.isPending ? 'Changing…' : 'Stop it'}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              try {
                window.localStorage.setItem(FN_SKIP_KEY, '1');
              } catch {
                /* not kept */
              }
              setSkipped(true);
            }}
          >
            Not now
          </Button>
        </div>
      }
    />
  );
}

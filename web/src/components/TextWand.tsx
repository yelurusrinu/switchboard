import { useEffect, useRef, useState, type Dispatch, type RefObject, type SetStateAction } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { applyPick, pickOf, type TextPick } from '../lib/textSelection';
import { api } from '../lib/api';
import { useGeneration } from '../lib/backgroundGenerate';
import { replacePicked, selectionOf, type MailSelection } from '../lib/mailSelection';

/**
 * The magic wand for a plain text box (the same control as the email box's, see
 * Inbox.tsx MagicWand): nothing typed writes a message, typed text is rewritten the way
 * the person would say it, and a selection rewrites only that passage and puts it back
 * where it was. While it writes the wand is the stop button.
 *
 * `ask` is the one thing a box supplies: it sends what to write from (the whole message,
 * and the selection if any) to the right place and returns the text. Nothing is ever sent
 * to anyone: the result lands in the box for the person to read.
 */

export type WandAsk = (input: { current: string; selection?: string; signal: AbortSignal }) => Promise<string>;

export function useTextWand({
  boxRef,
  value,
  read,
  setValue,
  ask,
}: {
  boxRef: RefObject<HTMLTextAreaElement | null>;
  /** The text, for a box that re-renders as you type. */
  value?: string;
  /** The text right now, for a box that does not (the session message box is uncontrolled). */
  read?: () => string;
  setValue: Dispatch<SetStateAction<string>> | ((v: string) => void);
  ask: WandAsk;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState(false);
  const abort = useRef<AbortController | null>(null);
  const now = () => (read ? read() : boxRef.current?.value ?? value ?? '');
  // The label follows what is in the box without re-rendering the screen on each key: it is
  // looked at when the box changes (input) or the selection moves.
  const [hasText, setHasText] = useState(() => !!(value ?? '').trim());
  const seen = useRef({ sel: false, has: !!(value ?? '').trim() });

  // Whether something is selected, and whether anything is typed (for the wand's label), read as
  // they change. Listened for on the document, not on the box: a screen can show its message box
  // some time after this hook first runs (the session screen loads first), and a listener tied to
  // a box that was not there yet would never hear anything.
  useEffect(() => {
    // Never set state inside the event itself: this listens in the capture phase, before React has
    // handled the same keystroke, and a re-render then puts a controlled box's old text back and
    // the letter is lost. So the look is taken a moment later, once React is done with the event.
    let later = 0;
    const read = () => {
      const el = boxRef.current;
      if (!el) return;
      // Only touch state when the answer changed: a keystroke must not cost the screen a render.
      const sel = !!pickOf(el);
      const has = !!el.value.trim();
      if (sel !== seen.current.sel) {
        seen.current.sel = sel;
        setSelected(sel);
      }
      if (has !== seen.current.has) {
        seen.current.has = has;
        setHasText(has);
      }
    };
    const look = () => {
      window.clearTimeout(later);
      later = window.setTimeout(read, 0);
    };
    read();
    document.addEventListener('selectionchange', look);
    document.addEventListener('input', look, true);
    document.addEventListener('keyup', look, true);
    document.addEventListener('mouseup', look, true);
    return () => {
      document.removeEventListener('selectionchange', look);
      document.removeEventListener('input', look, true);
      document.removeEventListener('keyup', look, true);
      document.removeEventListener('mouseup', look, true);
      window.clearTimeout(later);
    };
  }, [boxRef]);
  useEffect(() => () => abort.current?.abort(), []);

  const stop = () => abort.current?.abort();
  const run = async () => {
    if (busy) return stop();
    const el = boxRef.current;
    // Read live at the press, never a stale value: deselecting a moment ago means the whole message.
    const pick: TextPick | null = pickOf(el);
    const current = now();
    const ctl = new AbortController();
    abort.current = ctl;
    setBusy(true);
    setError(null);
    try {
      const text = (await ask({ current, selection: pick?.text, signal: ctl.signal })).trim();
      if (ctl.signal.aborted || !text) return;
      if (pick) {
        // Back where it was; if the words moved or went, the message is left alone and it says so.
        const out = applyPick(now(), pick, text);
        if (!out) return setError('The text you selected changed while it was being rewritten, so nothing was changed.');
        setValue(out.value);
        window.setTimeout(() => {
          boxRef.current?.focus();
          boxRef.current?.setSelectionRange(out.caret, out.caret);
        }, 0);
      } else {
        setValue(text);
      }
    } catch (e) {
      if (!ctl.signal.aborted) setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (abort.current === ctl) abort.current = null;
      setBusy(false);
    }
  };
  const mode = busy ? 'busy' : selected ? 'selection' : hasText ? 'message' : 'write';
  return { run, stop, busy, error, mode } as const;
}

const LABEL: Record<string, string> = {
  busy: 'Stop writing',
  selection: 'Rewrite selection',
  message: 'Rewrite message',
  write: 'Write a message',
};
const TITLE: Record<string, string> = {
  busy: 'Stop writing',
  selection: 'Rewrite the selected text the way you would say it',
  message: 'Rewrite your message the way you would say it',
  write: 'Write a message for you to read and edit. Nothing is sent.',
};

/** What the button needs from either hook. */
export interface WandState {
  run: () => void | Promise<void>;
  busy: boolean;
  mode: string;
}

/** The short word beside the icon in the inline form. */
const INLINE_LABEL: Record<string, string> = { busy: 'Stop', selection: 'Rewrite selection', message: 'Rewrite', write: 'Write' };

export function TextWandButton({ wand, className = '', testId = 'text-wand', inline = false }: { wand: WandState; className?: string; testId?: string; inline?: boolean }) {
  if (inline) {
    // In a toolbar, beside Dictate: the same look (icon and a word, no circle).
    return (
      <button
        type="button"
        // Mouse down would take the focus (and the selection) from the box first.
        onMouseDown={(e) => e.preventDefault()}
        onClick={wand.run}
        title={TITLE[wand.mode]}
        aria-label={LABEL[wand.mode]}
        data-testid={testId}
        data-mode={wand.mode}
        className={`flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-[12.5px] font-medium transition-colors ${wand.busy ? 'bg-brand-500/15 text-brand-400' : 'text-brand-400 hover:bg-brand-500/10'} ${className}`}
      >
        {wand.busy ? <Spinner size="sm" /> : <UIcon name="solar:magic-stick-3-bold-duotone" size={15} aria-hidden />}
        <span>{INLINE_LABEL[wand.mode]}</span>
      </button>
    );
  }
  return (
    <button
      type="button"
      // Mouse down would take the focus (and the selection) from the box first.
      onMouseDown={(e) => e.preventDefault()}
      onClick={wand.run}
      title={TITLE[wand.mode]}
      aria-label={LABEL[wand.mode]}
      data-testid={testId}
      data-mode={wand.mode}
      className={`grid h-7 w-7 shrink-0 place-items-center rounded-full border text-brand-500 shadow-sm transition-colors ${wand.busy ? 'border-brand-500/60 bg-brand-500/15' : 'border-border/70 bg-bg-elevated/90 hover:border-brand-500/60 hover:bg-brand-500/10'} ${className}`}
    >
      {wand.busy ? <Spinner size="sm" /> : <UIcon name="solar:magic-stick-3-bold-duotone" size={15} aria-hidden />}
    </button>
  );
}

/** A small line under a box when the wand could not do it (never an alert: the message is untouched). */
export function WandError({ error }: { error: string | null }) {
  if (!error) return null;
  return (
    <p className="px-2 pt-1 text-[11.5px] text-danger" role="status" data-testid="text-wand-error">
      {error}
    </p>
  );
}

/**
 * The wand for the inbox reply boxes (Slack, Teams, GitHub, Freshdesk). Same behaviour, but it
 * keeps what Generate always had: the writing carries on when you look at another message,
 * and the text is waiting in that message's box when you come back (lib/backgroundGenerate).
 * Typed text is rewritten from the thread, a selection rewrites only that passage, and the
 * result is a draft in the box: nothing is sent.
 */
export function useInboxWand({
  itemId,
  boxRef,
  text,
  setText,
  extra,
}: {
  itemId: string;
  boxRef: RefObject<HTMLTextAreaElement | null>;
  text: string;
  setText: (v: string | ((cur: string) => string)) => void;
  /** Extra to say about the message (the Freshdesk private note, for instance). */
  extra?: { hint?: string };
}) {
  const ctx = useRef<{ pick: TextPick | null; before: string } | null>(null);
  const textNow = useRef(text);
  textNow.current = text;
  const [selected, setSelected] = useState(false);
  // Same reason as above: on the document, so a box that appears later is still heard.
  useEffect(() => {
    const look = () => setSelected(!!pickOf(boxRef.current));
    document.addEventListener('selectionchange', look);
    document.addEventListener('keyup', look, true);
    document.addEventListener('mouseup', look, true);
    return () => {
      document.removeEventListener('selectionchange', look);
      document.removeEventListener('keyup', look, true);
      document.removeEventListener('mouseup', look, true);
    };
  }, [boxRef]);
  // The message as it should be once the rewrite `t` has arrived.
  const landed = (t: string, current: string): string => {
    const c = ctx.current;
    if (!c?.pick) return t;
    return applyPick(current, c.pick, t)?.value ?? current;
  };
  const generate = useGeneration(
    itemId,
    (signal) => {
      const typed = textNow.current;
      const pick = typed.trim() ? pickOf(boxRef.current) : null;
      ctx.current = typed.trim() ? { pick, before: typed } : null;
      return api.inboxCompose(
        itemId,
        'reply',
        { hint: extra?.hint, current: typed.trim() || undefined, selection: pick?.text },
        signal,
      );
    },
    (t) => ({ text: landed(t, ctx.current?.before ?? textNow.current) }),
    (t) => {
      const next = landed(t, textNow.current);
      setText(next);
      ctx.current = null;
    },
  );
  const mode = generate.isPending ? 'busy' : selected ? 'selection' : text.trim() ? 'message' : 'write';
  return {
    run: () => (generate.isPending ? generate.cancel() : generate.mutate()),
    stop: generate.cancel,
    busy: generate.isPending,
    error: generate.error ? generate.error.message : null,
    mode,
    generate,
  } as const;
}

/**
 * The wand for a rich email body that has no thread to read (New email). Typed text is rewritten
 * the way the person would send it, and a selection rewrites only that passage and puts it back
 * where it was in the editor. The signature is never sent to the writer and never rewritten:
 * `body` is the text without it, and `put` puts a whole new body back in front of it.
 *
 * `ask` does the call; this holds the selection, the busy state, and where the result lands.
 */
export function useRichWand({
  editorBox,
  body,
  putBody,
  ask,
}: {
  editorBox: RefObject<HTMLDivElement | null>;
  /** The typed text without the signature. */
  body: () => string;
  /** Replace the whole body (the signature stays after it). */
  putBody: (text: string) => void;
  ask: (input: { current: string; selection?: string; signal: AbortSignal }) => Promise<string>;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState(false);
  const [hasText, setHasText] = useState(false);
  const abort = useRef<AbortController | null>(null);
  useEffect(() => {
    const look = () => {
      setSelected(!!selectionOf(editorBox.current));
      setHasText(!!body().trim());
    };
    look();
    const t = window.setInterval(look, 300);
    document.addEventListener('selectionchange', look);
    return () => {
      window.clearInterval(t);
      document.removeEventListener('selectionchange', look);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editorBox]);
  useEffect(() => () => abort.current?.abort(), []);
  const run = async () => {
    if (busy) return abort.current?.abort();
    // Read live at the press, never from the last look.
    const pick: MailSelection | null = selectionOf(editorBox.current);
    const current = body();
    const ctl = new AbortController();
    abort.current = ctl;
    setBusy(true);
    setError(null);
    try {
      const text = (await ask({ current, selection: pick?.text, signal: ctl.signal })).trim();
      if (ctl.signal.aborted || !text) return;
      if (pick) {
        if (!replacePicked(editorBox.current, pick, text)) setError('The text you selected changed while it was being rewritten, so nothing was changed.');
      } else {
        putBody(text);
      }
    } catch (e) {
      if (!ctl.signal.aborted) setError(e instanceof Error ? e.message : String(e));
    } finally {
      if (abort.current === ctl) abort.current = null;
      setBusy(false);
    }
  };
  const mode = busy ? 'busy' : selected ? 'selection' : hasText ? 'message' : 'write';
  return { run, stop: () => abort.current?.abort(), busy, error, mode } as const;
}

/**
 * The wand for a box that is not in a session yet (home, new project, first prompt, hand over,
 * the assistant chat). There is no conversation to read, so it works on what is typed: the whole
 * text, or only the selected passage. `about` is a few words on what the box is for.
 */
export function usePromptWand({
  boxRef,
  value,
  read,
  setValue,
  about,
}: {
  boxRef: RefObject<HTMLTextAreaElement | null>;
  /** The text, for a box that re-renders as you type. */
  value?: string;
  /** The text right now, for a box that does not re-render as you type (an uncontrolled one). */
  read?: () => string;
  setValue: Dispatch<SetStateAction<string>> | ((v: string) => void);
  about: string;
}) {
  return useTextWand({
    boxRef,
    value,
    read,
    setValue,
    ask: async ({ current, selection, signal }) => {
      if (!current.trim()) throw new Error('Type a few words first, then tap the wand to have them written out.');
      return (await api.promptCompose({ current, selection, about }, signal)).text;
    },
  });
}

/**
 * A reply you started on an Inbox message, kept while you look at other
 * messages (and across a reload): whether the reply or forward box was open,
 * what you wrote, who it goes to. Coming back to the message opens it as you
 * left it. Sending or discarding clears it. Kept on this Mac only
 * (localStorage), for two weeks.
 */
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react';

export interface InboxReplyDraft {
  /** Email: the box that was open. */
  mode?: 'reply' | 'forward';
  /** Email: a saved action being run in it. */
  actionId?: string;
  /** Email: the body as the editor holds it (HTML). */
  html?: string;
  to?: string[];
  cc?: string[];
  hint?: string;
  /** Email: the earlier emails were left out of the reply on purpose (the default is with them). */
  noTrail?: boolean;
  /** Email: the text Generate wrote (to learn from your edits). */
  generated?: string;
  /** Chat (Slack, Teams, GitHub): the message text. */
  text?: string;
  at: number;
}

const PREFIX = 'dispatch.reply-draft.';
const MAX_AGE = 14 * 24 * 3600_000;

export function readReplyDraft(itemId: string): InboxReplyDraft | null {
  try {
    const raw = window.localStorage.getItem(PREFIX + itemId);
    if (!raw) return null;
    const d = JSON.parse(raw) as InboxReplyDraft;
    if (!d || typeof d.at !== 'number' || Date.now() - d.at > MAX_AGE) {
      window.localStorage.removeItem(PREFIX + itemId);
      return null;
    }
    return d;
  } catch {
    return null;
  }
}

/** Merge into the item's draft; an empty draft (nothing open, nothing written) is removed. */
export function writeReplyDraft(itemId: string, patch: Partial<InboxReplyDraft>): void {
  try {
    const next: InboxReplyDraft = { ...(readReplyDraft(itemId) ?? {}), ...patch, at: Date.now() };
    const empty = !next.mode && !next.text?.trim();
    if (empty) window.localStorage.removeItem(PREFIX + itemId);
    else window.localStorage.setItem(PREFIX + itemId, JSON.stringify(next));
    window.dispatchEvent(new CustomEvent(REPLY_DRAFT_EVENT, { detail: itemId }));
  } catch {
    /* out of quota: the open box still works */
  }
}

export function clearReplyDraft(itemId: string): void {
  try {
    window.localStorage.removeItem(PREFIX + itemId);
    window.dispatchEvent(new CustomEvent(REPLY_DRAFT_EVENT, { detail: itemId }));
  } catch {
    /* nothing kept */
  }
}

/** Items with a reply in progress (for a mark in the list). */
export function replyDraftIds(): Set<string> {
  const out = new Set<string>();
  try {
    for (let i = 0; i < window.localStorage.length; i++) {
      const k = window.localStorage.key(i);
      if (k?.startsWith(PREFIX)) out.add(k.slice(PREFIX.length));
    }
  } catch {
    /* none */
  }
  return out;
}

export const REPLY_DRAFT_EVENT = 'dispatch:reply-draft';

/** Has this message a reply written in progress (for the list's mark)? */
export function useHasReplyDraft(itemId: string): boolean {
  const written = () => {
    const d = readReplyDraft(itemId);
    return !!(d && (d.text?.trim() || d.html));
  };
  const [has, setHas] = useState(written);
  useEffect(() => {
    setHas(written());
    const on = (e: Event) => {
      if ((e as CustomEvent<string>).detail === itemId) setHas(written());
    };
    window.addEventListener(REPLY_DRAFT_EVENT, on);
    return () => window.removeEventListener(REPLY_DRAFT_EVENT, on);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [itemId]);
  return has;
}

/**
 * A chat reply box's text (Slack, Teams, GitHub), kept with its message:
 * use like useState(''). Emptying it (sent, cleared) forgets it.
 */
export const RESTORE_TEXT_EVENT = 'inbox:restore-text';

/** Undone: put the words back in the box (open or not, it keeps them too). */
export function restoreKeptText(itemId: string, text: string) {
  writeReplyDraft(itemId, { text });
  window.dispatchEvent(new CustomEvent(RESTORE_TEXT_EVENT, { detail: { id: itemId, text } }));
}

export function useKeptText(itemId: string): [string, Dispatch<SetStateAction<string>>] {
  const [text, setText] = useState(() => readReplyDraft(itemId)?.text ?? '');
  // Undo on a sent reply: the words come back into the box.
  useEffect(() => {
    const on = (e: Event) => {
      const d = (e as CustomEvent<{ id: string; text: string }>).detail;
      if (d.id === itemId) setText((cur) => cur || d.text);
    };
    window.addEventListener(RESTORE_TEXT_EVENT, on);
    return () => window.removeEventListener(RESTORE_TEXT_EVENT, on);
  }, [itemId]);
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    const t = window.setTimeout(() => writeReplyDraft(itemId, { text: text.trim() ? text : undefined }), 250);
    return () => window.clearTimeout(t);
  }, [itemId, text]);
  // Leaving the message right after typing: the last words are kept too.
  const latest = useRef(text);
  latest.current = text;
  useEffect(
    () => () => {
      const now = latest.current;
      if ((readReplyDraft(itemId)?.text ?? '') !== now) writeReplyDraft(itemId, { text: now.trim() ? now : undefined });
    },
    [itemId],
  );
  return [text, setText];
}

/** Does the stored email body hold anything besides the signature? */
export function hasWrittenText(html: string | undefined, signatureHtml: string): boolean {
  if (!html) return false;
  const strip = (h: string) => h.replace(/<[^>]+>/g, ' ').replace(/&nbsp;/g, ' ').replace(/\s+/g, ' ').trim();
  return strip(html) !== strip(signatureHtml);
}

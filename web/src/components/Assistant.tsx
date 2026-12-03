import { useEffect, useRef, useState, type ReactNode } from 'react';
import { TextWandButton, WandError, usePromptWand } from './TextWand';
import { useMutation } from '@tanstack/react-query';
import { Button, Kbd, MarkdownView, UIcon } from '@equal-work/ui';
import { copyText } from '../lib/copyText';
import { api, ApiError } from '../lib/api';
import { assistantActions, useActiveAssistantProvider, type AssistantActionSpec, type AssistantProvider } from '../lib/assistant';
import { PetFrame, usePetBehaviour } from './PetSprite';
import { PetNewsCard, useNewsAnim, usePetNews } from './PetNews';
import { draftToolFor, saveProposalAsDraft, toolSpec } from '../lib/tools';
import { usePet } from '../lib/pet';
import { fitBox, useComposerDraft } from '../lib/drafts';
import { onWhyQuestion, stopAskingWhy, type WhyQuestion } from '../lib/petWhy';
import type { FilterProposal } from '../lib/api';
import { isSpokenNo, useVoice } from '../lib/useVoice';
import { PET_NOTE_EVENT, type PetNote } from '../lib/petNotes';
import { PetCardShell } from './PetCardShell';
import { askScreenPermission, canLookAtScreen, lookAtScreen, lookSwitchOn, openScreenSettings, screenAllowed, setLookSwitch, type ScreenText } from '../lib/screenLook';

/**
 * The assistant: a small companion at the bottom right that knows what page
 * you are on. Ask about what is on screen, or ask it to do something; it
 * proposes actions from the page's own list and runs them after you confirm.
 *
 * The companion is an owl, drawn in the app's own palette: calm by default,
 * it blinks now and then, leans in while it is thinking, and brightens when
 * it has an answer. All motion is transform and opacity on the compositor,
 * slow, paused when the window is in the background (see .app-inactive), and
 * off under reduced motion.
 */

/**
 * Where a question was asked: the page, the thing on it, and that page's
 * actions, captured when you press Enter. The question and its answer carry
 * it, so moving to another email while it thinks does not change what the
 * answer (or its buttons) are about.
 */
export interface Asked {
  id: number;
  providerId: string;
  page: string;
  focus?: string;
  actions: AssistantActionSpec[];
}

export interface ChatMessage {
  role: 'user' | 'assistant' | 'result';
  text: string;
  proposals?: Proposal[];
  /** The context this question was asked in (user and assistant turns). */
  asked?: Asked;
  /** Still being answered. */
  pending?: boolean;
  /** Files and images attached to this question (names shown on the message). */
  attached?: { name: string; image: boolean }[];
  /** The screen was read for this question (app and window title, shown on the message). */
  looked?: string;
  /** A pet popup (a new message, a bubble) kept in the chat so it can be seen again: its id. */
  note?: string;
  /** What the pet wrote down from this turn: shown under the answer, each with Forget. */
  learned?: { id: string; text: string; forgotten?: boolean }[];
}
/**
 * A short go-ahead ("send it", "looks good, send", "yes", "go ahead") while
 * exactly one proposal waits: run it as it stands, without asking the model
 * again. Faster, and the text sent is exactly the draft you read.
 */
export const GO_AHEAD = /^\s*(?:(?:ok(?:ay)?|yes|yep|yeah|sure|great|perfect|good|nice|fine|lgtm|looks? (?:good|great|fine)|that'?s? (?:good|fine|great)|draft (?:is )?(?:looking |looks )?(?:good|great|fine))[\s,.!-]*)*(?:(?:send|post|reply|do|run|go|ship|confirm|approve)(?: it| that| this| ahead| now)*(?: please| pls)?|yes|ok(?:ay)?|lgtm|go ahead|please do)[\s.!]*$/i;

interface Proposal {
  type: string;
  params?: Record<string, unknown>;
  label?: string;
  state: 'pending' | 'running' | 'done' | 'skipped' | 'failed';
  result?: string;
  /** How a done proposal ended: kept as a draft rather than sent. */
  how?: 'draft';
}

/** A message as kept: the asked context without its live actions. */
export function toStored(msgs: ChatMessage[]): unknown[] {
  return msgs
    .filter((m) => !m.pending || m.role !== 'user')
    .map((m) => ({
      role: m.role,
      text: m.text,
      ...(m.proposals?.length ? { proposals: m.proposals.map((p) => ({ ...p, state: p.state === 'running' ? 'pending' : p.state })) } : {}),
      ...(m.asked ? { asked: { id: m.asked.id, providerId: m.asked.providerId, page: m.asked.page, ...(m.asked.focus ? { focus: m.asked.focus } : {}) } } : {}),
      ...(m.note ? { note: m.note } : {}),
      ...(m.learned?.length ? { learned: m.learned } : {}),
    }));
}

/** Kept messages back as the chat shows them (never pending). */
export function fromStored(raw: unknown[]): ChatMessage[] {
  const out: ChatMessage[] = [];
  for (const r of Array.isArray(raw) ? raw : []) {
    if (!r || typeof r !== 'object') continue;
    const m = r as Partial<ChatMessage> & { asked?: Partial<Asked> };
    if ((m.role !== 'user' && m.role !== 'assistant' && m.role !== 'result') || typeof m.text !== 'string') continue;
    out.push({
      role: m.role,
      text: m.text,
      proposals: Array.isArray(m.proposals) ? m.proposals : undefined,
      note: typeof (m as { note?: unknown }).note === 'string' ? (m as { note: string }).note : undefined,
      learned: Array.isArray((m as { learned?: unknown }).learned) ? (m as { learned: ChatMessage['learned'] }).learned : undefined,
      asked: m.asked && typeof m.asked.id === 'number' ? { id: m.asked.id, providerId: String(m.asked.providerId ?? 'app'), page: String(m.asked.page ?? ''), focus: m.asked.focus, actions: [] } : undefined,
    });
  }
  return out;
}

export function Assistant({
  fullScreen = false,
  remote,
  embedded = false,
  onClose,
  header,
  headerActions,
  replaceBody,
  closed = false,
  onPopup,
  onOpenChat,
  renderNote,
}: {
  fullScreen?: boolean;
  /**
   * The page this answers about lives in another window (the Mac app's
   * floating pet): what it sees and the actions it runs come through here.
   */
  remote?: AssistantProvider | null;
  /** Always open, filling its container: no launcher (the pet window). */
  embedded?: boolean;
  onClose?: () => void;
  /** Extra controls above the chat (the pet's quick actions). */
  header?: ReactNode;
  /** Controls in the title bar, before Minimise (the pet's record button). */
  headerActions?: ReactNode;
  /** Shown instead of the chat (the pet's Recording tab); the chat keeps its state. */
  replaceBody?: ReactNode;
  /**
   * The floating pet keeps this mounted while its chat is closed, so a question
   * asked before closing is still answered. Closed, it shows only the answer as
   * a popup (with its buttons), not the chat.
   */
  closed?: boolean;
  /** Whether an answer popup is showing (the pet window grows to fit it). */
  onPopup?: (showing: boolean) => void;
  /** Open the chat from the popup. */
  onOpenChat?: () => void;
  /**
   * A message the pet kept from one of its popups (note id): the live card with its buttons, while it is still waiting for you.
   * Nothing back means it is plain text now (it was answered, or closed).
   */
  renderNote?: (noteId: string) => ReactNode;
} = {}) {
  const local = useActiveAssistantProvider();
  const provider = remote !== undefined ? remote : local;
  const [openState, setOpen] = useState(false);
  const open = embedded ? !closed : openState;
  // Opened from elsewhere (the phone's centre button).
  useEffect(() => {
    const on = (e: Event) => {
      const voice = (e as CustomEvent<{ voice?: boolean }>).detail?.voice;
      if (embedded) {
        if (voice) window.setTimeout(() => voiceRef.current?.start(), 120);
        else window.setTimeout(() => inputRef.current?.focus(), 60);
        return;
      }
      // The centre button toggles; holding it always opens and talks.
      if (!voice && openRef.current) {
        setOpen(false);
        return;
      }
      setOpen(true);
      if ((e as CustomEvent<{ voice?: boolean }>).detail?.voice) window.setTimeout(() => voiceRef.current?.start(), 120);
    };
    window.addEventListener('assistant:open', on);
    return () => window.removeEventListener('assistant:open', on);
  }, []);
  // An answer that came while it was minimised: a dot on the pet until you open it.
  const [unseen, setUnseen] = useState(false);
  const openRef = useRef(open);
  openRef.current = open;
  useEffect(() => {
    if (open) setUnseen(false);
  }, [open]);
  // Uncontrolled, like an agent session's message box: the browser owns the text, so a keystroke does not re-render this whole chat
  // (every message, proposal and menu) to hand back the letter it already drew. The screen only hears when the box goes from empty to
  // something and back (the Ask button). Not kept across a reload: a quick question to the pet is not a draft to come back to.
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const composerDraft = useComposerDraft('pet', inputRef, { persist: false });
  const lastLen = useRef(0);
  const draftRef = composerDraft.text;
  const hasDraft = composerDraft.shape !== 'empty' && composerDraft.shape !== 'blank';
  const setDraft = composerDraft.set;
  // Files and images added to the next question (uploaded as they are added).
  const [files, setFiles] = useState<{ path: string; name: string; image: boolean }[]>([]);
  const [uploading, setUploading] = useState(0);
  const [fileError, setFileError] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement | null>(null);
  const addFiles = (list: File[]) => {
    for (const file of list.slice(0, 8)) {
      setUploading((n) => n + 1);
      const reader = new FileReader();
      reader.onerror = () => {
        setUploading((n) => n - 1);
        setFileError(`${file.name || 'That file'} could not be read.`);
      };
      reader.onload = async () => {
        try {
          const result = String(reader.result ?? '');
          const comma = result.indexOf(',');
          const saved = await api.assistantFile(comma >= 0 ? result.slice(comma + 1) : result, file.type, file.name || 'pasted');
          setFiles((cur) => [...cur, { path: saved.path, name: file.name || saved.name, image: saved.image }]);
          setFileError(null);
        } catch (e) {
          setFileError((e as Error).message);
        } finally {
          setUploading((n) => n - 1);
        }
      };
      reader.readAsDataURL(file);
    }
  };
  // "Look at my screen" (the Mac app's pet only): off until you turn it on.
  const canLook = embedded && canLookAtScreen();
  const [lookOn, setLookOn] = useState(() => canLook && lookSwitchOn());
  const [screenNote, setScreenNote] = useState<string | null>(null);
  // Waiting for the permission to be switched on in System Settings: when the
  // person comes back to the pet, look again and turn the switch on by itself.
  const [needsAllow, setNeedsAllow] = useState(false);
  const turnOn = () => {
    setLookSwitch(true);
    setLookOn(true);
    setNeedsAllow(false);
    setScreenNote(null);
  };
  useEffect(() => {
    if (!needsAllow) return;
    const recheck = () => void screenAllowed().then((ok) => ok && turnOn());
    window.addEventListener('focus', recheck);
    const t = window.setInterval(recheck, 2000);
    return () => {
      window.removeEventListener('focus', recheck);
      window.clearInterval(t);
    };
  }, [needsAllow]);
  const toggleLook = async () => {
    if (lookOn) {
      setLookSwitch(false);
      setLookOn(false);
      setScreenNote(null);
      return;
    }
    // Turning it on asks macOS for the permission first, so the first question
    // does not meet a prompt in the middle of sending.
    if ((await screenAllowed()) || (await askScreenPermission())) return turnOn();
    setNeedsAllow(true);
    setScreenNote('Allow Switchboard under Screen Recording in System Settings.');
  };
  // What the microphone put in the box, while it is still as heard.
  const spokenDraft = useRef('');
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  // The chat is kept on this Mac: it comes back after a restart, a reload, or
  // in the pet window, as it was left. Only what can be kept (text, what was
  // asked where, proposals and how they ended); the page's live actions are
  // the ones on screen when a kept proposal is run.
  const loaded = useRef(false);
  const nextId = useRef(1);
  useEffect(() => {
    let gone = false;
    void api
      .assistantHistory()
      .then((r) => {
        if (gone) return;
        const kept = fromStored(r.messages);
        setMessages((now) => (now.length ? now : kept));
        nextId.current = Math.max(nextId.current, ...kept.map((m) => (m.asked?.id ?? 0) + 1));
      })
      .catch(() => undefined)
      .finally(() => {
        if (!gone) loaded.current = true;
      });
    return () => {
      gone = true;
    };
  }, []);
  // A popup the pet showed (a new message, a bubble) is kept here as the
  // assistant's own message, once, so the last one can be read again. It waits
  // for the kept chat to load first, so it lands after what was already there.
  const pendingNotes = useRef<PetNote[]>([]);
  const [notesTick, setNotesTick] = useState(0);
  useEffect(() => {
    if (!embedded) return;
    const on = (e: Event) => {
      pendingNotes.current.push((e as CustomEvent<PetNote>).detail);
      setNotesTick((n) => n + 1);
    };
    window.addEventListener(PET_NOTE_EVENT, on);
    return () => window.removeEventListener(PET_NOTE_EVENT, on);
  }, [embedded]);
  useEffect(() => {
    if (!pendingNotes.current.length || !loaded.current) {
      if (pendingNotes.current.length) {
        const t = window.setTimeout(() => setNotesTick((n) => n + 1), 300);
        return () => window.clearTimeout(t);
      }
      return;
    }
    const batch = pendingNotes.current.splice(0);
    setMessages((m) => {
      let out = m;
      for (const n of batch) {
        if (!n.text.trim() || out.some((x) => x.note === n.id)) continue;
        out = [...out, { role: 'assistant', text: n.text, note: n.id }];
      }
      return out;
    });
  }, [notesTick]);
  useEffect(() => {
    if (!loaded.current) return;
    const t = window.setTimeout(() => void api.assistantHistorySave(toStored(messages)).catch(() => undefined), 400);
    return () => window.clearTimeout(t);
  }, [messages]);
  const wand = usePromptWand({ boxRef: inputRef, read: () => inputRef.current?.value ?? draftRef.current, setValue: (v: string) => setDraft(v), about: 'a message to the user\'s own assistant (the pet), asking it a question or to do something in Switchboard' });
  const endRef = useRef<HTMLDivElement>(null);
  // Where the conversation is scrolled: the jump-down button shows when it is not at the end.
  const scroller = useRef<HTMLDivElement>(null);
  const [atEnd, setAtEnd] = useState(true);
  const lookAtScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const near = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
    setAtEnd((was) => (was === near ? was : near));
  };
  const jumpToEnd = () => {
    const el = scroller.current;
    if (el) el.scrollTo?.({ top: el.scrollHeight, behavior: 'smooth' });
    else endRef.current?.scrollIntoView?.({ block: 'end' });
  };
  const page = provider?.page ?? 'Switchboard';

  // ⌘J opens and closes it from anywhere.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        if (embedded) onClose?.();
        else setOpen((v) => !v);
      } else if (e.key === 'Escape' && open) {
        if (embedded) onClose?.();
        else setOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);
  useEffect(() => {
    // On a phone, focusing the box raises the keyboard over the conversation:
    // not when the person is about to talk, and not unasked. Typing is a tap away.
    if (open && !fullScreen) window.setTimeout(() => inputRef.current?.focus(), 60);
  }, [open, fullScreen]);
  useEffect(() => {
    // A block body: an arrow that returns scrollIntoView's result hands React
    // a non-function "cleanup", which crashes the page on the next update.
    endRef.current?.scrollIntoView?.({ block: 'end' });
    // And look again after it has scrolled: new messages can leave the end out of reach (the pet's
    // window can open with its own scroll position), and no scroll event says so.
    window.setTimeout(lookAtScroll, 80);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [messages, open]);

  // Stop: cancels the question in flight (the server ends the model run when the request goes).
  const askAbort = useRef<AbortController | null>(null);
  // Which questions came from the desk pet (by their id, with the words), so their answers are sent back to it.
  const deviceAsks = useRef(new Map<number, string>());
  const ask = useMutation({
    mutationFn: async ({ question, asked, context, spoken, look, attachments }: { question: string; asked: Asked; context: unknown; spoken?: boolean; look?: boolean; attachments?: { path: string; name: string; image: boolean }[] }) => {
      const abort = new AbortController();
      askAbort.current = abort;
      // Read now, as the question goes out, and not kept: what is in front
      // of Switchboard at this moment, only when the switch is on.
      let screen: ScreenText | undefined;
      if (look) {
        const seen = await lookAtScreen();
        if (seen.ok) screen = seen.screen;
        else setScreenNote(seen.needsPermission ? 'Switchboard needs Screen Recording permission to look at your screen.' : (seen.error ?? 'Could not look at the screen.'));
        if (screen) setScreenNote(null);
      }
      if (screen) setMessages((m) => m.map((x) => (x.asked?.id === asked.id && x.role === 'user' ? { ...x, looked: [screen.app, screen.title].filter(Boolean).join(' · ') || 'the screen' } : x)));
      return api.assistant({
        question,
        ...(spoken ? { spoken: true } : {}),
        ...(screen ? { screen } : {}),
        ...(attachments?.length ? { attachments } : {}),
        page: asked.page + (asked.focus ? ` · ${asked.focus}` : ''),
        // What is waiting in this chat for a yes, so "change the second line
        // and send" edits the right draft rather than writing a new one.
        context: {
          page: context,
          waitingForYou: waiting().map(({ p }) => ({ type: p.type, params: p.params, label: p.label })),
        },
        actions: asked.actions.map(({ type, description, params }) => ({ type, description, params })),
        // The assistant is one jcode session that is resumed every time, so
        // it already has the conversation; sending it again would double it.
        history: [],
      }, abort.signal).finally(() => {
        if (askAbort.current === abort) askAbort.current = null;
      });
    },
    onSettled: () => {
      if (!openRef.current) setUnseen(true);
    },
    onSuccess: (r, { asked }) =>
      setMessages((m) => {
        // A revised draft ("make it shorter") replaces the one still waiting
        // for the same thing, so "send it" has one draft to send, the new one.
        const key = (p: { type: string; params?: Record<string, unknown> }) => `${p.type}|${String(p.params?.id ?? '')}`;
        const fresh = new Set(r.actions.map(key));
        const older = m.map((msg) =>
          msg.proposals?.some((p) => p.state === 'pending' && fresh.has(key(p)))
            ? { ...msg, proposals: msg.proposals.map((p) => (p.state === 'pending' && fresh.has(key(p)) ? { ...p, state: 'skipped' as const, result: 'Replaced by the new draft' } : p)) }
            : msg,
        );
        const done = older.map((msg) => (msg.asked?.id === asked.id && msg.pending ? { ...msg, pending: false } : msg));
        // In a voice conversation the answer is read aloud, with what is
        // waiting for a yes said plainly, then it listens again.
        const asks = r.actions.map((a) => a.label ?? '').filter((l): l is string => !!l);
        const deviceQ = deviceAsks.current.get(asked.id);
        if (deviceQ !== undefined) {
          deviceAsks.current.delete(asked.id);
          // Said to the desk pet: the answer goes back to it. Anything it proposes waits here for your yes.
          window.dispatchEvent(new CustomEvent('assistant:answered', { detail: { question: deviceQ, text: r.reply, waiting: asks.length } }));
        }
        voiceRef.current?.say(asks.length ? `${r.reply} ${asks.length === 1 ? `Shall I ${(asks[0] ?? '').charAt(0).toLowerCase()}${(asks[0] ?? '').slice(1)}?` : `I have ${asks.length} things ready. Say yes to the first, or tap to choose.`}` : r.reply);
        return [...done, { role: 'assistant', text: r.reply, asked, proposals: r.actions.map((a) => ({ ...a, state: 'pending' as const })), ...(r.learned?.length ? { learned: r.learned.map((l) => ({ id: l.id, text: l.text })) } : {}) }];
      }),
    onError: (e, { asked }) => {
      const deviceQ = deviceAsks.current.get(asked.id);
      if (deviceQ !== undefined) {
        deviceAsks.current.delete(asked.id);
        window.dispatchEvent(new CustomEvent('assistant:answered', { detail: { question: deviceQ, error: e instanceof ApiError ? e.message : (e as Error).message } }));
      }
      // Stopped by the person: say so plainly, not as a failure.
      if ((e as Error)?.name === 'AbortError') {
        voiceRef.current?.say('Stopped.');
        setMessages((m) => [
          ...m.map((msg) => (msg.asked?.id === asked.id && msg.pending ? { ...msg, pending: false } : msg)),
          { role: 'result', text: 'Stopped.', asked },
        ]);
        return;
      }
      voiceRef.current?.say(`Sorry, that did not work: ${e instanceof ApiError ? e.message : (e as Error).message}`);
      setMessages((m) => [
        ...m.map((msg) => (msg.asked?.id === asked.id && msg.pending ? { ...msg, pending: false } : msg)),
        { role: 'result', text: e instanceof ApiError ? e.message : (e as Error).message, asked },
      ]);
    },
  });

  // Forget something the pet just wrote down (the line stays in the chat, struck through).
  const forgetLearned = (mi: number, id: string) => {
    void api.petForget(id).catch(() => undefined);
    setMessages((m) => m.map((msg, i) => (i === mi && msg.learned ? { ...msg, learned: msg.learned.map((l) => (l.id === id ? { ...l, forgotten: true } : l)) } : msg)));
  };

  // Proposals still waiting for a yes, newest first, with where they are.
  const waiting = () =>
    messages
      .flatMap((m, mi) => (m.proposals ?? []).map((p, pi) => ({ p, mi, pi })))
      .filter(({ p }) => p.state === 'pending')
      .reverse();

  // A proposal runs with the actions of the page it was asked on, even after
  // you moved: those were captured with the question (live objects, so they
  // still act on that page's data). The current page's are the fallback.
  const specFor = (type: string, asked?: Asked): AssistantActionSpec | undefined =>
    asked?.actions.find((a) => a.type === type) ?? provider?.actions.find((a) => a.type === type) ?? toolSpec(type);
  const askedFor = (mi: number) => messages[mi]?.asked;
  const setProposal = (mi: number, pi: number, patch: Partial<Proposal>) =>
    setMessages((all) =>
      all.map((m, i) => (i === mi ? { ...m, proposals: m.proposals?.map((p, j) => (j === pi ? { ...p, ...patch } : p)) } : m)),
    );
  const runProposal = async (mi: number, pi: number, p: Proposal, override?: Record<string, unknown>) => {
    const spec = specFor(p.type, askedFor(mi));
    if (!spec) {
      setProposal(mi, pi, { state: 'failed', result: 'Not available on this page any more.' });
      return { ok: false, text: 'Not available on this page any more.' };
    }
    setProposal(mi, pi, { state: 'running' });
    try {
      const result = await spec.run(override ?? p.params ?? {});
      setProposal(mi, pi, { state: 'done', result });
      return { ok: true, text: result };
    } catch (e) {
      setProposal(mi, pi, { state: 'failed', result: (e as Error).message });
      return { ok: false, text: (e as Error).message };
    }
  };

  // Draft: keep the proposed email in the mail account's Drafts instead of sending it.
  const draftProposal = async (mi: number, pi: number, p: Proposal) => {
    setProposal(mi, pi, { state: 'running' });
    try {
      const result = await saveProposalAsDraft(p.type, p.params);
      setProposal(mi, pi, { state: 'done', result, how: 'draft' });
    } catch (e) {
      setProposal(mi, pi, { state: 'failed', result: (e as Error).message });
    }
  };

  const send = (q: string, spokenOverride?: boolean, viaDevice = false) => {
    const question = q.trim() || (files.length ? 'Look at what I attached.' : '');
    if (!question || ask.isPending || uploading > 0) return false;
    // From the desk pet's microphone: just a question. It never counts as a "yes" to something waiting (a
    // microphone can mishear, or hear someone else in the room), and it does not look at the screen.
    const attachments = viaDevice ? [] : files;
    if (!viaDevice) setFiles([]);
    setFileError(null);
    // Said aloud (sent straight from the mic, or put in the box by it and
    // not retyped): the model is told, so it reads misheard words against
    // the actions and people it has.
    const spoken = viaDevice ? true : (spokenOverride ?? (spokenDraft.current !== '' && question === spokenDraft.current.trim()));
    spokenDraft.current = '';
    // Snapshot where this was asked, now: the page, the item, its actions
    // and what is on screen. Moving on while it thinks changes none of it.
    const asked: Asked = {
      id: nextId.current++,
      providerId: provider?.id ?? 'app',
      page,
      focus: provider?.focus?.(),
      actions: assistantActions(provider),
    };
    const context = provider?.context() ?? null;
    setDraft('');
    // Back to its starting height once sent.
    if (inputRef.current) inputRef.current.style.height = '';
    lastLen.current = 0;
    const pending = waiting();
    const goAhead = !viaDevice && pending.length === 1 && GO_AHEAD.test(question);
    const pendingAsked = goAhead ? askedFor(pending[0].mi) : undefined;
    setMessages((m) => [...m, { role: 'user', text: question, asked: goAhead ? pendingAsked : asked, pending: !goAhead, ...(attachments.length ? { attached: attachments.map(({ name, image }) => ({ name, image })) } : {}) }]);
    if (viaDevice) deviceAsks.current.set(asked.id, question);
    if (goAhead && specFor(pending[0].p.type, pendingAsked) && !specFor(pending[0].p.type, pendingAsked)?.form) {
      const { p, mi, pi } = pending[0];
      // The card updates in place; the outcome is also said after "send it",
      // so the conversation reads in order.
      void runProposal(mi, pi, p).then((result) => {
        // Said once, in order: the card folds to its title ("approved below").
        setProposal(mi, pi, { state: result.ok ? 'done' : 'failed', result: result.ok ? 'Approved below' : result.text });
        setMessages((m) => [...m, { role: 'result', text: result.ok ? `✓ ${result.text}` : result.text }]);
        voiceRef.current?.say(result.ok ? `Done. ${result.text}` : `That did not work: ${result.text}`);
      });
      return;
    }
    // A spoken "no" to the one thing waiting: skip it, say so, listen on.
    if (pending.length === 1 && !viaDevice && isSpokenNo(question) && voiceRef.current?.phase !== 'off') {
      const { mi, pi } = pending[0];
      setProposal(mi, pi, { state: 'skipped' });
      setMessages((m) => [...m, { role: 'user', text: question }]);
      voiceRef.current?.say('Okay, skipped.');
      return;
    }
    voiceRef.current?.thinking();
    ask.mutate({ question, asked, context, spoken, look: !viaDevice && canLook && lookOn, attachments });
    return true;
  };
  const sendRef = useRef(send);
  sendRef.current = send;
  // A question from the desk pet's microphone (see usePetDevice). Answered like any other, then reported back.
  useEffect(() => {
    const on = (e: Event) => {
      const q = String((e as CustomEvent<{ question?: string }>).detail?.question ?? '').slice(0, 500);
      if (!q.trim()) return;
      if (!sendRef.current(q, true, true)) window.dispatchEvent(new CustomEvent('assistant:answered', { detail: { question: q, busy: true } }));
    };
    window.addEventListener('assistant:device-ask', on);
    return () => window.removeEventListener('assistant:device-ask', on);
  }, []);
  // In the pet: what you say goes into the box (you read it, then send),
  // and listening stops; elsewhere a spoken turn is sent and answered aloud.
  const dictate = embedded;
  const DOUBLE_SPACE_MS = 400;
  const voice = useVoice((said) => {
    if (dictate) {
      toBoxRef.current(said);
      voiceRef.current?.stop();
      return;
    }
    send(said, true);
  });
  const voiceRef = useRef<typeof voice | null>(null);
  voiceRef.current = voice;
  const [transcribing, setTranscribing] = useState(false);
  const lastSpaceAt = useRef(0);
  // End: what you were saying goes into the box to edit or send, not lost.
  const toBox = (said: string) => {
    setTranscribing(false);
    if (!said.trim()) return;
    const d = inputRef.current?.value ?? draftRef.current;
    const next = d.trim() ? `${d.trim()} ${said.trim()}` : said.trim();
    spokenDraft.current = d.trim() ? '' : next;
    setDraft(next);
    window.setTimeout(() => inputRef.current?.focus(), 30);
  };
  const toBoxRef = useRef(toBox);
  toBoxRef.current = toBox;
  const { onEnded } = voice;
  useEffect(() => onEnded((t) => toBoxRef.current(t)), [onEnded]);
  const endTalk = () => {
    const now = voice.stop();
    if (now) return toBox(now);
    // The speech server transcribes after End: say so until the words come.
    setTranscribing(true);
    window.setTimeout(() => setTranscribing(false), 15_000);
  };
  useEffect(() => {
    if (composerDraft.shape !== 'empty') setTranscribing(false);
  }, [composerDraft.shape, composerDraft.version]);
  useEffect(() => {
    if (!open) voice.stop();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  // Closed (the floating pet): the answer to a question asked before closing
  // arrives as a popup, with what needs a yes right there. Anything already
  // shown stays dismissed; opening the chat dismisses it too.
  const [dismissedAnswer, setDismissedAnswer] = useState(-1);
  const lastAnswer = (() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (m.role === 'user') return null;
      if ((m.role === 'assistant' || m.role === 'result') && m.asked && !m.note) return { m, i };
    }
    return null;
  })();
  const answerPopup = embedded && closed && lastAnswer && lastAnswer.i > dismissedAnswer ? lastAnswer : null;
  useEffect(() => {
    onPopup?.(!!answerPopup);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [!!answerPopup]);
  useEffect(() => {
    // Opening the chat shows it there, so the popup is done.
    if (embedded && !closed && lastAnswer) setDismissedAnswer(lastAnswer.i);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [closed]);
  // An answer waiting for a yes keeps its popup up until you act on it; others go after a while.
  useEffect(() => {
    if (!answerPopup) return;
    const needsYou = (answerPopup.m.proposals ?? []).some((p) => p.state === 'pending');
    if (needsYou) return;
    const t = window.setTimeout(() => setDismissedAnswer(answerPopup.i), 25_000);
    return () => window.clearTimeout(t);
  }, [answerPopup?.i, answerPopup?.m.proposals]);

  const mood: PetMood = ask.isPending ? 'thinking' : open ? 'listening' : 'idle';
  // The launcher is the pet (site-pet's cadence), staying in its corner: it
  // idles, eats, reads, meditates, plays, naps, thinks while an answer is
  // coming, and is pleased when clicked.
  const petNews = usePetNews(!embedded);
  const [newsAnimNow, setNewsAnimNow] = useState<'alert' | 'deliver' | null>(null);
  const pet = usePetBehaviour({ thinking: ask.isPending, home: open, news: newsAnimNow });
  // Where you are now, to tell answers about somewhere else apart.
  const focusNow = provider?.focus?.();
  const isHere = (a: Asked) => a.providerId === (provider?.id ?? 'app') && (a.focus ?? '') === (focusNow ?? '');
  const kind = usePet();
  // The pet's own question after something you did ("why?"), in a bubble.
  const [why, setWhy] = useState<WhyQuestion | null>(null);
  const [whyText, setWhyText] = useState('');
  const [whyThanks, setWhyThanks] = useState(false);
  // After you explain a move: filters that would file the next mail like it in code, to keep or not.
  const [filters, setFilters] = useState<{ proposals: FilterProposal[]; space: string; issue: string } | null>(null);
  const [filterDone, setFilterDone] = useState<string | null>(null);
  useEffect(() => onWhyQuestion((q) => (setWhy(q), setWhyText(''), setWhyThanks(false), setFilters(null), setFilterDone(null))), []);
  // News: a message worth your attention (lib/petNews.ts). The pet hops,
  // then holds it out with its read and what to do. Only the in-window pet
  // (the Mac's floating pet shows its own), and never over its question.
  const shownNews = !embedded && !open && !why ? petNews.news : null;
  const newsAnim = useNewsAnim(shownNews);
  useEffect(() => setNewsAnimNow(newsAnim), [newsAnim]);
  useEffect(() => {
    if (!why || filters) return;
    // Unanswered questions go away on their own; it is only curious.
    const t = window.setTimeout(() => setWhy(null), 45_000);
    return () => window.clearTimeout(t);
  }, [why, filters]);
  const answerWhy = (answer: string) => {
    if (!why || !answer.trim()) return;
    // A move between groups teaches that group; the other answers are habits for the assistant.
    if (why.move) {
      const { space, issue } = why.move;
      setWhyThanks(true);
      void api
        .groupLesson(why.itemId, space, issue, answer.trim())
        .then((r) => {
          // Offered, not applied: a rule only exists when you keep one.
          if (r.proposals?.length) setFilters({ proposals: r.proposals, space, issue });
          else window.setTimeout(() => setWhy(null), 1800);
        })
        .catch(() => window.setTimeout(() => setWhy(null), 1800));
      return;
    }
    void api.inboxWhy(why.itemId, why.action, answer.trim()).catch(() => undefined);
    setWhyThanks(true);
    window.setTimeout(() => setWhy(null), 1800);
  };
  const keepFilter = (p: FilterProposal) => {
    if (!filters) return;
    void api
      .groupRuleSave({ space: filters.space, issue: filters.issue, filter: p.filter, enabled: true, applyNow: false })
      .then(() => {
        setFilterDone(p.filter);
        window.setTimeout(() => (setWhy(null), setFilters(null)), 1800);
      })
      .catch(() => undefined);
  };

  return (
    <div
      className={
        embedded
          ? 'flex h-full w-full flex-col'
          : fullScreen
            ? open
              ? 'assistant-phone fixed inset-x-0 top-0 bottom-[calc(4.25rem+var(--inset-bottom))] z-30 flex flex-col'
              : 'hidden'
            : 'pointer-events-none fixed bottom-5 right-5 z-40 flex flex-col items-end gap-3'
      }
      data-testid="assistant"
    >
      {open && (
        <section
          role="dialog"
          aria-label="Assistant"
          className={
            embedded
              ? 'assistant-panel flex h-full w-full flex-col overflow-hidden rounded-2xl border border-border/80 bg-bg-elevated shadow-2xl'
              : fullScreen
              ? 'assistant-panel pointer-events-auto flex h-full w-full flex-col overflow-hidden bg-bg-elevated pt-[var(--inset-top)]'
              : 'assistant-panel pointer-events-auto flex h-[min(34rem,calc(100vh-7rem))] w-[23rem] flex-col overflow-hidden rounded-2xl border border-border/80 bg-bg-elevated shadow-2xl'
          }
        >
          <header className="flex items-center gap-2.5 border-b border-border/60 px-4 py-3">
            <PetFrame kind={kind} anim={mood === 'thinking' ? 'think' : pet.anim.startsWith('idle') || mood === 'listening' ? 'idle2' : 'idle1'} frame={pet.frame} size={28} id="header" />
            <div className="min-w-0 flex-1">
              <p className="text-[13px] font-semibold text-fg">Ask about this page</p>
              <p className="truncate text-[11.5px] text-fg-subtle" data-testid="assistant-looking-at" title={focusNow ? `${page} · ${focusNow}` : page}>
                Looking at: {focusNow ?? page}
              </p>
            </div>
            {messages.length > 0 && (
              <button
                type="button"
                onClick={() => {
                  setMessages([]);
                  void api.assistantReset();
                }}
                title="Start a new conversation. What it has learned about you stays."
                className="rounded px-1.5 py-0.5 text-[11.5px] text-fg-subtle hover:bg-bg-muted hover:text-fg"
              >
                Start fresh
              </button>
            )}
            {headerActions}
            {/* Minimise, not close: an answer being written keeps going, and the pet says when it is ready. */}
            <button
              type="button"
              aria-label="Minimise assistant"
              title={ask.isPending ? 'Minimise (it keeps working on your question) · ⌘J' : 'Minimise · ⌘J'}
              onClick={() => (embedded ? onClose?.() : setOpen(false))}
              className="grid h-7 w-7 place-items-center rounded-md text-fg-muted hover:bg-bg-muted hover:text-fg"
              data-testid="assistant-minimise"
            >
              <UIcon name="solar:minimize-linear" size={16} aria-hidden />
            </button>
          </header>

          {header}
          {replaceBody}
          <div className={`${replaceBody ? 'hidden' : 'relative'} flex min-h-0 flex-1 flex-col`}>
          <div ref={scroller} onScroll={lookAtScroll} className="min-h-0 flex-1 space-y-3 overflow-y-auto overflow-x-hidden px-4 py-3" data-testid="assistant-scroll">
            {messages.length === 0 && (
              <div className="space-y-3 pt-2">
                <p className="text-[12.5px] leading-relaxed text-fg-muted">
                  I can see what is on this page and do what its buttons do. I will show you anything I am about to change first.
                </p>
                <p className="text-[11.5px] leading-relaxed text-fg-subtle">
                  I remember our conversation and what you tell me about your people and work (“Venkat handles HDFC”), in my own folder,
                  ~/.dispatch/pet.
                </p>
                <div className="flex flex-col gap-1.5">
                  {(provider?.suggestions ?? ['What is on this page?']).map((s) => (
                    <button
                      key={s}
                      type="button"
                      onClick={() => send(s)}
                      className="rounded-lg border border-border/70 px-3 py-2 text-left text-[12.5px] text-fg transition-colors hover:border-brand-500/40 hover:bg-brand-500/5"
                    >
                      {s}
                    </button>
                  ))}
                </div>
              </div>
            )}
            {messages.map((m, mi) => (
              <div key={mi} className={m.role === 'user' ? 'flex flex-col items-end gap-1' : ''} data-testid={`chat-${m.role}`}>
                {m.role === 'user' ? (
                  <>
                    {m.asked && <ContextTag asked={m.asked} here={isHere(m.asked)} />}
                    {m.looked && (
                      <span className="inline-flex max-w-[85%] items-center gap-1 rounded-full border border-brand-500/35 bg-brand-500/10 px-2 py-0.5 text-[11px] text-brand-300" data-testid="looked-at-screen" title="The window in front was read as text for this question">
                        <UIcon name="solar:eye-bold" size={11} aria-hidden className="shrink-0" />
                        <span className="truncate">Looked at {m.looked}</span>
                      </span>
                    )}
                    {!!m.attached?.length && (
                      <span className="flex max-w-[85%] flex-wrap justify-end gap-1" data-testid="chat-attached">
                        {m.attached.map((a, i) => (
                          <span key={i} className="inline-flex max-w-[11rem] items-center gap-1 rounded-full border border-border/70 bg-bg-elevated px-2 py-0.5 text-[11px] text-fg-muted" title={a.name}>
                            <UIcon name={a.image ? 'solar:gallery-linear' : 'solar:paperclip-linear'} size={11} aria-hidden className="shrink-0" />
                            <span className="truncate">{a.name}</span>
                          </span>
                        ))}
                      </span>
                    )}
                    <p className="max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-br-md bg-brand-500/15 px-3 py-2 text-[13px] text-fg">{m.text}</p>
                    {!m.pending && <CopyAnswer text={m.text} />}
                    {m.pending && (
                      <p className="flex items-center gap-2 text-[11.5px] text-fg-subtle" data-testid="chat-thinking">
                        <span className="assistant-dots" aria-hidden>
                          <i />
                          <i />
                          <i />
                        </span>
                        {m.asked && !isHere(m.asked) ? 'Still working on this. You can keep browsing.' : 'Thinking…'}
                      </p>
                    )}
                  </>
                ) : m.role === 'result' ? (
                  <p className={`text-[12px] ${m.text.startsWith('✓') ? 'text-success' : 'text-danger'}`}>{m.text}</p>
                ) : (
                  (m.note && renderNote?.(m.note)) || (
                  <div className="space-y-2">
                    {m.asked && !isHere(m.asked) && <ContextTag asked={m.asked} here={false} answer />}
                    {/* Answers are Markdown (lists, bold, links, code). */}
                    <div className="assistant-md text-[13px] leading-relaxed text-fg" data-testid="chat-answer-md">
                      <MarkdownView source={m.text} className="md-compact" />
                    </div>
                    <CopyAnswer text={m.text} />
                    <LearnedLine learned={m.learned} onForget={(id) => forgetLearned(mi, id)} />
                    {m.proposals?.map((p, pi) => (
                      <ProposalCard
                        key={pi}
                        proposal={p}
                        spec={specFor(p.type, m.asked)}
                        onRun={(override) => runProposal(mi, pi, p, override)}
                        onSkip={() => setProposal(mi, pi, { state: 'skipped' })}
                        onEdit={(params) => setProposal(mi, pi, { params })}
                        onDraft={draftToolFor(p.type, p.params) ? () => void draftProposal(mi, pi, p) : undefined}
                      />
                    ))}
                  </div>
                  )
                )}
              </div>
            ))}
            <div ref={endRef} />
          </div>
          {/* Scrolled up in a long conversation: one tap back to the latest. */}
          {!atEnd && (
            <button
              type="button"
              onClick={jumpToEnd}
              aria-label="Scroll to the latest message"
              title="Scroll to the latest message"
              className="absolute bottom-2 left-1/2 grid h-7 w-7 -translate-x-1/2 place-items-center rounded-full border border-border/70 bg-bg-elevated text-fg-muted shadow-md hover:text-fg"
              data-testid="assistant-scroll-down"
            >
              <UIcon name="solar:alt-arrow-down-linear" size={16} aria-hidden />
            </button>
          )}
          </div>

          <form
            className={`${replaceBody ? 'hidden' : ''} border-t border-border/60 p-3`}
            onSubmit={(e) => {
              e.preventDefault();
              send(draftRef.current);
            }}
          >
            {voice.phase !== 'off' && (
              <div className="mb-2 flex items-center gap-2.5 rounded-xl bg-brand-500/10 px-3 py-2.5" role="status" aria-live="polite" data-testid="voice-strip">
                <span className={`voice-orb voice-orb-${voice.phase} text-brand-500`} aria-hidden />
                <span className="min-w-0 flex-1 truncate text-[12.5px] text-fg">
                  {voice.phase === 'listening' ? voice.heard || 'Listening…' : voice.phase === 'thinking' ? 'Thinking…' : 'Speaking…'}
                </span>
                <button type="button" onClick={endTalk} className="rounded-md px-2 py-1 text-[12px] text-fg-muted hover:bg-bg-muted hover:text-fg" data-testid="voice-stop">
                  End
                </button>
              </div>
            )}
            {/* The phone: one big, obvious way to start talking (hold the centre button also works). */}
            {fullScreen && voice.phase === 'off' && voice.supported.listen && (
              <button
                type="button"
                onClick={() => voice.start()}
                className="mb-2 flex w-full items-center justify-center gap-2 rounded-2xl bg-gradient-to-br from-brand-400 to-brand-600 px-4 py-3.5 text-[15px] font-semibold text-white shadow-md shadow-brand-500/25 active:scale-[0.99]"
                data-testid="talk-big"
              >
                <UIcon name="solar:microphone-3-bold" size={22} aria-hidden />
                Talk to the assistant
              </button>
            )}
            {voice.error && <p className="mb-2 text-[12px] text-danger" role="alert">{voice.error}</p>}
            {transcribing && voice.phase === 'off' && (
              <p className="mb-2 text-[12px] text-fg-muted" data-testid="voice-transcribing">Turning what you said into text…</p>
            )}
            {/* The box takes the full width (its scrollbar at the right edge);
                the mic and send sit in a row under it, inside the border. */}
            {canLook && (
              <div className="mb-1.5 flex items-center gap-2 px-0.5 text-[11.5px]">
                <button
                  type="button"
                  role="switch"
                  aria-checked={lookOn}
                  onClick={() => void toggleLook()}
                  className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 transition-colors ${lookOn ? 'border-brand-500/50 bg-brand-500/15 text-brand-300' : 'border-border/70 text-fg-muted hover:bg-bg-muted hover:text-fg'}`}
                  title="When on, the window in front of Switchboard is read as text each time you send a question. Nothing is stored."
                  data-testid="look-at-screen"
                >
                  <UIcon name={lookOn ? 'solar:eye-bold' : 'solar:eye-closed-linear'} size={13} aria-hidden />
                  Look at my screen {lookOn ? 'on' : 'off'}
                </button>
                {screenNote && <span className="min-w-0 flex-1 truncate text-warning" role="status" data-testid="screen-note" title={screenNote}>{screenNote}</span>}
                {needsAllow && (
                  <button type="button" onClick={() => void openScreenSettings()} className="shrink-0 rounded-md px-1.5 py-0.5 text-brand-400 underline underline-offset-2 hover:text-brand-300" data-testid="screen-open-settings">
                    Open Settings
                  </button>
                )}
              </div>
            )}
            <div
              className="flex flex-col rounded-xl border border-border/70 bg-bg/60 focus-within:border-brand-500/50"
              data-testid="chat-composer"
              onDragOver={(e) => e.dataTransfer.types.includes('Files') && e.preventDefault()}
              onDrop={(e) => {
                if (e.dataTransfer.files.length === 0) return;
                e.preventDefault();
                addFiles(Array.from(e.dataTransfer.files));
              }}
            >
              {(files.length > 0 || uploading > 0 || fileError) && (
                <div className="flex flex-wrap items-center gap-1 px-2 pt-2" data-testid="chat-files">
                  {files.map((f, i) => (
                    <span key={f.path} className="inline-flex max-w-[11rem] items-center gap-1 rounded-full border border-border/70 bg-bg-elevated py-0.5 pl-2 pr-1 text-[11px] text-fg-muted" title={f.name}>
                      <UIcon name={f.image ? 'solar:gallery-linear' : 'solar:paperclip-linear'} size={11} aria-hidden className="shrink-0" />
                      <span className="truncate">{f.name}</span>
                      <button type="button" aria-label={`Remove ${f.name}`} onClick={() => setFiles((cur) => cur.filter((_, j) => j !== i))} className="grid h-4 w-4 place-items-center rounded-full hover:bg-bg-muted" data-testid="chat-file-remove">
                        <UIcon name="solar:close-circle-linear" size={11} aria-hidden />
                      </button>
                    </span>
                  ))}
                  {uploading > 0 && <span className="text-[11px] text-fg-subtle" data-testid="chat-file-uploading">Adding…</span>}
                  {fileError && <span className="text-[11px] text-danger" role="alert" data-testid="chat-file-error">{fileError}</span>}
                </div>
              )}
              <textarea
                ref={inputRef}
                defaultValue={draftRef.current}
                onChange={(e) => composerDraft.typed(e.target.value)}
                onPaste={(e) => {
                  const pasted = Array.from(e.clipboardData?.files ?? []);
                  if (pasted.length === 0) return;
                  e.preventDefault();
                  addFiles(pasted);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                    e.preventDefault();
                    send(e.currentTarget.value);
                    return;
                  }
                  // The double-space gesture, as in a session's box (SessionDetail): two quick spaces on an EMPTY
                  // box start listening, one space while listening stops it and the words go into the box to
                  // read and send. Only on an empty box, so two spaces after a full stop stay ordinary typing.
                  // Only in the pet, where speech goes into the box (elsewhere the mic is two-way talk).
                  if (dictate && e.key === ' ' && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey && !e.nativeEvent.isComposing && voice.supported.listen) {
                    if (voice.phase === 'listening') {
                      e.preventDefault();
                      lastSpaceAt.current = 0;
                      endTalk();
                      return;
                    }
                    // Read off the box itself: React state lags a keystroke behind, and a fast "Done.  Then" must
                    // not see the state from before the sentence and start listening mid-prose.
                    if (voice.phase === 'off' && !e.currentTarget.value.trim()) {
                      const now = Date.now();
                      if (now - lastSpaceAt.current < DOUBLE_SPACE_MS) {
                        e.preventDefault();
                        lastSpaceAt.current = 0;
                        // The first space went in as an ordinary keystroke, before it was known to be a gesture.
                        setDraft('');
                        voice.start();
                        return;
                      }
                      lastSpaceAt.current = now;
                    }
                  }
                }}
                rows={3}
                placeholder={fullScreen ? `Ask anything, or tap the mic to talk…` : `Ask about ${focusNow ? `“${focusNow.length > 48 ? `${focusNow.slice(0, 48)}…` : focusNow}”` : page.toLowerCase()}…`}
                aria-label="Ask the assistant"
                // Three lines to start, growing with what you write (up to ~10).
                onInput={(e) => {
                  const el = e.currentTarget;
                  // Only when it has to change: typing forward on a line writes nothing (see fitBox). A deletion, or a box that was
                  // emptied, may need to shrink.
                  const t = (e.nativeEvent as InputEvent).inputType ?? '';
                  fitBox(el, 220, t.startsWith('delete') || t === 'historyUndo' || el.value.length === 0 || lastLen.current > el.value.length + 1);
                  lastLen.current = el.value.length;
                }}
                className="max-h-[220px] min-h-[4.25rem] w-full resize-none bg-transparent px-3 pb-1 pt-2 text-[13.5px] leading-relaxed text-fg placeholder:text-fg-subtle focus:outline-none"
              />
              <WandError error={wand.error} />
              <div className="flex items-center justify-end gap-1.5 px-2 pb-2">
              <input ref={fileInput} type="file" multiple className="hidden" data-testid="chat-file-input" onChange={(e) => { addFiles(Array.from(e.target.files ?? [])); e.target.value = ''; }} />
              <button
                type="button"
                aria-label="Attach a file or image"
                title="Attach a file or image (or paste or drop one)"
                onClick={() => fileInput.current?.click()}
                className="grid h-8 w-8 shrink-0 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted hover:text-fg"
                data-testid="chat-attach"
              >
                <UIcon name="solar:paperclip-linear" size={16} aria-hidden />
              </button>
              <TextWandButton wand={wand} testId="assistant-wand" />
              {voice.supported.listen && (
                <button
                  type="button"
                  aria-label={voice.phase === 'off' ? (dictate ? 'Speak (into the box)' : 'Talk (two-way voice)') : dictate ? 'Stop listening' : 'Stop talking'}
                  title={voice.phase === 'off' ? (dictate ? 'Speak: what you say goes into the box; press End or pause when done (or press space twice in an empty box)' : 'Talk: it listens, answers aloud, and listens again') : 'End'}
                  onClick={() => (voice.phase === 'off' ? voice.start() : endTalk())}
                  className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg transition-colors ${voice.phase === 'off' ? 'text-fg-muted hover:bg-bg-muted hover:text-fg' : 'bg-danger/15 text-danger'}`}
                  data-testid="voice-toggle"
                >
                  <UIcon name={voice.phase === 'off' ? 'solar:microphone-3-linear' : 'solar:stop-bold'} size={16} aria-hidden />
                </button>
              )}
              {ask.isPending ? (
                // While it works, the send button is Stop.
                <button
                  type="button"
                  aria-label="Stop"
                  title="Stop"
                  onClick={() => askAbort.current?.abort()}
                  className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-danger text-white"
                  data-testid="assistant-stop"
                >
                  <UIcon name="solar:stop-bold" size={14} aria-hidden />
                </button>
              ) : (
                <button
                  type="submit"
                  aria-label="Ask"
                  disabled={(!hasDraft && files.length === 0) || uploading > 0}
                  className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-brand-500 text-white transition-opacity disabled:opacity-40"
                >
                  <UIcon name="solar:arrow-up-linear" size={15} aria-hidden />
                </button>
              )}
              </div>
            </div>
            <p className={`mt-1.5 flex items-center gap-1 px-1 text-[10.5px] text-fg-subtle ${fullScreen ? 'hidden' : ''}`}>
              <Kbd size="sm">⌘</Kbd>
              <Kbd size="sm">J</Kbd> to open or minimise · answers come from jcode
            </p>
          </form>
        </section>
      )}

      {answerPopup && (
        <PetCardShell
          className="pointer-events-auto mb-1 mr-1"
          onClose={() => setDismissedAnswer(answerPopup.i)}
          closeTestId="answer-popup-close"
          role="dialog"
          aria-label="Answer"
          data-testid="answer-popup"
        >
          <div className="space-y-2 pr-1" data-testid="answer-popup-body">
            {answerPopup.m.asked && messages[answerPopup.i - 1]?.role === 'user' && (
              <p className="truncate pr-5 text-[11px] text-fg-subtle" title={messages[answerPopup.i - 1]?.text}>
                You asked: {messages[answerPopup.i - 1]?.text}
              </p>
            )}
            {answerPopup.m.role === 'result' ? (
              <p className="text-[12.5px] text-danger">{answerPopup.m.text}</p>
            ) : (
              <div className="assistant-md break-words text-[12.5px] leading-snug" data-testid="answer-popup-text">
                <MarkdownView source={answerPopup.m.text} className="md-compact" />
              </div>
            )}
          </div>
          {/* The whole card scrolls as one (PetCardShell): a long answer, then what waits for your yes under it. A
              widget taller than the window is reached by scrolling, never cut off. */}
          <div className="mt-2 space-y-2" data-testid="answer-popup-actions">
            <LearnedLine learned={answerPopup.m.learned} onForget={(id) => forgetLearned(answerPopup.i, id)} />
            {answerPopup.m.proposals?.map((p, pi) => (
              <ProposalCard
                key={pi}
                proposal={p}
                spec={specFor(p.type, answerPopup.m.asked)}
                onRun={(override) => runProposal(answerPopup.i, pi, p, override)}
                onSkip={() => setProposal(answerPopup.i, pi, { state: 'skipped' })}
                onEdit={(params) => setProposal(answerPopup.i, pi, { params })}
                onDraft={draftToolFor(p.type, p.params) ? () => void draftProposal(answerPopup.i, pi, p) : undefined}
              />
            ))}
          </div>
          <button type="button" onClick={() => (setDismissedAnswer(answerPopup.i), onOpenChat?.())} className="mt-1.5 self-start text-[11px] text-fg-subtle hover:text-fg" data-testid="answer-popup-open">
            Open the chat
          </button>
        </PetCardShell>
      )}
      {shownNews && (
        <PetNewsCard
          news={shownNews}
          onClose={petNews.clear}
          className="pointer-events-auto mb-1"
          onOpen={(id) => window.dispatchEvent(new CustomEvent('dispatch:open-inbox-item', { detail: { id } }))}
          onReply={(id) => window.dispatchEvent(new CustomEvent('dispatch:open-inbox-item', { detail: { id, then: 'reply' } }))}
          onHandover={(id) => window.dispatchEvent(new CustomEvent('dispatch:open-inbox-item', { detail: { id, then: 'handover' } }))}
        />
      )}
      {why && !open && !embedded && (
        <div className="pointer-events-auto relative mb-1 w-[19rem] rounded-2xl border border-border/80 bg-bg-elevated p-3 shadow-2xl" role="dialog" aria-label="Your pet asks" data-testid="pet-why">
          {whyThanks && filters ? (
            <div data-testid="pet-why-filters">
              {filterDone ? (
                <p className="text-[13px] text-fg">Done. Mail matching <span className="font-mono text-[12px]">{filterDone}</span> now goes to {filters.issue ? `${filters.space} › ${filters.issue}` : filters.space}.</p>
              ) : (
                <>
                  <p className="pr-5 text-[13px] leading-snug text-fg">Thanks, I'll remember that. Should mail like it go there on its own?</p>
                  <ul className="mt-2 space-y-1">
                    {filters.proposals.map((p) => (
                      <li key={p.filter} className="flex items-center gap-1.5 rounded-lg border border-border/70 px-2 py-1">
                        <span className="min-w-0 flex-1 text-[12px] text-fg-muted">
                          <span className="font-mono text-fg">{p.filter}</span>
                          <span className="block text-[11px] text-fg-subtle">Catches {p.matches} mail{p.matches === 1 ? '' : 's'}{p.wouldMove > 0 ? `, ${p.wouldMove} would move` : ''}</span>
                        </span>
                        <button type="button" onClick={() => keepFilter(p)} className="shrink-0 rounded-md bg-brand-500 px-2 py-0.5 text-[11.5px] text-white" data-testid="pet-why-keep">
                          Keep
                        </button>
                      </li>
                    ))}
                  </ul>
                  <button type="button" onClick={() => (setWhy(null), setFilters(null))} className="mt-1.5 text-[11px] text-fg-subtle hover:text-fg" data-testid="pet-why-nofilter">
                    No thanks
                  </button>
                </>
              )}
            </div>
          ) : whyThanks ? (
            <p className="text-[13px] text-fg">Thanks, I'll remember that.</p>
          ) : (
            <>
              <p className="pr-5 text-[13px] leading-snug text-fg">{why.question}</p>
              <button type="button" onClick={() => setWhy(null)} aria-label="Not now" className="absolute right-2 top-2 grid h-5 w-5 place-items-center rounded text-fg-subtle hover:bg-bg-muted hover:text-fg">
                <UIcon name="solar:close-circle-linear" size={14} aria-hidden />
              </button>
              <div className="mt-2 flex flex-wrap gap-1">
                {why.choices.map((c) => (
                  <button key={c} type="button" onClick={() => answerWhy(c)} className="rounded-full border border-border/70 px-2.5 py-1 text-[12px] text-fg-muted hover:border-brand-500/50 hover:text-fg">
                    {c}
                  </button>
                ))}
              </div>
              <form
                className="mt-2 flex items-center gap-1.5"
                onSubmit={(e) => {
                  e.preventDefault();
                  answerWhy(whyText);
                }}
              >
                <input
                  value={whyText}
                  onChange={(e) => setWhyText(e.target.value)}
                  placeholder="Or in your words…"
                  aria-label="Your answer"
                  className="h-7 min-w-0 flex-1 rounded-md border border-border/60 bg-transparent px-2 text-[12px] text-fg placeholder:text-fg-subtle focus:border-brand-500/50 focus:outline-none"
                />
                <button type="submit" disabled={!whyText.trim()} className="rounded-md bg-brand-500 px-2 py-1 text-[12px] text-white disabled:opacity-40">
                  Tell
                </button>
              </form>
              <button type="button" onClick={() => (stopAskingWhy(), setWhy(null))} className="mt-1.5 text-[11px] text-fg-subtle hover:text-fg">
                Don't ask me these
              </button>
            </>
          )}
          {/* the tail, pointing at the pet */}
          <span aria-hidden className="absolute -bottom-1.5 right-6 h-3 w-3 rotate-45 border-b border-r border-border/80 bg-bg-elevated" />
        </div>
      )}
      {!fullScreen && !embedded && (
      <button
        type="button"
        onClick={() => {
          pet.pat();
          setOpen((v) => !v);
        }}
        aria-label={open ? 'Minimise assistant' : unseen ? 'The assistant has answered (⌘J)' : ask.isPending ? 'The assistant is working on it (⌘J)' : 'Ask the assistant (⌘J)'}
        aria-expanded={open}
        title="Ask about this page  ⌘J"
        // Stays put: it lives in its corner, animated in place.
        className="assistant-launcher pointer-events-auto relative grid h-14 w-14 place-items-center rounded-full focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500"
        data-testid="assistant-launcher"
        data-anim={pet.anim}
      >
        {/* A soft shadow on the "floor" instead of a disc, so it reads as a
            creature standing there rather than a button. */}
        <span aria-hidden className="absolute bottom-1.5 h-1.5 w-8 rounded-full bg-black/25 blur-[2px]" />
        <PetFrame kind={kind} anim={pet.anim} frame={pet.frame} size={48} id="launcher" />
        {unseen && !open && (
          <span aria-hidden className="absolute right-1 top-1 h-3 w-3 rounded-full bg-brand-400 ring-2 ring-bg" data-testid="assistant-unseen" />
        )}
      </button>
      )}
    </div>
  );
}

function ProposalCard({
  proposal,
  spec,
  onRun,
  onSkip,
  onEdit,
  onDraft,
}: {
  proposal: Proposal;
  spec?: AssistantActionSpec;
  onRun: (override?: Record<string, unknown>) => void;
  onSkip: () => void;
  onEdit: (params: Record<string, unknown>) => void;
  /** Present for an email: keep it as a draft in the mail account instead of sending. */
  onDraft?: () => void;
}) {
  const ids = Array.isArray(proposal.params?.ids) ? (proposal.params?.ids as unknown[]) : null;
  const text = typeof proposal.params?.text === 'string' ? (proposal.params.text as string) : null;
  const label = proposal.label || spec?.description || proposal.type;
  const confirm = spec?.confirm !== false;
  // Actions that need no confirmation (navigation, filters) run straight away.
  const autoRan = useRef(false);
  useEffect(() => {
    if (!confirm && proposal.state === 'pending' && !autoRan.current) {
      autoRan.current = true;
      onRun();
    }
  }, [confirm, proposal.state, onRun]);

  return (
    <div className="rounded-xl border border-border/70 bg-bg/60 p-3" data-testid="assistant-proposal" data-state={proposal.state}>
      <p className="flex items-center gap-1.5 text-[12.5px] font-medium text-fg">
        <UIcon name="solar:bolt-bold-duotone" size={14} className="text-brand-400" aria-hidden />
        {label}
        {ids && <span className="font-normal text-fg-subtle">· {ids.length} item{ids.length === 1 ? '' : 's'}</span>}
      </p>
      {/* An app tool from any page: who or what it goes to, before your yes. */}
      {proposal.type.startsWith('tool.') && (
        <p className="mt-1 text-[11.5px] text-fg-muted" data-testid="proposal-target">
          {[
            proposal.params?.to && `To ${Array.isArray(proposal.params.to) ? (proposal.params.to as unknown[]).join(', ') : String(proposal.params.to)}`,
            proposal.params?.session_id && `Agent ${String(proposal.params.session_id).slice(0, 24)}`,
            proposal.params?.account && `From ${String(proposal.params.account)}`,
            proposal.params?.subject && `“${String(proposal.params.subject)}”`,
          ]
            .filter(Boolean)
            .join(' · ') || proposal.type.slice(5).replace(/_/g, ' ')}
        </p>
      )}
      {spec?.form && (proposal.state === 'pending' || proposal.state === 'running') && (
        <div className="mt-2">
          {spec.form({ params: proposal.params ?? {}, busy: proposal.state === 'running', submit: (params) => onRun(params) })}
          {proposal.state === 'pending' && (
            <button type="button" onClick={onSkip} className="mt-1.5 text-[12px] text-fg-subtle hover:text-fg">
              Not now
            </button>
          )}
        </div>
      )}
      {text !== null && !spec?.form && proposal.state === 'pending' && (
        <textarea
          value={text}
          onChange={(e) => onEdit({ ...proposal.params, text: e.target.value })}
          rows={Math.min(6, Math.max(2, text.split('\n').length))}
          aria-label="Edit before sending"
          className="mt-2 max-h-[7.5rem] w-full resize-y rounded-lg border border-border/70 bg-bg px-2.5 py-1.5 text-[12.5px] text-fg focus:border-brand-500/50 focus:outline-none"
        />
      )}
      {proposal.state === 'pending' && confirm && !spec?.form && (
        <div className="mt-2 flex gap-2">
          <Button size="sm" variant="primary" onClick={() => onRun()} disabled={!spec}>
            {text !== null ? 'Send' : 'Do it'}
          </Button>
          {onDraft && (
            <Button size="sm" variant="outline" onClick={onDraft} title="Keep it as a draft in your mail account to finish there. Nothing is sent." data-testid="proposal-draft">
              Draft
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={onSkip}>
            Skip
          </Button>
          {!onDraft && <span className="ml-auto self-center text-[11px] text-fg-subtle">or say “{text !== null ? 'send it' : 'yes'}”</span>}
        </div>
      )}
      {proposal.state === 'running' && <p className="mt-1.5 text-[12px] text-fg-muted">{text !== null ? 'Sending…' : 'Working…'}</p>}
      {proposal.state === 'done' && <p className="mt-1.5 text-[12px] text-success">✓ {proposal.result}</p>}
      {proposal.state === 'skipped' && <p className="mt-1.5 text-[12px] text-fg-subtle">{proposal.result ?? 'Skipped'}</p>}
      {proposal.state === 'failed' && <p className="mt-1.5 text-[12px] text-danger">{proposal.result}</p>}
    </div>
  );
}

type PetMood = 'idle' | 'listening' | 'thinking';

/** Copy a message: a small button under it that says Copied for a moment. */
function CopyAnswer({ text }: { text: string }) {
  const [done, setDone] = useState<'idle' | 'ok' | 'fail'>('idle');
  return (
    <button
      type="button"
      onClick={async () => {
        const ok = await copyText(text);
        setDone(ok ? 'ok' : 'fail');
        window.setTimeout(() => setDone('idle'), 1500);
      }}
      className="inline-flex items-center gap-1 rounded px-1 py-0.5 text-[11px] text-fg-subtle hover:bg-bg-muted hover:text-fg"
      aria-label="Copy message"
      title="Copy"
      data-testid="chat-copy"
    >
      <UIcon name={done === 'ok' ? 'solar:check-read-linear' : 'solar:copy-linear'} size={12} aria-hidden />
      {done === 'ok' ? 'Copied' : done === 'fail' ? 'Could not copy' : 'Copy'}
    </button>
  );
}

/**
 * What a question was about, above it: a small chip with the page's icon and
 * the item's name. On an answer that arrived after you moved on, it says
 * so ("About: Priya Nair: Acme SSO") in the accent, so its buttons are read
 * as acting on that item, not the one open now.
 */
function ContextTag({ asked, here, answer }: { asked: Asked; here: boolean; answer?: boolean }) {
  const icon = asked.providerId.startsWith('session')
    ? 'solar:programming-linear'
    : asked.providerId === 'inbox'
      ? 'solar:inbox-linear'
      : asked.providerId === 'tasks'
        ? 'solar:checklist-minimalistic-linear'
        : 'solar:home-2-linear';
  const label = asked.focus ?? asked.page;
  return (
    <span
      className={[
        'inline-flex max-w-[85%] items-center gap-1 rounded-full px-2 py-0.5 text-[11px]',
        here ? 'text-fg-subtle' : 'border border-brand-500/35 bg-brand-500/10 text-brand-300',
      ].join(' ')}
      title={`${asked.page}${asked.focus ? ` · ${asked.focus}` : ''}`}
      data-testid="chat-context"
      data-here={here || undefined}
    >
      <UIcon name={icon} size={11} aria-hidden className="shrink-0" />
      <span className="truncate">
        {answer ? 'About: ' : ''}
        {label}
      </span>
    </span>
  );
}

/**
 * "Remembered: ..." under the pet's answer: what it wrote down this turn, so
 * you see it the moment it learns it, with a way to take it back. Forgotten
 * lines stay, struck through, so the chat still tells the truth about it.
 */
function LearnedLine({ learned, onForget }: { learned?: ChatMessage['learned']; onForget: (id: string) => void }) {
  if (!learned?.length) return null;
  return (
    <ul className="space-y-1" data-testid="pet-learned" aria-label="What the pet remembered">
      {learned.map((l) => (
        <li key={l.id} className="flex items-start gap-1.5 text-[11.5px] text-fg-subtle" data-testid="pet-learned-line">
          <UIcon name="solar:bookmark-linear" size={12} className="mt-0.5 shrink-0" aria-hidden />
          <span className={`min-w-0 flex-1 ${l.forgotten ? 'line-through opacity-60' : ''}`}>{l.forgotten ? 'Forgot: ' : 'Remembered: '}{l.text}</span>
          {!l.forgotten && (
            <button type="button" onClick={() => onForget(l.id)} aria-label={`Forget: ${l.text}`} className="shrink-0 rounded px-1 text-fg-subtle underline-offset-2 hover:text-danger hover:underline" data-testid="pet-learned-forget">
              Forget
            </button>
          )}
        </li>
      ))}
    </ul>
  );
}

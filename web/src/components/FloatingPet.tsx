import { useEffect, useRef, useState, type ReactNode } from 'react';
import { PetFrame, usePetBehaviour } from './PetSprite';
import { Assistant } from './Assistant';
import { usePet } from '../lib/pet';
import { interruptOn, useInterrupt } from '../lib/interrupts';
import { useRemoteProvider } from '../lib/remoteAssistant';
import { api, type CalendarEvent, type PetAsk, type PetDraft, type RoutineRun } from '../lib/api';
import type { PetNews } from '../lib/petNews';
import { RecordingTab } from './RecordingTab';
import { TasksTab, useTaskCount } from './TasksTab';
import { SentTab, useSent } from './SentTab';
import { PetApprovalCard, approvalNoteText, usePetApprovals } from './PetApproval';
import { PetInChatContext, PetSideContext } from './PetCardShell';
import { BEAT_MS, beatPetAlive, clearPetAlive } from '../lib/petAlive';
import { PetAskCard, quickAnswer, usePetAsk } from './PetAsk';
import { PetDraftCard, usePetDraft } from './PetDraft';
import { PetEditCard, petEditNote, usePetDraftEdit } from './PetDraftEdit';
import { PetRoutineCard, usePetRoutine } from './PetRoutine';
import { UIcon } from '@equal-work/ui';
import { markShown, newNudgeState, nudgeFor, whenText, type Nudge } from '../lib/meetingNudge';
import { PetNewsCard, useNewsAnim, usePetNews } from './PetNews';
import { draftNoteText, newsNoteText, routineNoteText, sayInChat } from '../lib/petNotes';
import { PetBriefingCard, usePetBriefing } from './PetBriefing';
import { usePetDevice } from './usePetDevice';

/**
 * The floating pet (Mac app): the assistant, outside any window, on every
 * Space. One place to ask, talk and take notes.
 *
 *   click        opens the chat beside the pet (about the page open in
 *                Switchboard, with that page's actions), drag moves it
 *   quick row    New recording · Talk · Today's brief, at the
 *                top of the chat: starting notes is one tap where you
 *                already talk to it
 *   in a call    a bubble offers to take notes (the shell noticed the mic)
 *   recording    a red dot on the pet, and the chat shows Show notes / Stop
 *   answers      a copilot answer during a meeting appears as a bubble
 *
 * The shell drives it through window.__petState({recording, bubble, offer,
 * chat}) and hears it through the `pet` message handler (move, size, and
 * the actions it forwards to the main window).
 */

type Bridge = { pet?: { postMessage: (m: unknown) => void } };

function send(action: string, extra: Record<string, unknown> = {}) {
  const b = (window as unknown as { webkit?: { messageHandlers?: Bridge } }).webkit?.messageHandlers?.pet;
  try {
    b?.postMessage({ action, ...extra });
  } catch {
    /* not in the Mac app */
  }
}

type KeptCard =
  | { kind: 'news'; news: PetNews }
  | { kind: 'routine'; run: RoutineRun }
  | { kind: 'draft'; draft: PetDraft }
  | { kind: 'ask'; ask: PetAsk }
  | { kind: 'approval'; id: string };

export function FloatingPet() {
  const kind = usePet();
  const [recording, setRecording] = useState(false);
  const [bubble, setBubble] = useState<string | null>(null);
  const [chat, setChat] = useState(false);
  // What the pet showed in a card, kept so the chat can draw the same card with its buttons (not only the words). Gone once it
  // is closed, acted on, or answered: from then on the chat has only the words.
  const [kept, setKept] = useState<Record<string, KeptCard>>({});
  const keep = (id: string, k: KeptCard) => setKept((m) => (m[id] ? m : { ...m, [id]: k }));
  const unkeep = (id: string) =>
    setKept((m) => {
      if (!(id in m)) return m;
      const { [id]: _gone, ...rest } = m;
      return rest;
    });
  // Which side of the screen the popups open on. The shell decides (toward the middle, from where the pet is) and
  // says so before it changes the window's shape, so the pet button stays exactly where it was.
  const [side, setSide] = useState<'left' | 'right'>('right');
  // An answer to a question asked before the chat was closed: shown as a popup.
  const [answering, setAnswering] = useState(false);
  // A call started (the shell noticed the microphone in use): offer notes.
  const [offer, setOffer] = useState(false);
  // A calendar meeting: 5 minutes before, and again at its start if you
  // have not joined (lib/meetingNudge.ts). Join · Join + take notes · Ignore.
  const [meeting, setMeeting] = useState<(CalendarEvent & { nudge: Nudge }) | null>(null);
  const nudges = useRef(newNudgeState());
  // The person's switch for meeting reminders (Preferences, Notifications). The call offer is checked where it arrives.
  const meetingsOn = useInterrupt('meetings');
  const inCall = useRef(false);
  const recordingRef = useRef(false);
  recordingRef.current = recording;
  useEffect(() => {
    // Switched off: no card and no looking. What was shown is forgotten, so switching it back on while the meeting is still coming
    // up shows its reminder again, instead of the "already shown" mark swallowing it.
    if (!meetingsOn) {
      nudges.current = newNudgeState();
      return setMeeting(null);
    }
    let live = true;
    const look = () =>
      void api
        .calendarNow()
        .then((r) => {
          const e = r.event;
          if (!live || !e) return;
          const n = nudgeFor(e, Date.now(), nudges.current, inCall.current, recordingRef.current);
          if (!n) return;
          markShown(nudges.current, e.id, n, inCall.current);
          setMeeting({ ...e, nudge: n });
        })
        .catch(() => undefined);
    look();
    // Every 30 s, so the start nudge comes within half a minute of the start.
    const t = window.setInterval(look, 30_000);
    return () => ((live = false), window.clearInterval(t));
  }, [meetingsOn]);
  // The early card goes when the meeting starts (the start one may follow);
  // the start card after 5 minutes.
  useEffect(() => {
    if (!meeting) return;
    const until = meeting.nudge === 'early' ? Date.parse(meeting.start) + 10_000 - Date.now() : 5 * 60_000;
    const t = window.setTimeout(() => setMeeting((m) => (m?.id === meeting.id && m.nudge === meeting.nudge ? null : m)), Math.max(until, 5_000));
    return () => window.clearTimeout(t);
  }, [meeting]);
  const answer = (how: 'join' | 'notes' | 'ignore') => {
    if (!meeting) return;
    nudges.current.stage.set(meeting.id, 'done');
    const event = { title: meeting.title, attendees: meeting.attendees ?? [] };
    if (how !== 'ignore' && meeting.joinUrl) send('join', { url: meeting.joinUrl });
    // Join + take notes: record in the background while you join; with no
    // call link, the recorder opens (as Take notes did). Never while one is
    // already recording: one at a time.
    if (how === 'notes' && !recordingRef.current) send(meeting.joinUrl ? 'record' : 'meeting', { event });
    setMeeting(null);
  };
  // News from the Inbox: the pet hops, then holds out the message's read
  // and what to do (lib/petNews.ts). Never over a meeting or call card.
  // An agent asking you something comes before new mail: it is blocking work that is already running.
  // A send an AI app or agent asked for, waiting for your yes, comes before everything: it is blocked on you,
  // and this is the only place it is shown while the pet is up (the corner card steps aside).
  const approvals = usePetApprovals();
  const approving = !chat && !meeting && !offer && !answering ? approvals.current : null;
  const petAsk = usePetAsk();
  const asking = !chat && !meeting && !offer && !answering && !approving ? petAsk.ask : null;
  // A draft an agent left comes after a question (which blocks running work) and before new mail.
  // A routine that ended comes first of these (it is a draft you asked for), then a stray draft.
  const petRoutine = usePetRoutine();
  const routined = !chat && !meeting && !offer && !answering && !approving && !asking ? petRoutine.run : null;
  // You changed a draft the pet announced: it asks why, right after (you are looking at the draft now).
  const petEdit = usePetDraftEdit();
  const editing = !chat && !meeting && !offer && !answering && !approving && !asking && !routined ? petEdit.edit : null;
  const petDraft = usePetDraft();
  const drafting = !chat && !meeting && !offer && !answering && !approving && !asking && !routined && !editing ? petDraft.draft : null;
  const petNews = usePetNews();
  const news = !chat && !meeting && !offer && !answering && !approving && !asking && !routined && !editing && !drafting ? petNews.news : null;
  // The morning briefing (api/petbriefing.go): a card beside the pet, once, and kept in the chat.
  // It waits behind anything that needs an answer (a meeting, a call offer, your own question's
  // answer) and behind new mail, so it never covers one; it is there when those are done.
  const morning = usePetBriefing();
  const briefing = !chat && !meeting && !offer && !answering && !news && !approving && !asking && !routined && !editing && !drafting ? morning.brief : null;
  const newsAnim = useNewsAnim(news);
  // "Close all": every notification the pet has waiting, put away at once. Each is only hidden, as its own close does:
  // nothing is sent, done or declined. Not the meeting reminder (it has its own Ignore) and not a request that needs
  // your yes (an approval): closing that without an answer would leave an agent waiting with nothing on screen.
  const waiting =
    (petAsk.ask ? 1 + petAsk.more : 0) +
    petRoutine.queue.length +
    (petEdit.edit ? 1 + petEdit.more : 0) +
    petDraft.queue.length +
    // A news card for several new messages is still ONE card ("42 new" is what it says inside); the button counts cards.
    (petNews.news ? 1 : 0) +
    (morning.brief ? 1 : 0);
  const closeAll = () => {
    // What is only information is still kept in the chat, so closing it never loses it.
    for (const r of petRoutine.queue) sayInChat({ id: `routine:${r.id}`, text: routineNoteText(r.state, r.subject, r.routineName), itemId: r.itemId });
    for (const d of petDraft.queue) sayInChat({ id: `draft:${d.itemId}:${d.at}`, text: draftNoteText(d.subject, d.to), itemId: d.itemId });
    petAsk.release();
    petAsk.dismissAll();
    petRoutine.dismissAll();
    petEdit.dismissAll();
    petDraft.dismissAll();
    petNews.clear();
    if (morning.brief) morning.seen(morning.brief);
    setBubble(null);
    setKept({});
  };
  // The button is offered when more than one notification is waiting (with one, its own close is the same thing).
  const closeAllProps = waiting > 1 && !approving ? { onCloseAll: closeAll, closeAllCount: waiting } : {};
  // What the pet shows is also kept in its chat, as its own message, so the
  // last bubble can be read again (and its actions used) from the chat.
  // While you are in the chat, what the pet would show in a card is put in the chat instead, once, and the card
  // is dropped: otherwise the same message came back as a bubble the moment the chat was closed, though you had
  // already read it there. Only what is just information: a request that needs your answer (an approval, an
  // agent's question, a change to a draft) waits for you and shows when the chat is closed.
  useEffect(() => {
    if (!chat) return;
    const n = petNews.news;
    if (n) {
      sayInChat({ id: `news:${n.item.id}`, text: newsNoteText(n.item.sender ?? '', n.line, n.count), itemId: n.item.id });
      keep(`news:${n.item.id}`, { kind: 'news', news: n });
      petNews.clear();
    }
    const r = petRoutine.run;
    if (r) {
      sayInChat({ id: `routine:${r.id}`, text: routineNoteText(r.state, r.subject, r.routineName), itemId: r.itemId });
      keep(`routine:${r.id}`, { kind: 'routine', run: r });
      petRoutine.dismiss(r);
    }
    const d = petDraft.draft;
    if (d) {
      sayInChat({ id: `draft:${d.itemId}:${d.at}`, text: draftNoteText(d.subject, d.to), itemId: d.itemId });
      keep(`draft:${d.itemId}:${d.at}`, { kind: 'draft', draft: d });
      petDraft.dismiss(d);
    }
    if (morning.brief) morning.seen(morning.brief);
    if (bubble) setBubble(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chat, petNews.news, petRoutine.run, petDraft.draft, morning.brief, bubble]);
  const keptNews = useRef('');
  useEffect(() => {
    if (!news || keptNews.current === news.item.id) return;
    keptNews.current = news.item.id;
    sayInChat({ id: `news:${news.item.id}`, text: newsNoteText(news.item.sender ?? '', news.line, news.count), itemId: news.item.id });
    keep(`news:${news.item.id}`, { kind: 'news', news });
  }, [news]);
  // The question is kept in the chat too, so it can be read again after the card goes.
  // The question about your edit is kept in the chat too, so it can be read again.
  const keptEdit = useRef('');
  useEffect(() => {
    if (!petEdit.edit) return;
    const k = `${petEdit.edit.itemId}:${petEdit.edit.at}`;
    if (keptEdit.current === k) return;
    keptEdit.current = k;
    sayInChat({ id: `draft-edit:${k}`, text: petEditNote(petEdit.edit), itemId: petEdit.edit.itemId });
  }, [petEdit.edit]);
  // The request is kept in the chat too, so it can be read again after the card goes.
  const keptApproval = useRef('');
  useEffect(() => {
    const a = approvals.current;
    if (!a || keptApproval.current === a.id) return;
    keptApproval.current = a.id;
    sayInChat({ id: `approval:${a.id}`, text: approvalNoteText(a) });
    keep(`approval:${a.id}`, { kind: 'approval', id: a.id });
  }, [approvals.current]);
  const keptAsk = useRef('');
  // Also while the chat is open (then `asking` is null: nothing is drawn beside the pet), so the question and its buttons are
  // in the chat. Once it is there it counts as shown: the card does not come back beside the pet when the chat closes
  // (the agent still has the question, and it stays in the chat to answer).
  const dismissedAsk = useRef('');
  useEffect(() => {
    const a = petAsk.ask;
    if (!a) return;
    const k = `${a.sessionId}:${a.at}`;
    if (keptAsk.current !== k) {
      keptAsk.current = k;
      sayInChat({ id: `ask:${k}`, text: `**${a.title || 'An agent'}** is asking you:\n\n${a.question}` });
      keep(`ask:${k}`, { kind: 'ask', ask: a });
    }
    if (chat && dismissedAsk.current !== k) {
      dismissedAsk.current = k;
      petAsk.dismiss(a);
    }
  }, [petAsk.ask, chat]);
  const pet = usePetBehaviour({ thinking: recording, home: chat, news: newsAnim });
  // The desk pet (the board over Bluetooth) shows the same cards, and its taps run the same actions.
  // The shell only moves JSON lines; see lib/petDevice.ts for what may be done from the board.
  usePetDevice({
    kind,
    phase: recording ? 'recording' : inCall.current ? 'call' : 'idle',
    cards: { approval: approvals.current, ask: petAsk.ask, draft: petDraft.draft, news: petNews.news, brief: morning.brief, meeting },
    handlers: {
      openItem: (id, then) => send('inbox-item', then ? { id, then } : { id }),
      openSession: (id) => send('open-session', { id }),
      join: (url) => send('join', { url }),
      doneItem: async (id) => {
        await api.inboxPatch(id, { status: 'done' });
        void api.inboxActivity({ itemId: id, action: 'done', via: 'pet' });
      },
      snoozeItem: async (id) => {
        await api.inboxPatch(id, { status: 'snoozed', snoozeUntil: new Date(Date.now() + 60 * 60_000).toISOString() });
        void api.inboxActivity({ itemId: id, action: 'snooze', via: 'pet' });
      },
      answerAsk: async (sessionId, text) => {
        await api.sendMessage(sessionId, quickAnswer(text));
        void api.petAskDismiss(sessionId).catch(() => undefined);
      },
      dismissAsk: (a) => (petAsk.release(), petAsk.dismiss(a)),
      dismissDraft: (d) => petDraft.dismiss(d),
      dismissNews: () => petNews.clear(),
      dismissBrief: (b) => morning.seen(b),
      dismissMeeting: () => setMeeting(null),
    },
  });
  // A message the pet kept from a card, drawn as that card (same buttons) while it still waits for you.
  const renderNote = (id: string): ReactNode => {
    const k = kept[id];
    if (!k) return null;
    const cls = '!w-full';
    const shell = (node: ReactNode) => (
      <PetInChatContext.Provider value={true}>
        <div data-testid="pet-chat-card" data-note={id}>{node}</div>
      </PetInChatContext.Provider>
    );
    if (k.kind === 'news')
      return shell(
        <PetNewsCard
          news={k.news}
          onClose={() => unkeep(id)}
          className={cls}
          onOpen={(i) => send('inbox-item', { id: i })}
          onReply={(i) => send('inbox-item', { id: i, then: 'reply' })}
          onHandover={(i) => send('inbox-item', { id: i, then: 'handover' })}
        />,
      );
    if (k.kind === 'ask')
      return shell(
        <PetAskCard
          ask={k.ask}
          onClose={() => unkeep(id)}
          onOpen={(s) => send('open-session', { id: s })}
          className={cls}
        />,
      );
    if (k.kind === 'routine')
      return shell(
        <PetRoutineCard
          run={k.run}
          onClose={() => unkeep(id)}
          onOpen={(i) => send('inbox-item', { id: i })}
          onOpenSession={(s) => send('open-session', { id: s })}
          className={cls}
        />,
      );
    if (k.kind === 'draft')
      return shell(<PetDraftCard draft={k.draft} onClose={() => unkeep(id)} onOpen={(i) => send('inbox-item', { id: i })} className={cls} />);
    // An approval: live only while it still waits (or has just been decided); after that it is words.
    const a = approvals.current && approvals.current.id === k.id ? approvals.current : approvals.done && approvals.done.a.id === k.id ? approvals.done.a : null;
    if (!a) return null;
    return shell(
      <PetApprovalCard
        approval={a}
        done={approvals.done && approvals.done.a.id === a.id ? approvals.done : null}
        busy={approvals.busy}
        onDecide={(d) => approvals.decide(a, d)}
        onClose={() => (approvals.clear(), unkeep(id))}
        className={cls}
      />,
    );
  };
  const hide = useRef<number>(0);
  const drag = useRef<{ x: number; y: number; moved: boolean } | null>(null);
  const remote = useRemoteProvider(chat);

  // Tell the main window the pet is up, so it does not draw its own copy of what the pet shows.
  useEffect(() => {
    beatPetAlive();
    const t = window.setInterval(() => beatPetAlive(), BEAT_MS);
    const gone = () => clearPetAlive();
    window.addEventListener('pagehide', gone);
    return () => (window.clearInterval(t), window.removeEventListener('pagehide', gone), gone());
  }, []);

  useEffect(() => {
    document.documentElement.classList.add('pet-page');
    const w = window as unknown as { __petState?: (s: { recording?: boolean; bubble?: string | null; offer?: boolean; chat?: boolean; voice?: boolean; inCall?: boolean; side?: 'left' | 'right' }) => void };
    w.__petState = (s) => {
      if (s.side === 'left' || s.side === 'right') setSide(s.side);
      if (typeof s.recording === 'boolean') (setRecording(s.recording), s.recording && setOffer(false));
      if (typeof s.inCall === 'boolean') inCall.current = s.inCall;
      if (s.offer && !recordingRef.current && interruptOn('calls')) {
        setOffer(true);
        window.setTimeout(() => setOffer(false), 60_000);
      }
      if (s.bubble) sayInChat({ id: `bubble:${s.bubble}`, text: s.bubble });
      if (s.bubble !== undefined) {
        setBubble(s.bubble);
        window.clearTimeout(hide.current);
        if (s.bubble) hide.current = window.setTimeout(() => setBubble(null), 20_000);
      }
      if (typeof s.chat === 'boolean') {
        setChat(s.chat);
        if (s.chat) window.setTimeout(() => window.dispatchEvent(new CustomEvent('assistant:open', { detail: { voice: !!s.voice } })), 250);
      }
    };
    return () => void delete w.__petState;
  }, []);

  // The panel is pet-sized until something opens beside it; the chat is tall.
  // News has its own (bigger) panel: a card with actions, over the pet.
  // An answer to your own question comes first: the meeting card and the offer wait behind it
  // (they are kept, and show when it is closed), because the window is too short for both.
  const size = chat ? 'chat' : news || answering || briefing || approving || asking || routined || drafting || editing ? 'news' : offer || bubble || meeting ? 'open' : 'small';
  useEffect(() => send('size', { size, open: size !== 'small' }), [size]);

  const act = (action: string) => {
    setOffer(false);
    send(action);
  };
  // Recording from the chat: the main window records in the background (it
  // has the mic and the call audio); this tab shows the transcript live.
  const [tab, setTab] = useState<'chat' | 'recording' | 'sent' | 'tasks'>('chat');
  // How many tasks need you: the dot on the Tasks tab. Looked at only while the chat is open.
  const taskCount = useTaskCount(chat);
  // What the pet sent to agents. Looked at only while the chat is open. The dot on the tab shows
  // when something has changed since the Sent tab was last open (an answer, or "waiting for you").
  const sentList = useSent(chat);
  const sentMark = (sentList.data?.items ?? []).map((i) => `${i.id}:${i.working ? 'w' : i.waiting ? 'q' : i.replied ? 'r' : 's'}`).join(',');
  const [sentSeen, setSentSeen] = useState<string | null>(null);
  const sentNew = sentList.data !== undefined && sentSeen !== null && sentSeen !== sentMark;
  const sentBusy = (sentList.data?.items ?? []).some((i) => i.working);
  const [recId, setRecId] = useState<string | null>(null);
  const toggleRecord = () => {
    if (recording) return send('record-stop');
    send('record');
    setTab('recording');
  };
  // Which recording is live (the newest one still running).
  useEffect(() => {
    if (!recording) return;
    let live = true;
    const find = () =>
      void api
        .meetings()
        .then((r) => {
          const now = r.items.find((x) => x.state === 'live');
          if (live && now) setRecId(now.id);
        })
        .catch(() => undefined);
    find();
    const t = window.setInterval(find, 3000);
    return () => ((live = false), window.clearInterval(t));
  }, [recording]);

  return (
    <PetSideContext.Provider value={side}>
    <div
      // Everything hugs the side the pet is on, so on the left the cards open to its right and the pet stays put.
      className={`flex h-screen w-screen select-none flex-col justify-end gap-2 p-1 ${size === 'small' || side === 'right' ? 'items-end' : 'items-start'}`}
      data-testid="floating-pet"
      data-side={side}
    >
      {/* Kept mounted while closed: a question asked before closing is still
          answered, and the answer comes as a popup with its buttons. */}
      {
        // The chat can be selected and copied (the pet around it cannot,
        // so dragging the pet does not select its picture).
        <div className={chat ? 'min-h-0 w-full flex-1 select-text' : answering ? 'w-full select-text' : 'hidden'} data-testid={chat ? 'pet-chat' : 'pet-chat-closed'}>
          <Assistant
            embedded
            closed={!chat}
            onPopup={setAnswering}
            onOpenChat={() => setChat(true)}
            remote={remote}
            onClose={() => setChat(false)}
            renderNote={renderNote}
            headerActions={
              <button
                type="button"
                onClick={toggleRecord}
                aria-label={recording ? 'Stop recording' : 'Record'}
                title={recording ? 'Stop and write it up' : 'Record (a call or a note): the transcript shows in the Recording tab'}
                className={`flex h-7 items-center gap-1.5 rounded-full px-2.5 text-[12px] font-medium transition-colors ${recording ? 'bg-danger text-white' : 'bg-danger/12 text-danger hover:bg-danger/20'}`}
                data-testid="pet-record"
              >
                <span className={`h-2 w-2 rounded-full ${recording ? 'animate-pulse bg-white' : 'bg-danger'}`} aria-hidden />
                {recording ? 'Stop' : 'Record'}
              </button>
            }
            header={
              // Two tabs: the chat, and what is being (or was) recorded.
              <div className="flex gap-1 border-b border-border/60 px-3 pt-1.5" role="tablist" data-testid="pet-tabs">
                {(
                  [
                    ['chat', 'Chat', 'solar:chat-round-dots-linear'],
                    ['recording', 'Recording', 'solar:record-circle-linear'],
                    ['sent', 'Sent to agents', 'solar:plain-2-linear'],
                    ['tasks', 'Tasks', 'solar:checklist-minimalistic-linear'],
                  ] as const
                ).map(([t, name, icon]) => (
                  <button
                    key={t}
                    type="button"
                    role="tab"
                    aria-selected={tab === t}
                    aria-label={name}
                    title={name}
                    onClick={() => setTab(t)}
                    className={`relative -mb-px flex items-center border-b-2 px-3 py-1.5 ${tab === t ? 'border-brand-500 text-fg' : 'border-transparent text-fg-muted hover:text-fg'}`}
                    data-testid={`pet-tab-${t}`}
                  >
                    <UIcon name={icon} size={17} aria-hidden />
                    {t === 'recording' && recording && <span className="absolute right-1.5 top-1 h-1.5 w-1.5 animate-pulse rounded-full bg-danger" aria-hidden />}
                    {t === 'sent' && sentBusy && tab !== 'sent' && !sentNew && <span className="absolute right-1.5 top-1 h-1.5 w-1.5 animate-pulse rounded-full bg-brand-500" aria-hidden data-testid="sent-busy-dot" />}
                    {t === 'tasks' && (taskCount.data?.needsYou ?? 0) > 0 && tab !== 'tasks' && <span className="absolute right-1.5 top-1 h-2 w-2 rounded-full bg-warning" aria-hidden data-testid="tasks-dot" />}
                    {t === 'sent' && sentNew && tab !== 'sent' && <span className="absolute right-1.5 top-1 h-2 w-2 rounded-full bg-warning" aria-hidden data-testid="sent-new-dot" />}
                  </button>
                ))}
              </div>
            }
            replaceBody={
              tab === 'recording' ? (
                <RecordingTab meetingId={recId} recording={recording} onOpenNotes={() => act('show')} />
              ) : tab === 'sent' ? (
                <SentTab onOpen={(id) => send('open-session', { id })} onSeen={() => setSentSeen(sentMark)} />
              ) : tab === 'tasks' ? (
                <TasksTab onOpen={(t) => !t.sessionId.startsWith('me:') && send('open-session', { id: t.sessionId })} />
              ) : undefined
            }
          />
        </div>
      }
      {!chat && meeting && !answering && (
        // A calendar meeting: 5 minutes before, and at its start if you have
        // not joined. Join opens its call link; Join + take notes also records.
        <div className="mb-1 mr-1 max-w-[16rem] rounded-2xl border border-border/70 bg-bg-elevated/95 p-2.5 text-[12.5px] text-fg shadow-xl backdrop-blur" data-testid="pet-meeting" data-nudge={meeting.nudge}>
          <p className="text-[11px] font-medium text-brand-600">
            {recording ? (meeting.nudge === 'start' ? 'You have a meeting: it has started' : `You have a meeting · ${whenText(meeting.start, Date.now())}`) : meeting.nudge === 'start' ? "It's started: you haven't joined" : whenText(meeting.start, Date.now())}
          </p>
          <p className="mt-0.5 leading-snug">
            <span className="font-medium">{meeting.title || 'Meeting'}</span>
            <span className="text-fg-muted"> · {new Date(meeting.start).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}</span>
          </p>
          {!!meeting.attendees?.length && <p className="mt-0.5 truncate text-[11.5px] text-fg-muted">With {meeting.attendees.slice(0, 3).join(', ')}{meeting.attendees.length > 3 ? ` +${meeting.attendees.length - 3}` : ''}</p>}
          {recording && <p className="mt-1 text-[11px] text-fg-muted" data-testid="pet-meeting-recording-note">Still recording the one before: stop it to take notes here.</p>}
          {/* One row: Join · Join + take notes · Ignore. While recording, Join only. */}
          <div className="mt-2 flex flex-nowrap items-center gap-1 whitespace-nowrap text-[12px]" data-testid="pet-meeting-actions">
            {meeting.joinUrl && (
              <button type="button" onClick={() => answer('join')} className={`shrink-0 rounded-lg px-2 py-1 font-medium ${recording ? 'bg-brand-500 text-white' : 'bg-brand-500/12 text-brand-700 hover:bg-brand-500/20'}`} title={meeting.joinUrl} data-testid="pet-meeting-join">
                {recording ? 'Join?' : 'Join'}
              </button>
            )}
            {!recording && (
              <button type="button" onClick={() => answer('notes')} className="shrink-0 rounded-lg bg-brand-500 px-2 py-1 font-medium text-white" data-testid="pet-meeting-start" title={meeting.joinUrl ? 'Join the call and take notes in the background' : 'Take notes (no call link in the invite)'}>
                {meeting.joinUrl ? 'Join + take notes' : 'Take notes'}
              </button>
            )}
            <button type="button" onClick={() => answer('ignore')} className="shrink-0 rounded-lg px-2 py-1 text-fg-muted hover:bg-bg-muted" data-testid="pet-meeting-ignore" title="No more reminders for this meeting">
              {recording ? 'Not now' : 'Ignore'}
            </button>
          </div>
        </div>
      )}
      {!chat && !meeting && !answering && offer && !recording && (
        <div className="mb-1 mr-1 max-h-[calc(100vh-7rem)] max-w-[15rem] overflow-y-auto rounded-2xl border border-border/70 bg-bg-elevated/95 p-2.5 text-[12.5px] text-fg shadow-xl backdrop-blur" data-testid="pet-offer">
          <p className="mb-2 leading-snug">In a call? I can take notes and suggest answers.</p>
          <div className="flex gap-1.5">
            <button type="button" onClick={() => act('meeting')} className="rounded-lg bg-brand-500 px-2.5 py-1 font-medium text-white">
              Take notes
            </button>
            <button type="button" onClick={() => setOffer(false)} className="rounded-lg px-2.5 py-1 text-fg-muted hover:bg-bg-muted">
              Not now
            </button>
          </div>
        </div>
      )}
      {approving && (
        <PetApprovalCard
          approval={approving}
          done={approvals.done && approvals.done.a.id === approving.id ? approvals.done : null}
          more={approvals.more}
          busy={approvals.busy}
          onDecide={(d) => approvals.decide(approving, d)}
          onClose={approvals.clear}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {asking && (
        <PetAskCard
          ask={asking}
          more={petAsk.more}
          onClose={() => (petAsk.release(), petAsk.dismiss(asking))}
          onAnswered={petAsk.answered}
          {...closeAllProps}
          onOpen={(id) => (send('open-session', { id }), petAsk.dismiss(asking))}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {routined && (
        <PetRoutineCard
          run={routined}
          more={petRoutine.more}
          onClose={() => petRoutine.dismiss(routined)}
          onOpen={(id) => (send('inbox-item', { id }), petRoutine.dismiss(routined))}
          onOpenSession={(id) => (send('open-session', { id }), petRoutine.dismiss(routined))}
          {...closeAllProps}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {editing && (
        <PetEditCard
          edit={editing}
          more={petEdit.more}
          onClose={() => petEdit.dismiss(editing)}
          onAnswer={(rules) => petEdit.answer(editing, rules)}
          {...closeAllProps}
          onFinished={() => petEdit.finish(editing)}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {drafting && (
        <PetDraftCard
          draft={drafting}
          more={petDraft.more}
          onClose={() => petDraft.dismiss(drafting)}
          onOpen={(id) => (send('inbox-item', { id }), petDraft.dismiss(drafting))}
          {...closeAllProps}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {news && (
        <PetNewsCard
          news={news}
          onClose={petNews.clear}
          {...closeAllProps}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
          // In the main window: the message, its reply box, or the hand-over.
          onOpen={(id) => send('inbox-item', { id })}
          onReply={(id) => send('inbox-item', { id, then: 'reply' })}
          onHandover={(id) => send('inbox-item', { id, then: 'handover' })}
        />
      )}
      {briefing && (
        <PetBriefingCard
          brief={briefing}
          onClose={() => morning.seen(briefing)}
          onOpenChat={() => (morning.seen(briefing), setChat(true))}
          {...closeAllProps}
          className="mb-1 mr-1 !w-auto max-w-[19.5rem]"
        />
      )}
      {!chat && !answering && !offer && !meeting && !news && !briefing && !approving && !asking && bubble && (
        <button
          type="button"
          onClick={() => (setBubble(null), setChat(true))}
          className="mb-1 mr-1 max-h-[calc(100vh-7rem)] max-w-[15rem] overflow-y-auto whitespace-pre-wrap break-words rounded-2xl border border-border/70 bg-bg-elevated/95 p-2.5 text-left text-[12.5px] leading-snug text-fg shadow-xl backdrop-blur"
          data-testid="pet-bubble"
        >
          {bubble}
        </button>
      )}
      <button
        type="button"
        aria-label={recording ? 'Recording: Switchboard' : chat ? 'Close the assistant' : 'Switchboard: ask, talk or take notes'}
        title={chat ? 'Close' : 'Ask, talk or take notes · drag to move'}
        // Drag to move it anywhere; a click (no movement) opens the chat.
        onPointerDown={(e) => {
          drag.current = { x: e.screenX ?? e.clientX, y: e.screenY ?? e.clientY, moved: false };
          (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
          // The shell notes where the cursor and the panel are now, and follows the cursor itself from here.
          send('drag-start');
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (!d) return;
          // Screen coordinates: the panel moves under the pointer, so
          // positions inside it would not change while dragging.
          const sx = e.screenX ?? e.clientX;
          const sy = e.screenY ?? e.clientY;
          const dx = sx - d.x;
          const dy = sy - d.y;
          if (!d.moved && Math.hypot(dx, dy) < 4) return;
          d.moved = true;
          d.x = sx;
          d.y = sy;
          send('move', { dx, dy });
        }}
        onPointerUp={() => {
          const d = drag.current;
          drag.current = null;
          if (d) send('drag-end');
          if (d && !d.moved) (pet.pat(), setOffer(false), setChat((v) => !v));
        }}
        // A press that is cancelled (the system took the pointer) ends the drag too, or the pet would keep following.
        onPointerCancel={() => {
          if (drag.current) send('drag-end');
          drag.current = null;
        }}
        className="relative grid h-14 w-14 shrink-0 cursor-grab touch-none place-items-center active:cursor-grabbing"
        data-testid="pet-button"
      >
        <PetFrame kind={kind} anim={pet.anim} frame={pet.frame} size={52} id="floating" />
        {recording && <span className="absolute right-1 top-1 h-3 w-3 animate-pulse rounded-full bg-danger ring-2 ring-bg-elevated" aria-hidden />}
      </button>
    </div>
    </PetSideContext.Provider>
  );
}

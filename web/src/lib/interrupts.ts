import { useEffect, useState } from 'react';

/**
 * What may interrupt you: one switch per kind of thing the pet or a banner can tell you, kept on this Mac.
 *
 * The pet and the banners used to have a single on/off each. Someone who wanted to hear about an agent's question but not
 * about every finished turn had no way to say so. Each kind here is its own switch (Preferences, Notifications).
 *
 * A switched-off kind makes nothing at all: no card, no hop, no banner, no in-app toast. The thing itself is untouched: a
 * new message is still in the Inbox, an agent's answer is still in its session, a draft is still in the drafts list.
 *
 * Not switchable: a send an agent is waiting for you to approve. The agent is blocked on it, and this is the only place it is
 * shown while the pet is up, so silencing it would leave work stuck with nothing on screen to say so.
 */

export type InterruptKind =
  | 'news' // a new message arrives (the pet's card)
  | 'asks' // an agent asks you something
  | 'done' // an agent finished a turn
  | 'failed' // a step an agent ran failed, or it stopped with an error
  | 'drafts' // a draft an agent left for you
  | 'routines' // a routine finished
  | 'briefing' // the morning briefing
  | 'meetings' // a meeting about to start
  | 'calls'; // you are on a call: take notes?

export interface InterruptInfo {
  kind: InterruptKind;
  label: string;
  /** One line: what it is, and what you lose by switching it off. */
  help: string;
  /** Whether it is on until the person switches it off. Every kind starts on, as it always was: this only lets people choose. */
  on: boolean;
  group: 'messages' | 'agents' | 'day';
}

export const INTERRUPTS: InterruptInfo[] = [
  { kind: 'news', label: 'A new message arrives', help: 'The pet hops and shows who wrote and what to do. Which messages count is set per account below.', on: true, group: 'messages' },
  { kind: 'asks', label: 'An agent asks you something', help: 'A question an agent is waiting on. It stays in that agent either way.', on: true, group: 'agents' },
  { kind: 'done', label: 'An agent finishes', help: '"Is done" for every finished turn. The busiest one when several agents are working.', on: true, group: 'agents' },
  { kind: 'failed', label: 'An agent hits a problem', help: 'A step failed or it stopped with an error. Often it carries on by itself.', on: true, group: 'agents' },
  { kind: 'drafts', label: 'A draft is ready', help: 'A reply an agent or a routine left for you to read and send.', on: true, group: 'agents' },
  { kind: 'routines', label: 'A routine finishes', help: 'What a routine did, with a draft or a report.', on: true, group: 'agents' },
  { kind: 'briefing', label: 'The morning briefing', help: 'Once a day. It is kept in the pet\'s chat either way.', on: true, group: 'day' },
  { kind: 'meetings', label: 'A meeting is about to start', help: 'Five minutes before and at the start, with Join and Take notes.', on: true, group: 'day' },
  { kind: 'calls', label: 'You join a call', help: 'The pet offers to take notes when it hears a call start.', on: true, group: 'day' },
];

const KEY = 'dispatch.interrupts';
export const INTERRUPTS_EVENT = 'dispatch:interrupts';

type Stored = Partial<Record<InterruptKind, boolean>>;

function read(): Stored {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return {};
    const v = JSON.parse(raw) as unknown;
    return v && typeof v === 'object' ? (v as Stored) : {};
  } catch {
    return {};
  }
}

/** Whether this kind may interrupt you now. */
export function interruptOn(kind: InterruptKind): boolean {
  const stored = read()[kind];
  if (typeof stored === 'boolean') return stored;
  return INTERRUPTS.find((i) => i.kind === kind)?.on ?? true;
}

export function setInterrupt(kind: InterruptKind, on: boolean) {
  try {
    localStorage.setItem(KEY, JSON.stringify({ ...read(), [kind]: on }));
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(INTERRUPTS_EVENT));
}

/** Everything off (quiet mode) or everything back on. */
export function setAllInterrupts(on: boolean) {
  try {
    localStorage.setItem(KEY, JSON.stringify(Object.fromEntries(INTERRUPTS.map((i) => [i.kind, on]))));
  } catch {
    /* not kept */
  }
  window.dispatchEvent(new Event(INTERRUPTS_EVENT));
}

/** Whether this kind may interrupt you, following the switch live (this window, another window, another tab). */
export function useInterrupt(kind: InterruptKind): boolean {
  const [on, setOn] = useState(() => interruptOn(kind));
  useEffect(() => {
    const changed = () => setOn(interruptOn(kind));
    changed();
    window.addEventListener(INTERRUPTS_EVENT, changed);
    window.addEventListener('storage', changed);
    return () => (window.removeEventListener(INTERRUPTS_EVENT, changed), window.removeEventListener('storage', changed));
  }, [kind]);
  return on;
}

/**
 * What the pet said in a popup, kept in its chat.
 *
 * The floating pet shows a new message or a bubble for a minute and then it is
 * gone, so "what was that last one?" had no answer. Each popup is now also added
 * to the chat as an assistant message, once, so the last bubble is there to read
 * (and its actions to use) when the chat is opened.
 */

export const PET_NOTE_EVENT = 'pet:note';

export interface PetNote {
  /** Stable, so the same popup is kept once (an Inbox item id, or the bubble's text). */
  id: string;
  /** What to show, Markdown. */
  text: string;
  /** An Inbox item it is about, to open or act on from the chat. */
  itemId?: string;
}

export function sayInChat(n: PetNote) {
  window.dispatchEvent(new CustomEvent<PetNote>(PET_NOTE_EVENT, { detail: n }));
}

/** The chat text for a routine that ended. */
export function routineNoteText(state: string, subject: string, routine?: string): string {
  const what = state === 'draft_ready' ? 'Draft ready' : state === 'reported' ? 'Reported back' : state === 'failed' ? 'Could not start' : state === 'timed_out' ? 'Did not finish' : 'Finished, no draft';
  return `**${what}**: ${subject.trim() || '(no subject)'}${routine ? `\n\nRoutine: ${routine}` : ''}`;
}

/** The chat text for a draft an agent left. */
export function draftNoteText(subject: string, to?: string): string {
  return `**Draft ready**: ${subject.trim() || '(no subject)'}${to ? `\n\nTo ${to}` : ''}`;
}

/** The chat text for a new-message card: who, and the one-line read. */
export function newsNoteText(sender: string, line: string, count = 1): string {
  const who = sender.trim() || 'New message';
  return `**${who}**${count > 1 ? ` (+${count - 1} more)` : ''}\n\n${line.trim()}`;
}

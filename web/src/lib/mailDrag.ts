/**
 * Drag emails to a folder (Gmail labels, Outlook folders), as in Gmail and
 * Outlook. The list's rows start the drag; the rail's folders take the drop
 * and announce it with MOVE_EVENT, which the Inbox page carries out (with
 * undo). The dragged emails are kept here while dragging, because a drop
 * target cannot read the drag's data until the drop: it needs to know the
 * account to say yes (an email moves only within its own account).
 */

export const MOVE_EVENT = 'dispatch:move-items';
export const DRAG_TYPE = 'application/x-dispatch-mail';

export interface MailDrag {
  ids: string[];
  /** The account ("gmail", "gmail~2", "outlook"...). */
  conn: string;
}

export interface MoveRequest extends MailDrag {
  /** Folder or label id (Gmail label id, Outlook folder id, INBOX). */
  to: string;
  /** Its name, for "Moved to …". */
  name: string;
}

let current: MailDrag | null = null;

export function startMailDrag(e: React.DragEvent, drag: MailDrag, label: string) {
  current = drag;
  e.dataTransfer.effectAllowed = 'move';
  e.dataTransfer.setData(DRAG_TYPE, JSON.stringify(drag));
  e.dataTransfer.setData('text/plain', label);
}

export function endMailDrag() {
  current = null;
}

/** The emails being dragged, when they can go to a folder of this account. */
export function dragFor(conn: string): MailDrag | null {
  return current && current.conn === conn ? current : null;
}

export function readDrop(e: React.DragEvent): MailDrag | null {
  try {
    const raw = e.dataTransfer.getData(DRAG_TYPE);
    if (raw) return JSON.parse(raw) as MailDrag;
  } catch {
    /* not ours */
  }
  return current;
}

export function requestMove(m: MoveRequest) {
  window.dispatchEvent(new CustomEvent<MoveRequest>(MOVE_EVENT, { detail: m }));
}

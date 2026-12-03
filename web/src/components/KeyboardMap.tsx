import { Kbd, Modal } from '@equal-work/ui';
import { useEffect, useState } from 'react';

/**
 * The keyboard map (Inbox v2, E4): press ? anywhere (not while typing) to see
 * every shortcut, grouped by where it works. Desktop only (a phone has no
 * keyboard to use them with).
 */
const GROUPS: { title: string; keys: [string, string][] }[] = [
  {
    title: 'Everywhere',
    keys: [
      ['⌘ K', 'Find a session, page or action'],
      ['⌘ J', 'Open or minimise the assistant'],
      ['⌘ N', 'New session'],
      ['⌘ ⌥ 1–6', 'Switch area (Inbox, Sessions, Tasks, …)'],
      ['⌘ F', 'Find on this page'],
      ['⌘ Z / ⇧ ⌘ Z', 'Undo / redo (Inbox and Tasks)'],
      ['?', 'This list'],
    ],
  },
  {
    title: 'Inbox',
    keys: [
      ['j / k', 'Next / previous message'],
      ['r', 'Reply (opens the reply box)'],
      ['e', 'Done (or move back to the inbox)'],
      ['s', 'Snooze'],
      ['t', 'Make it a task'],
      ['h', 'Hand over to an agent'],
      ['y', 'Archive (Gmail, Outlook)'],
      ['#', 'Delete (Gmail, Outlook)'],
      ['b', "Today's brief"],
      ['n', 'Take meeting notes'],
      ['*', 'Star, or save a chat for later'],
      ['c', 'New email'],
      ['o', 'Open in Gmail, Slack, Outlook or Teams'],
      ['x', 'Select (⇧ x for a range)'],
      ['/', 'Search'],
      ['Esc', 'Clear the selection'],
    ],
  },
  {
    title: 'Sessions and tabs',
    keys: [
      ['⌘ 1–9', 'Go to tab'],
      ['⌃ Tab / ⌃ ⇧ Tab', 'Next / previous tab'],
      ['⌘ W', 'Close tab'],
      ['⇧ ⌘ T', 'Reopen closed tab'],
      ['⌘ P', 'Keep tab open (pin)'],
    ],
  },
  {
    title: 'Writing',
    keys: [
      ['↵', 'Send (chats, the assistant)'],
      ['⇧ ↵', 'New line'],
      ['⌘ ↵ / ⇧ ↵', 'Send an email'],
      ['⌘ B / ⌘ I', 'Bold / italic'],
      ['@', 'Mention someone (Slack, Teams)'],
      [':', 'Emoji (Slack)'],
    ],
  },
  {
    title: 'Tasks',
    keys: [['⌘-click', 'Select tasks to complete or close together']],
  },
];

function typing(el: Element | null): boolean {
  const t = el as HTMLElement | null;
  return !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable);
}

/** All shortcuts, grouped: Preferences → Keyboard shortcuts, and the ? map. */
export function ShortcutGroups() {
  return (
    <div className="grid gap-x-8 gap-y-5 sm:grid-cols-2" data-testid="keyboard-map">
      {GROUPS.map((g) => (
        <section key={g.title}>
          <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">{g.title}</h3>
          <ul className="space-y-1">
            {g.keys.map(([k, what]) => (
              <li key={k + what} className="flex items-center justify-between gap-3 text-[13px]">
                <span className="text-fg-muted">{what}</span>
                <span className="flex shrink-0 gap-1">
                  {k.split(' / ').map((part, i) => (
                    <span key={i} className="flex items-center gap-1">
                      {i > 0 && <span className="text-fg-subtle">/</span>}
                      <Kbd size="sm">{part}</Kbd>
                    </span>
                  ))}
                </span>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

export function KeyboardMap() {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === '?' && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(document.activeElement)) {
        e.preventDefault();
        setOpen((v) => !v);
      }
    };
    const show = () => setOpen(true);
    window.addEventListener('keydown', onKey);
    window.addEventListener('dispatch:keyboard-map', show);
    return () => (window.removeEventListener('keydown', onKey), window.removeEventListener('dispatch:keyboard-map', show));
  }, []);
  return (
    <Modal open={open} onClose={() => setOpen(false)} title="Keyboard shortcuts" size="lg">
      <ShortcutGroups />
    </Modal>
  );
}

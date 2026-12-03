import { api } from './api';

/**
 * When a pet proposal's page is no longer open.
 *
 * The pet writes a proposal for the page that was open when it answered ("inbox.done", "inbox.handover"). If you
 * have gone to another page by the time you press Approve, that page's action is gone, and the card used to fail with
 * "That belongs to a page that is not open". For most of them the SAME work is a server tool the app already has, so
 * this maps the page action onto that tool and runs it from anywhere: your yes is the approval, and the page being
 * open never mattered.
 *
 * Only actions whose server tool takes the same input (after the small renames below) are listed. Actions that are
 * about the screen itself (open this message, change the layout, search the list) have no tool and no meaning without
 * their page, so they keep the old message.
 */

type Params = Record<string, unknown>;

const ids = (p: Params): string[] => {
  const list = Array.isArray(p.ids) ? p.ids.map(String) : typeof p.id === 'string' && p.id ? [p.id] : [];
  if (!list.length) throw new Error('Say which message.');
  return list;
};
const str = (v: unknown, d = '') => String(v ?? d);
const list = (v: unknown): string[] => (Array.isArray(v) ? v.map(String) : String(v ?? '').split(/[,;]+/)).map((x) => x.trim()).filter(Boolean);
const meetingId = (p: Params) => ({ id: str(p.id).replace(/^meeting-/, '') });

/** page action type -> the server tool and how its params become the tool's args. */
const MAP: Record<string, { tool: string; args: (p: Params) => Params }> = {
  'inbox.done': { tool: 'inbox_done', args: (p) => ({ ids: ids(p) }) },
  'inbox.reopen': { tool: 'inbox_reopen', args: (p) => ({ ids: ids(p) }) },
  'inbox.task': { tool: 'inbox_make_task', args: (p) => ({ ids: ids(p) }) },
  'inbox.read': { tool: 'inbox_mark_read', args: (p) => ({ ids: ids(p), read: p.read !== false && p.read !== 'false' }) },
  'inbox.handover': { tool: 'inbox_handover', args: (p) => ({ id: ids(p)[0], instruction: str(p.instruction), session_id: str(p.sessionId) }) },
  'inbox.reply': {
    tool: 'inbox_reply',
    args: (p) => {
      const text = str(p.text).trim();
      if (!text) throw new Error('The reply is empty.');
      return { id: ids(p)[0], text, ...(p.note === true || p.note === 'true' ? { note: true } : {}) };
    },
  },
  'inbox.remindNoReply': { tool: 'inbox_remind_no_reply', args: (p) => ({ id: str(p.id), days: str(p.days, '3') }) },
  'inbox.file': { tool: 'inbox_file', args: (p) => ({ id: ids(p)[0], space: str(p.space), issue: str(p.issue) }) },
  'inbox.space_rename': { tool: 'inbox_space_rename', args: (p) => ({ space: str(p.space), issue: str(p.issue), name: str(p.name) }) },
  'inbox.spaces_sort': { tool: 'inbox_spaces_sort', args: (p) => p },
  'inbox.snooze': {
    tool: 'inbox_snooze',
    args: (p) => {
      const until = new Date(str(p.until));
      if (Number.isNaN(until.getTime()) || until.getTime() < Date.now()) throw new Error('Needs a time in the future.');
      return { ids: ids(p), until: until.toISOString().replace(/\.\d{3}Z$/, 'Z') };
    },
  },
  'slack.message': {
    tool: 'slack_message',
    args: (p) => {
      const to = str(p.to).trim();
      const text = str(p.text).trim();
      if (!to) throw new Error('Say who to message.');
      if (!text) throw new Error('The message is empty.');
      return { to, text };
    },
  },
  'teams.message': {
    tool: 'teams_message',
    args: (p) => {
      const to = str(p.to).trim();
      const text = str(p.text).trim();
      if (!to.includes('@')) throw new Error('Give their work email.');
      if (!text) throw new Error('The message is empty.');
      return { to, text, ...(p.account ? { account: str(p.account) } : {}) };
    },
  },
  'inbox.forward': {
    tool: 'inbox_forward',
    args: (p) => {
      const to = (Array.isArray(p.to) ? p.to : str(p.to).split(/[,;\s]+/))
        .map((a) => String(a).trim())
        .filter((a) => /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(a.replace(/^.*<|>$/g, '')));
      if (!to.length) throw new Error('Say who to forward it to (an email address).');
      return { id: ids(p)[0], to, text: str(p.text).trim() };
    },
  },
  'inbox.leave_out': {
    tool: 'inbox_leave_out',
    args: (p) => {
      const rule = str(p.rule).trim();
      if (rule.length < 2) throw new Error('Needs a rule.');
      return { source: str(p.source), rule };
    },
  },
  'mail.pin': { tool: 'mail_pin_folder', args: (p) => ({ account: str(p.account), folder: str(p.folder), name: str(p.name), pin: str(p.pin, 'true') }) },
  'mail.folders': { tool: 'mail_folders', args: (p) => p },
  'inbox.actions': { tool: 'inbox_actions', args: (p) => p },
  'inbox.action_save': {
    tool: 'inbox_action_save',
    args: (p) => ({ id: p.id ? str(p.id) : '', name: str(p.name), mode: str(p.mode, 'reply'), addTo: list(p.addTo), addCc: list(p.addCc), text: str(p.text), generate: str(p.generate, 'false'), keywords: list(p.keywords) }),
  },
  'inbox.action_delete': { tool: 'inbox_action_delete', args: (p) => ({ id: str(p.id) }) },
  'inbox.spaces': { tool: 'inbox_spaces', args: (p) => p },
  'connectors.freshdesk': { tool: 'connect_freshdesk', args: (p) => ({ domain: str(p.domain), key: str(p.key) }) },
  'connectors.import': { tool: 'connectors_import', args: (p) => ({ path: str(p.path) }) },
  'connectors.setup': { tool: 'connectors_setup', args: (p) => p },
  'github.connect': { tool: 'github_connect', args: (p) => p },
  'meeting.list': { tool: 'meeting_list', args: (p) => p },
  'meeting.read': { tool: 'meeting_read', args: (p) => p },
  'meeting.suggest': { tool: 'meeting_suggest', args: (p) => p },
  'mail.archive': { tool: 'mail_archive', args: (p) => ({ ids: ids(p) }) },
  'mail.trash': { tool: 'mail_trash', args: (p) => ({ ids: ids(p) }) },
  'mail.star': { tool: 'mail_star', args: (p) => ({ ids: ids(p) }) },
  'mail.move': { tool: 'mail_move', args: (p) => ({ ids: ids(p), folder: str(p.folder), name: str(p.name) }) },
  'mail.unsubscribe': { tool: 'mail_unsubscribe', args: (p) => ({ id: str(p.id) }) },
  'slack.react': { tool: 'slack_react', args: (p) => ({ id: ids(p)[0], emoji: str(p.emoji, 'white_check_mark') }) },
  'meeting.stop': { tool: 'meeting_stop', args: meetingId },
  'meeting.tasks': { tool: 'meeting_tasks', args: meetingId },
  'tasks.add': { tool: 'tasks_add', args: (p) => ({ title: str(p.title).trim(), detail: str(p.detail) }) },
  'tasks.complete': { tool: 'tasks_complete', args: (p) => ({ ids: (Array.isArray(p.ids) ? p.ids : []).map(String) }) },
  'tasks.reopen': { tool: 'tasks_reopen', args: (p) => ({ ids: (Array.isArray(p.ids) ? p.ids : []).map(String) }) },
  'tasks.close': { tool: 'tasks_close', args: (p) => ({ ids: (Array.isArray(p.ids) ? p.ids : []).map(String) }) },
};

/** Whether this page action can still be done, from any page, through its server tool. */
export function hasToolTwin(type: string): boolean {
  return type in MAP;
}

/** Run a page action's server twin. Throws what the tool says; refreshes what the app shows after. */
export async function runToolTwin(type: string, params: Params): Promise<string> {
  const m = MAP[type];
  if (!m) throw new Error(`No way to run ${type} from here.`);
  const r = await api.runTool(m.tool, m.args(params ?? {}));
  window.dispatchEvent(new Event('dispatch:tool-ran'));
  return r.text;
}

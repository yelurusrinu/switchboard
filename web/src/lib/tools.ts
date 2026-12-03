import { api } from './api';
import type { AssistantActionSpec } from './assistant';

/**
 * An assistant action that runs a server tool (MCP Phase 0).
 *
 * The page keeps its action names, descriptions and cards, so the assistant
 * looks and asks exactly as before; what runs is the server's tool, the same
 * one any MCP client gets. `args` maps the model's params onto the tool's
 * inputs, and `after` refreshes what the page shows.
 */
export function toolAction(
  spec: Omit<AssistantActionSpec, 'run'> & {
    tool: string;
    args?: (params: Record<string, unknown>) => Record<string, unknown>;
    after?: (params: Record<string, unknown>, text: string) => void;
  },
): AssistantActionSpec {
  const { tool, args, after, ...rest } = spec;
  return {
    ...rest,
    run: async (params) => {
      const r = await api.runTool(tool, args ? args(params) : params);
      after?.(params, r.text);
      return r.text;
    },
  };
}

/**
 * Any app tool as an action, from any page ("tool.slack_message"): what the
 * pet proposes when the page itself has no such action (assistant_tools.go
 * offers them). It runs only from its card, after the person's yes; the
 * Inbox and lists refresh after.
 */
export function toolSpec(type: string): AssistantActionSpec | undefined {
  if (!type.startsWith('tool.')) return undefined;
  const tool = type.slice(5);
  if (!/^[a-z][a-z0-9_]{1,60}$/.test(tool)) return undefined;
  return {
    type,
    description: tool.replace(/_/g, ' '),
    confirm: true,
    run: async (params) => {
      const r = await api.runTool(tool, params);
      window.dispatchEvent(new Event('dispatch:tool-ran'));
      return r.text;
    },
  };
}

/**
 * Email the pet proposes to SEND can also be kept as a DRAFT in the person's own
 * mail account, to finish there. Which tool does that, for which proposal:
 *
 *   tool.mail_send       a new email       -> mail_draft
 *   inbox.reply / tool.inbox_reply  on an email thread -> inbox_reply_draft
 *
 * Only email has drafts (Gmail, Outlook): a Slack or Teams message, a GitHub
 * comment and a Freshdesk reply do not, so they get no Draft button. A reply
 * is an email only when its item id says so.
 */
export function draftToolFor(type: string, params?: Record<string, unknown>): { tool: string; args: Record<string, unknown> } | null {
  const p = params ?? {};
  if (type === 'tool.mail_send') {
    const text = String(p.text ?? '').trim();
    if (!text) return null;
    return { tool: 'mail_draft', args: { from: p.from, to: p.to, cc: p.cc, subject: p.subject, text } };
  }
  if (type === 'inbox.reply' || type === 'tool.inbox_reply') {
    const raw = Array.isArray(p.ids) ? p.ids[0] : (p.id ?? (p as { ids?: unknown }).ids);
    const id = String(raw ?? '');
    const text = String(p.text ?? '').trim();
    if (!text || !/^(gmail-thread-|outlook-conv-)/.test(id) || p.note === true || p.note === 'true') return null;
    return { tool: 'inbox_reply_draft', args: { id, text } };
  }
  return null;
}

/** Keep a proposed email as a draft instead of sending it. Returns the confirmation line. */
export async function saveProposalAsDraft(type: string, params?: Record<string, unknown>): Promise<string> {
  const d = draftToolFor(type, params);
  if (!d) throw new Error('This cannot be kept as a draft.');
  const r = await api.runTool(d.tool, d.args);
  window.dispatchEvent(new Event('dispatch:tool-ran'));
  return r.text;
}

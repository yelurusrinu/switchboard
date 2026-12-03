import type { InboxItem, ViewSchedule, ViewSource } from './api';

/**
 * The logic behind the new-view wizard: what to suggest from the person's own inbox, some ideas for when there is not
 * enough to go on, and how the answers become the prompt the pet writes the view from. Pure, so it is easy to check.
 */

export type WizardLine = 'from' | 'last' | 'owes' | 'next' | 'dates';
export type WizardRange = 'today' | 'week' | 'month' | 'open';
export type WizardGroup = 'who' | 'topic' | 'newest';

export const LINE_LABELS: Record<WizardLine, string> = {
  from: 'Who it is from',
  last: 'The last thing they said',
  owes: 'Who owes whom a reply',
  next: 'What to say or do next',
  dates: 'Deadlines and amounts',
};
const LINE_PHRASES: Record<WizardLine, string> = {
  from: 'who it is from',
  last: 'the last thing they said',
  owes: 'who owes whom a reply',
  next: 'what to say or do next',
  dates: 'any deadline or amount',
};
export const RANGE_LABELS: Record<WizardRange, string> = { today: 'Today', week: 'This week', month: 'This month', open: 'Everything still open' };
const RANGE_PHRASES: Record<WizardRange, string> = { today: 'only today', week: 'the last 7 days', month: 'the last 30 days', open: 'everything still open, however old' };
export const GROUP_LABELS: Record<WizardGroup, string> = { who: 'By person or company', topic: 'By topic', newest: 'Newest first' };
const GROUP_PHRASES: Record<WizardGroup, string> = { who: 'by person or company', topic: 'by topic', newest: 'newest first, with no grouping' };

/** What a view starts from: a plain sentence of what it is about, and sensible answers to the questions. */
export interface ViewIdea {
  id: string;
  title: string;
  /** One sentence: what the view is about. The start of the prompt. */
  about: string;
  icon: string;
  lines: WizardLine[];
  range: WizardRange;
  group: WizardGroup;
  sources: ViewSource[];
  schedule: ViewSchedule;
}

/** A suggestion made from the person's own mail, with the reason it was made. */
export interface ViewSuggestion extends ViewIdea {
  reason: string;
  /** How much it matters, to order the cards. */
  weight: number;
}

/** Ideas that work for anyone, shown when the inbox gives little to go on and always under "Or start from an idea". */
export const VIEW_IDEAS: ViewIdea[] = [
  {
    id: 'idea-accounts',
    title: 'My accounts',
    about: 'Each customer or account I am working with',
    icon: 'solar:buildings-2-linear',
    lines: ['last', 'owes', 'next'],
    range: 'month',
    group: 'who',
    sources: ['mail', 'meetings', 'calendar'],
    schedule: '',
  },
  {
    id: 'idea-chase',
    title: 'Chasing replies',
    about: 'Every conversation where I wrote last and nobody has answered',
    icon: 'solar:hourglass-linear',
    lines: ['from', 'last', 'next'],
    range: 'open',
    group: 'newest',
    sources: ['mail'],
    schedule: 'daily',
  },
  {
    id: 'idea-week',
    title: 'My week ahead',
    about: 'My meetings and deadlines for the week, with a line of prep for each',
    icon: 'solar:calendar-linear',
    lines: ['dates', 'next'],
    range: 'week',
    group: 'newest',
    sources: ['calendar', 'meetings', 'tasks', 'mail'],
    schedule: 'weekly',
  },
  {
    id: 'idea-digest',
    title: 'Newsletters in one paragraph',
    about: 'The newsletters and automated mail I have not read, summed up in one paragraph with links',
    icon: 'solar:letter-opened-linear',
    lines: ['last'],
    range: 'week',
    group: 'topic',
    sources: ['mail'],
    schedule: 'weekly',
  },
];

const GENERIC = new Set(['gmail.com', 'googlemail.com', 'outlook.com', 'hotmail.com', 'yahoo.com', 'icloud.com', 'live.com', 'proton.me', 'protonmail.com']);
const TLDISH = new Set(['com', 'in', 'co', 'org', 'net', 'io', 'ai', 'uk', 'bank', 'gov', 'edu', 'app', 'dev', 'tech']);

/** The company a mail address stands for: "hdfc.bank.in" is "HDFC", "ripplehire.com" is "Ripplehire". Empty for a personal address. */
export function companyOf(address: string): string {
  const domain = address.split('@')[1]?.toLowerCase().trim() ?? '';
  if (!domain || GENERIC.has(domain)) return '';
  const labels = domain.split('.').filter(Boolean);
  while (labels.length > 1 && TLDISH.has(labels[labels.length - 1])) labels.pop();
  const name = labels[labels.length - 1] ?? '';
  if (!name) return '';
  return name.length <= 4 ? name.toUpperCase() : name.charAt(0).toUpperCase() + name.slice(1);
}

function newestFromAddress(it: InboxItem): string {
  const content = it.fullContent ?? '';
  const froms = [...content.matchAll(/^From: .*?<([^>]+@[^>]+)>/gm)];
  if (froms.length) return froms[froms.length - 1][1];
  return /[^\s<>"]+@[^\s<>"]+/.exec(it.sender ?? '')?.[0] ?? '';
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/**
 * What to suggest from this person's mail and chats: the companies that fill their inbox, replies they are chasing, what the AI
 * read called urgent, code waiting on them, a pile of newsletters. Only what there is enough of to matter (a few of each), at
 * most four, most weighty first, and never a name that is already one of their views.
 */
export function suggestViews(items: InboxItem[], haveTitles: string[] = []): ViewSuggestion[] {
  const out: ViewSuggestion[] = [];
  const pending = items.filter((i) => i.status === 'pending');

  const byCompany = new Map<string, { n: number; domain: string }>();
  for (const i of pending) {
    if ((i.source !== 'gmail' && i.source !== 'outlook') || i.kind !== 'client') continue;
    const addr = newestFromAddress(i);
    const company = companyOf(addr);
    if (!company) continue;
    const cur = byCompany.get(company) ?? { n: 0, domain: addr.split('@')[1] ?? '' };
    cur.n += 1;
    byCompany.set(company, cur);
  }
  for (const [company, v] of [...byCompany.entries()].sort((a, b) => b[1].n - a[1].n).slice(0, 2)) {
    if (v.n < 5) continue;
    out.push({
      id: `co-${company.toLowerCase()}`,
      title: `Everything from ${company}`,
      about: `Every conversation with people at ${company} (${v.domain})`,
      icon: 'solar:buildings-2-linear',
      lines: ['last', 'owes', 'next'],
      range: 'open',
      group: 'who',
      sources: ['mail'],
      schedule: 'daily',
      reason: `${plural(v.n, 'message')} from ${v.domain} wait on you`,
      weight: v.n,
    });
  }

  const chasing = items.filter((i) => i.status === 'done' && i.awaitingSince).length;
  if (chasing >= 3) {
    out.push({ ...VIEW_IDEAS[1], id: 'sg-chase', reason: `You wrote last in ${plural(chasing, 'conversation')} with no answer`, weight: chasing });
  }

  const urgent = pending.filter((i) => i.triage && !i.triage.stale && i.triage.urgency === 'high').length;
  if (urgent >= 2) {
    out.push({
      id: 'sg-urgent',
      title: 'What is urgent, and why',
      about: 'Everything the AI read marks as urgent, with the reason it is urgent',
      icon: 'solar:danger-triangle-linear',
      lines: ['from', 'last', 'next'],
      range: 'open',
      group: 'newest',
      sources: ['mail', 'tasks'],
      schedule: 'daily',
      reason: `${plural(urgent, 'message')} read as urgent right now`,
      weight: urgent * 2,
    });
  }

  const code = pending.filter((i) => i.source === 'github').length;
  if (code >= 3) {
    out.push({
      id: 'sg-code',
      title: 'Code waiting on me',
      about: 'The pull requests, reviews and mentions on GitHub that are waiting on me, the most blocking first',
      icon: 'solar:code-square-linear',
      lines: ['from', 'last', 'next'],
      range: 'open',
      group: 'topic',
      sources: ['github'],
      schedule: 'daily',
      reason: `${plural(code, 'GitHub item')} wait on you`,
      weight: code,
    });
  }

  const noise = pending.filter((i) => i.kind === 'newsletter' || i.kind === 'automated').length;
  if (noise >= 10) {
    out.push({ ...VIEW_IDEAS[3], id: 'sg-noise', reason: `${noise} newsletters and automated messages are piling up`, weight: Math.round(noise / 2) });
  }

  const chat = pending.filter((i) => i.source === 'slack' && (i.mentioned || i.channel === 'Direct message')).length;
  if (chat >= 5) {
    out.push({
      id: 'sg-chat',
      title: 'Slack answers I owe',
      about: 'The Slack messages and mentions where someone is waiting for my answer',
      icon: 'solar:chat-round-line-linear',
      lines: ['from', 'last', 'next'],
      range: 'week',
      group: 'who',
      sources: ['chat'],
      schedule: '',
      reason: `${plural(chat, 'Slack message')} are addressed to you`,
      weight: chat,
    });
  }

  const have = new Set(haveTitles.map((t) => t.trim().toLowerCase()));
  return out
    .filter((s) => !have.has(s.title.toLowerCase()))
    .sort((a, b) => b.weight - a.weight)
    .slice(0, 4);
}

export interface WizardAnswers {
  about: string;
  lines: WizardLine[];
  range: WizardRange;
  group: WizardGroup;
  /** Plan or dashboard. Left out, it is a plan. */
  format?: ViewFormat;
}

export type ViewFormat = 'plan' | 'dashboard';

/** The two things a view can be, in the words a person would use. */
export const FORMAT_CHOICES: { id: ViewFormat; label: string; hint: string; icon: string }[] = [
  { id: 'dashboard', label: 'Dashboard', hint: 'A page of widgets, one for each category, with icons and colors. Best for a glance.', icon: 'solar:widget-5-bold-duotone' },
  { id: 'plan', label: 'Plan', hint: 'A page of text, grouped and in order. Best for reading top to bottom.', icon: 'solar:document-text-bold-duotone' },
];

/** The prompt the pet is given, in plain sentences, from what the person chose. They see it and can change it. */
export function composeBrief(a: WizardAnswers): string {
  const about = a.about.trim().replace(/[.\s]+$/, '');
  const lines = a.lines.length ? a.lines.map((l) => LINE_PHRASES[l]) : [];
  const list = lines.length > 1 ? `${lines.slice(0, -1).join(', ')} and ${lines[lines.length - 1]}` : lines[0] ?? '';
  const parts = [`${about}.`];
  if (list) parts.push(`For each one, show ${list}.`);
  parts.push(`Look at ${RANGE_PHRASES[a.range]}.`);
  parts.push(`Order them ${GROUP_PHRASES[a.group]}.`);
  if (a.format === 'dashboard') parts.push('Show each category as its own widget, with the count of what is in it.');
  parts.push('Link each line to its message.');
  return parts.join('\n');
}

/** The refresh choices, in the words people use. */
export const REFRESH_CHOICES: { id: ViewSchedule; label: string; hint: string }[] = [
  { id: '', label: 'When I press Refresh', hint: 'Nothing runs by itself' },
  { id: 'daily', label: 'Every morning', hint: 'At 9, while Switchboard is open' },
  { id: 'weekly', label: 'Every Monday', hint: 'At 9, while Switchboard is open' },
];

/** The built-in Today's brief, said as a prompt. It is made by rules, not a prompt, so this is those rules in words. */
export const BRIEF_PROMPT = [
  'Show me what needs me first, each morning.',
  'Urgent: anything the AI read marks as urgent, and any chat message marked high priority.',
  'New: everything that arrived since 6 pm yesterday and still waits on me, newest first.',
  'Meetings today: what is still to come on my calendar, with the link to join.',
  'Waiting on others: mail where I wrote last and nobody has answered for two days or more.',
  'Your tasks: the open tasks I added myself.',
  'Link each line to its message.',
].join('\n');

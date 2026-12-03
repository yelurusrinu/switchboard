import type { InboxItem } from './api';

/**
 * Gmail-style filters for the Inbox: the search box and the leave-out rules
 * in Connectors. Mirrors backend/internal/inbox/filter.go; both run the cases
 * in testdata/inbox-query-cases.json.
 *
 *   from:support@acme.com  domain:acme.com  to:  cc:  subject:"PAN failed"  body:"pre-offer kit"  in:HDFC  label:
 *   is:unread  is:read  is:important  is:starred  newer_than:2d  older_than:1w  -from:x
 *   anything else: anywhere in the item
 */

type Term = { op: string; value: string; neg: boolean };

const KNOWN = new Set(['word', 'domain', 'body', 'from', 'to', 'cc', 'subject', 'in', 'label', 'is', 'newer_than', 'older_than']);

export const QUERY_HELP: { example: string; means: string }[] = [
  { example: 'from:support@acme.com', means: 'who wrote it' },
  { example: 'domain:hdfc.bank.in', means: 'sent from that domain (or a sub-domain), exactly' },
  { example: 'body:"pre-offer kit"', means: 'in the message text' },
  { example: 'word:PAN', means: 'a whole word in the subject or text ("PAN", not "company")' },
  { example: 'to:me@acme.com', means: 'sent or copied to' },
  { example: 'subject:"PAN failed"', means: 'in the subject' },
  { example: 'in:HDFC', means: 'label or channel' },
  { example: 'is:unread', means: 'also is:read, is:important, is:starred' },
  { example: 'newer_than:2d', means: 'or older_than:1w (d, w, m, y)' },
  { example: '-from:noreply', means: 'leave out' },
];

export function parseQuery(s: string): Term[] {
  const terms: Term[] = [];
  for (const m of s.matchAll(/(-?)(?:([a-zA-Z_]+):)?(?:"([^"]*)"|(\S+))/g)) {
    let op = (m[2] ?? '').toLowerCase();
    let value = m[3] ?? m[4] ?? '';
    if (op && !KNOWN.has(op)) {
      value = `${m[2]}:${value}`;
      op = '';
    }
    if (op === 'label') op = 'in';
    if (!value) continue;
    terms.push({ op, value: value.toLowerCase(), neg: m[1] === '-' });
  }
  return terms;
}

/** Does the text use any operator (from:, is:...)? Then it is a filter, not a plain search. */
export function isStructured(s: string): boolean {
  return parseQuery(s).some((t) => t.op !== '' || t.neg);
}

function headerLines(content: string, prefix: string, ends: boolean): string {
  let out = content
    .split('\n')
    .filter((l) => l.startsWith(prefix))
    .map((l) => l.slice(prefix.length));
  if (ends && out.length > 2) out = [out[0], out[out.length - 1]];
  return out.join(' ');
}

/** A stored conversation without its header lines, so body: finds what was written, not who it went to. */
function bodyText(content: string): string {
  return content
    .split('\n')
    .filter((line) => {
      const l = line.trim();
      return !(/^--- .* ---$/.test(l) || /^(From|To|Cc|Bcc|Subject|Date): /.test(l));
    })
    .join('\n');
}

/** The first or latest sender's address is on the domain or one of its sub-domains, as whole labels. */
function senderInDomain(it: InboxItem, domain: string): boolean {
  const want = domain.replace(/^@/, '').trim().toLowerCase();
  if (!want) return false;
  for (const src of [it.sender ?? '', headerLines(it.fullContent ?? '', 'From: ', true)]) {
    for (const m of src.matchAll(/@([A-Za-z0-9.-]+)/g)) {
      const d = m[1].toLowerCase().replace(/^\.+|\.+$/g, '');
      if (d === want || d.endsWith(`.${want}`)) return true;
    }
  }
  return false;
}

/** The word (or phrase) with no letter or digit touching it on either side: "pan" is in "PAN-card", not "company". */
function hasWord(text: string | undefined, word: string): boolean {
  const t = (text ?? '').toLowerCase();
  const w = word.trim().toLowerCase();
  if (!w) return false;
  const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);
  for (let from = 0; ; ) {
    const i = t.indexOf(w, from);
    if (i < 0) return false;
    const before = i === 0 ? undefined : [...t.slice(0, i)].pop();
    const after = [...t.slice(i + w.length)][0];
    if (!isWord(before) && !isWord(after)) return true;
    from = i + 1;
  }
}

function age(v: string): number | null {
  const m = /^(\d+)([dwmyh])$/.exec(v);
  if (!m) return null;
  const n = Number(m[1]);
  const day = 86_400_000;
  return n * { d: day, w: 7 * day, m: 30 * day, y: 365 * day, h: 3_600_000 }[m[2] as 'd'];
}

function matchTerm(t: Term, it: InboxItem, now: number): boolean {
  const has = (s?: string) => (s ?? '').toLowerCase().includes(t.value);
  const content = it.fullContent ?? '';
  switch (t.op) {
    case 'from':
      return has(it.sender) || has(headerLines(content, 'From: ', true));
    case 'to':
      return has(headerLines(content, 'To: ', false)) || has(headerLines(content, 'Cc: ', false));
    case 'cc':
      return has(headerLines(content, 'Cc: ', false));
    case 'subject':
      return has(it.title);
    case 'body':
      return has(it.summary) || has(bodyText(content));
    case 'domain':
      return senderInDomain(it, t.value);
    case 'word':
      return hasWord(it.title, t.value) || hasWord(it.summary, t.value) || hasWord(bodyText(content), t.value);
    case 'in':
      return has(it.folder) || has(it.channel);
    case 'is':
      if (t.value === 'unread') return !it.read;
      if (t.value === 'read') return it.read;
      // Same words as the Go filter: a star (Outlook calls it a flag) is the star, not urgency.
      if (t.value === 'starred' || t.value === 'flagged') return !!it.starred;
      if (t.value === 'important') return it.priority === 'high';
      if (t.value === 'done') return it.status === 'done';
      if (t.value === 'waiting') return it.status === 'pending';
      return false;
    case 'newer_than':
    case 'older_than': {
      const d = age(t.value);
      const at = Date.parse(it.sourceTime);
      if (d === null || Number.isNaN(at)) return false;
      return now - at < d === (t.op === 'newer_than');
    }
  }
  return has(it.title) || has(it.summary) || has(it.sender) || has(it.channel) || has(content);
}

/** Every term must hold. An empty query matches nothing. */
export function matchQuery(q: string | Term[], it: InboxItem, now = Date.now()): boolean {
  const terms = typeof q === 'string' ? parseQuery(q) : q;
  if (!terms.length) return false;
  return terms.every((t) => matchTerm(t, it, now) !== t.neg);
}

/** A leave-out rule: filter syntax, or the older plain form (who sent it / channel). */
export function leftOutBy(rule: string, it: InboxItem, now = Date.now()): boolean {
  const terms = parseQuery(rule);
  if (!terms.length) return false;
  if (terms.some((t) => t.op !== '')) return matchQuery(terms, it, now);
  const v = rule.trim().toLowerCase();
  return `${it.sender ?? ''} ${it.channel ?? ''} ${headerLines(it.fullContent ?? '', 'From: ', true)}`.toLowerCase().includes(v);
}

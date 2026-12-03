/**
 * Suggesting the next message.
 *
 * The agent usually ends a turn by offering to do something: "Want me to check
 * that path too?". Answering it means typing a sentence that restates what was
 * just read, so the offer is turned back into the reply it invites and put in
 * the composer as a placeholder, with Tab to accept.
 *
 * Derived from the text, not generated. jcode's protocol v1 has no way to ask a
 * model for one line out of band: `complete`, `generate`, `suggest`, `oneshot`
 * and `prompt` are all "unknown_request" on the live bridge. Sending a hidden
 * turn to get a suggestion would cost real tokens, appear in the transcript, and
 * change the conversation the user is having, which is far too much for a
 * placeholder. So this reads the last message instead.
 *
 * Measured before it was written, over the final assistant message of 61
 * sessions on this machine: 14% contain an explicit offer, 11% end in a
 * question, 16% have one or the other. So this stays quiet most of the time by
 * design. A suggestion that appears only when the text really invites one is
 * worth having; one that guesses on every turn would be noise in a box the user
 * is trying to type in.
 */

/** An offer the agent made, and the reply it invites. */
export interface Suggestion {
  /** The message to send if accepted. */
  text: string;
  /** Why it was suggested, for the hint beside the composer. */
  reason: 'offer' | 'question';
}

/**
 * Openers that mean "I am offering to do this".
 *
 * Taken from real transcripts rather than imagined: every one of these appears
 * in the sample above. Ordered longest-first so "do you want me to" is not
 * matched as the shorter "want me to", which would leave "do you" in the reply.
 */
const OFFERS = [
  'would you like me to',
  'do you want me to',
  'do you want me',
  'want me to',
  'shall i',
  'should i',
];

/** Whether a sentence is making an offer at all, answerable or not. */
function isOffer(sentence: string): boolean {
  const lower = sentence.toLowerCase();
  return OFFERS.some((opener) => lower.includes(opener));
}

/** Sentence-ending punctuation, used to find where an offer stops. */
const SENTENCE_END = /[.?!]/;

/**
 * Pull the last paragraph of prose out of a message.
 *
 * The offer is nearly always the closing line, and searching the whole message
 * would find an offer the agent already answered itself three paragraphs up.
 * Fenced code is dropped first: a comment inside a diff is not the agent
 * speaking.
 */
function closingProse(message: string): string {
  const withoutCode = message.replace(/```[\s\S]*?```/g, '\n');
  const paragraphs = withoutCode
    .split(/\n\s*\n/)
    .map((part) => part.trim())
    .filter(Boolean);
  // The last two, not just the last: a message often ends with a short
  // "Two notes." paragraph after the offer it is introducing.
  return paragraphs.slice(-2).join('\n\n');
}

/**
 * Strip markdown emphasis so a suggestion does not carry asterisks into the
 * composer. Deliberately minimal: this is one sentence of prose, not a document.
 */
function plainText(text: string): string {
  return text
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/\*([^*]+)\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\s+/g, ' ')
    .trim();
}

/**
 * Turn "Want me to check that path too?" into "Yes, check that path too."
 *
 * The verb phrase after the opener is already in the imperative, which is what
 * makes this work as a transform rather than a rewrite: "check that path too"
 * is a complete instruction on its own.
 */
function replyToOffer(sentence: string): string | null {
  const lower = sentence.toLowerCase();
  for (const opener of OFFERS) {
    const at = lower.indexOf(opener);
    if (at < 0) continue;

    let rest = sentence.slice(at + opener.length).trim();
    // "shall I" and "should I" are followed by the verb directly; the "to" forms
    // have already consumed it.
    rest = rest.replace(/^to\s+/i, '');
    /**
     * Cut at the sentence end, but not inside inline code.
     *
     * `go test ./...` is full of full stops, and cutting at the first one turned
     * "run `go test ./...` and fix the failures" into "run `go test.". Code
     * spans are lifted out first, so the search only sees prose, and put back
     * afterwards.
     */
    const spans: string[] = [];
    rest = rest.replace(/`([^`]+)`/g, (_match, code: string) => {
      spans.push(code);
      return `\u0000${spans.length - 1}\u0000`;
    });
    const stop = rest.search(SENTENCE_END);
    if (stop >= 0) rest = rest.slice(0, stop);
    rest = rest.replace(/\u0000(\d+)\u0000/g, (_match, index: string) => spans[Number(index)] ?? '');
    rest = plainText(rest);

    /**
     * An offer that lists alternatives is not answerable with "yes".
     *
     * "should I get month-to-date, the last full month, or a specific range?"
     * needs a choice, and "Yes, get month-to-date, the last full month, or a
     * specific range" is nonsense. Better to stay silent than to suggest that.
     */
    if (/\bor\b/i.test(rest)) return null;

    /**
     * Long enough to be an instruction, short enough to be an offer.
     *
     * The lower bound is not just about length. "do that", "do it" and "try
     * again" are offers whose content is a pronoun: "Yes, do that." is not wrong
     * but it says nothing the user could not type faster than they could read
     * it, and a placeholder that adds nothing is worse than an empty one.
     */
    if (rest.length > 120) return null;
    if (/^(do|try)\s+(that|it|this|again)\b/i.test(rest)) return null;
    if (rest.length < 6) return null;

    return `Yes, ${rest.charAt(0).toLowerCase()}${rest.slice(1)}.`;
  }
  return null;
}

/**
 * Suggest a reply to the agent's last message, or null when nothing is invited.
 *
 * Null is the common case and the right one: see the measurements above.
 */
export function suggestReply(lastAssistantMessage: string | null | undefined): Suggestion | null {
  if (!lastAssistantMessage) return null;
  const prose = closingProse(lastAssistantMessage);
  if (!prose) return null;

  // Sentences, from the end backwards: the closing offer is the one being made
  // now, and an earlier one has usually been dealt with already.
  const sentences = prose
    .split(/(?<=[.?!])\s+/)
    .map((part) => part.trim())
    .filter(Boolean);

  /**
   * An offer, if one is answerable.
   *
   * `hadOffer` matters as much as the reply. A sentence that *is* an offer but
   * whose content is a pronoun ("Want me to do that?") or a choice ("… or …")
   * must produce nothing at all, not fall through to the question branch below
   * and come back as "Yes, go ahead." Both of those are refusals, and treating
   * them as "no offer found" would defeat them.
   */
  let hadOffer = false;
  for (let index = sentences.length - 1; index >= 0; index--) {
    if (isOffer(sentences[index])) hadOffer = true;
    const reply = replyToOffer(sentences[index]);
    if (reply) return { text: reply, reason: 'offer' };
  }
  if (hadOffer) return null;

  /**
   * A direct question with no offer in it.
   *
   * There is nothing to turn into an instruction here, so nothing is invented:
   * the suggestion is the acknowledgement that gets the conversation moving,
   * and only when the question is short enough to be a real question rather
   * than a paragraph that happens to end in a mark.
   */
  const last = sentences[sentences.length - 1];
  if (last?.endsWith('?')) {
    const question = plainText(last);
    /**
     * Only a question with no alternatives in it.
     *
     * Checked against the whole closing prose, not just this sentence. A real
     * case: "Want me to hold off on the sweep until you've done that, or would
     * you rather I check for pincode issues another way (e.g. …)?" spans two
     * sentences, so the "or" sat outside the final one and this suggested
     * "Yes, go ahead." to a question that offers a choice. Answering a choice
     * with "yes" is worse than staying quiet.
     */
    if (question.length <= 100 && !/\bor\b/i.test(plainText(prose))) {
      return { text: 'Yes, go ahead.', reason: 'question' };
    }
  }

  return null;
}

/**
 * Framing for dictated prompts.
 *
 * Speech-to-text is confidently wrong in a particular way: it returns real
 * words that sound like what you said. "RH" becomes "Or H", "jcode" becomes
 * "J code", a colleague's name becomes a noun. The text reads as fluent English,
 * so nothing downstream can tell it apart from what was typed, and the agent
 * acts on the misheard version.
 *
 * The agent is the one thing in the chain that knows what the words are supposed
 * to mean, so it is the right place to fix them. It only needs to be told that
 * the message arrived by voice, which is what this adds.
 *
 * The note is kept to one short line. A paragraph of instructions on every
 * dictated message would be a bigger distraction than the errors it prevents,
 * and it would dominate short prompts entirely.
 */

/** The marker used to frame a dictated prompt. */
export const VOICE_NOTE =
  '[Dictated by voice; transcription may contain homophone errors. ' +
  'Interpret by intent and project context, and state any correction you assume.]';

/**
 * Whether a message already carries the voice note.
 *
 * Dictating twice into one draft must not stack notes, and a draft restored
 * from storage may already have one.
 */
export function hasVoiceNote(message: string): boolean {
  return message.includes(VOICE_NOTE);
}

/**
 * Adds the voice note to a message that came, wholly or partly, from dictation.
 *
 * Appended rather than prefixed: the first line of a prompt is what the agent
 * and the transcript both lead with, and a bracketed note there would bury the
 * actual instruction under boilerplate.
 */
export function withVoiceNote(message: string): string {
  const trimmed = message.trim();
  if (!trimmed || hasVoiceNote(trimmed)) return trimmed;
  return `${trimmed}\n\n${VOICE_NOTE}`;
}

/**
 * Vocabulary sent to the speech engine to bias recognition.
 *
 * This is the half of the fix that prevents the error rather than repairing it.
 * Whisper accepts an initial prompt and treats it as prior context, so terms
 * listed here are far likelier to come back spelled correctly. "RH" is the
 * user's own example: unbiased it is reliably heard as "Or H".
 *
 * Terms are drawn from the session itself, so the vocabulary describes the work
 * actually in front of the user rather than a list someone has to maintain.
 */
export function buildSpeechVocabulary(options: {
  /** The session's own name. */
  title?: string;
  /** The project or directory being worked in. */
  project?: string;
  /** Recent prompts, newest first: the user's own words are the best source. */
  recentPrompts?: string[];
}): string {
  const terms = new Set<string>();

  // Domain shorthand the user says constantly and Whisper reliably mangles.
  for (const term of ['jcode', 'RH', 'RippleHire', 'IDG', 'HDFC', 'repo', 'PR', 'API']) {
    terms.add(term);
  }

  const harvest = (text?: string) => {
    if (!text) return;
    // Capitalised words, ALLCAPS acronyms, and identifiers: the tokens whose
    // exact spelling matters and whose sound is ambiguous. Ordinary prose adds
    // length without adding information.
    // Underscores and hyphens are split rather than kept: SCREENING_KIT is
    // spoken as two words, so each half has to be biased on its own.
    for (const chunk of text.split(/[^A-Za-z]+/)) {
      if (/^[A-Z]{2,}$/.test(chunk) || /^[A-Z][a-z]+[A-Z][A-Za-z]*$/.test(chunk)) {
        terms.add(chunk);
      }
    }
  };

  harvest(options.title);
  harvest(options.project);
  for (const prompt of (options.recentPrompts ?? []).slice(0, 10)) harvest(prompt);

  // Whisper's prompt window is small and the tail is what it weighs most, so
  // this stays short rather than sending everything found.
  const list = [...terms].slice(0, 40);
  return list.length ? `Technical dictation. Vocabulary: ${list.join(', ')}.` : '';
}

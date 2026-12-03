import { describe, expect, it } from 'vitest';
import { suggestReply } from './suggestReply';

/**
 * Suggesting the next message.
 *
 * The cases below are the real closing lines of sessions on the machine this was
 * written on, not invented examples. The rule was designed against them: of 61
 * final assistant messages, 14% contained an explicit offer and 11% ended in a
 * question, so staying silent is the common and correct outcome.
 */
describe('suggestReply', () => {
  it('turns an offer into the instruction it invites', () => {
    expect(suggestReply('Want me to check that path too?')?.text).toBe('Yes, check that path too.');
  });

  it('reads the offer out of a paragraph of prose', () => {
    const message = [
      "That's a vendor-side issue rather than a code one. The gateway returns 502",
      'before our handler runs.',
      '',
      'Want me to dig into whether the failures cluster on a particular error signature?',
    ].join('\n');
    expect(suggestReply(message)?.text).toBe(
      'Yes, dig into whether the failures cluster on a particular error signature.',
    );
  });

  it('handles the "shall I" and "should I" forms', () => {
    expect(suggestReply('Shall I raise a PR for that?')?.text).toBe('Yes, raise a PR for that.');
    expect(suggestReply('Should I retry the failed rows?')?.text).toBe(
      'Yes, retry the failed rows.',
    );
  });

  /**
   * An offer with alternatives is a choice, and "yes" does not answer a choice.
   *
   * This is the case that made the first version wrong: it suggested
   * "Yes, go ahead." to a question offering two options, which would have sent
   * the agent off on whichever it guessed.
   */
  it('stays silent when the offer lists alternatives', () => {
    expect(
      suggestReply('should I get month-to-date, the last full month, or a specific range?'),
    ).toBeNull();
    expect(
      suggestReply(
        "Want me to hold off on the sweep until you've done that, or would you rather I check another way?",
      ),
    ).toBeNull();
  });

  /**
   * "Want me to do that?" is an offer whose content is a pronoun. "Yes, do
   * that." is not wrong, but it is not worth a placeholder either: it says
   * nothing the user could not type faster than they could read it.
   */
  it('stays silent when the offer says nothing specific', () => {
    expect(suggestReply('Want me to do that?')).toBeNull();
  });

  it('offers a plain acknowledgement for a direct question', () => {
    const suggestion = suggestReply('Does that match what you were seeing?');
    expect(suggestion?.text).toBe('Yes, go ahead.');
    expect(suggestion?.reason).toBe('question');
  });

  it('says nothing when the message invites nothing', () => {
    expect(suggestReply('Fixed and committed. All 525 tests pass.')).toBeNull();
    expect(suggestReply('')).toBeNull();
    expect(suggestReply(null)).toBeNull();
  });

  /**
   * A question inside a code block is not the agent asking anything. Without
   * this, a diff containing `// should I keep this?` would produce a suggestion.
   */
  it('ignores offers inside fenced code', () => {
    const message = ['Here is the patch:', '', '```go', '// Want me to keep this?', '```'].join(
      '\n',
    );
    expect(suggestReply(message)).toBeNull();
  });

  /** Markdown emphasis must not reach the composer. */
  it('strips markdown from the suggestion', () => {
    expect(suggestReply('Want me to run `go test ./...` and **fix** the failures?')?.text).toBe(
      'Yes, run go test ./... and fix the failures.',
    );
  });

  /**
   * The closing offer wins.
   *
   * An agent often makes an offer, answers it itself, and then offers something
   * else. The last one is the one still open.
   */
  it('prefers the closing offer over an earlier one', () => {
    const message = [
      'Want me to check the config? I went ahead and did that; it was fine.',
      '',
      'Want me to trace the failing request?',
    ].join('\n');
    expect(suggestReply(message)?.text).toBe('Yes, trace the failing request.');
  });

  /** A paragraph that happens to end in a mark is not a question to defer to. */
  it('ignores a question too long to be a real question', () => {
    const long = `Is it possible that the upstream service is rate limiting us on the basis of the client identifier rather than the source address, which would explain why retries fail?`;
    expect(suggestReply(long)).toBeNull();
  });
});

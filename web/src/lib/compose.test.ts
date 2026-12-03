import { describe, expect, it } from 'vitest';
import { applyMrkdwn, emojiAt, hasFormatting, htmlToText, textToHtml } from './compose';
import { searchEmoji } from './slackEmoji';

describe('compose', () => {
  it('turns text into editor HTML and back', () => {
    const html = textToHtml('Hi Priya,\n\nYes <by> Friday.\nThanks');
    expect(html).toBe('<p>Hi Priya,</p><p>Yes &lt;by&gt; Friday.<br>Thanks</p>');
    expect(htmlToText(html)).toBe('Hi Priya,\n\nYes <by> Friday.\nThanks');
  });
  it('keeps lists, links and quotes readable in the text part', () => {
    const t = htmlToText('<p>Plan:</p><ul><li>one</li><li><b>two</b></li></ul><ol><li>a</li><li>b</li></ol><p>See <a href="https://x.io">docs</a></p><blockquote><p>old</p></blockquote>');
    expect(t).toContain('- one\n- two');
    expect(t).toContain('1. a\n2. b');
    expect(t).toContain('See docs (https://x.io)');
    expect(t).toContain('> old');
  });
  it('knows when HTML is worth sending', () => {
    expect(hasFormatting('<p>plain</p>')).toBe(false);
    expect(hasFormatting('<p><strong>x</strong></p>')).toBe(true);
    expect(hasFormatting('<p><img src="data:x"></p>')).toBe(true);
  });
  it('applies and toggles Slack marks and line formats', () => {
    expect(applyMrkdwn('say hi now', 4, 6, 'bold')).toEqual({ text: 'say *hi* now', start: 5, end: 7 });
    expect(applyMrkdwn('say *hi* now', 5, 7, 'bold').text).toBe('say hi now');
    expect(applyMrkdwn('a\nb', 0, 3, 'bullets').text).toBe('- a\n- b');
    expect(applyMrkdwn('- a\n- b', 0, 7, 'bullets').text).toBe('a\nb');
    expect(applyMrkdwn('x\ny', 0, 3, 'numbers').text).toBe('1. x\n2. y');
    expect(applyMrkdwn('docs', 0, 4, 'link', 'https://x.io').text).toBe('<https://x.io|docs>');
  });
  it('finds the :emoji being typed and suggests matches', () => {
    expect(emojiAt('nice :thu', 9)).toEqual({ start: 5, query: 'thu' });
    expect(emojiAt('at 10:30', 8)).toBeNull();
    expect(emojiAt(':t', 2)).toBeNull();
    const r = searchEmoji('thumbs', { 'thumbs-party': 'https://e/x.png' });
    expect(r[0].name.startsWith('thumbs')).toBe(true);
    expect(r.some((e) => e.url)).toBe(true);
  });
});

describe('compose edges', () => {
  it('reads editor list items (wrapped in <p>) as one line each', () => {
    expect(htmlToText('<p>Plan</p><ul><li><p>scope SAML</p></li><li><p>Okta</p></li></ul>')).toBe('Plan\n\n- scope SAML\n- Okta');
  });
  it('keeps edge spaces outside Slack marks', () => {
    expect(applyMrkdwn('ship it now', 5, 8, 'bold').text).toBe('ship *it* now');
  });
});

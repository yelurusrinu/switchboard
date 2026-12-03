import { describe, expect, it } from 'vitest';
import { slackPlain, slackTokens, type SlackToken } from './slackFormat';

// Compact form of the tokens: bold("x") as B[x], italic I[x], strike S[x], code C[x], block K[x], text as written.
const show = (ts: SlackToken[]): string =>
  ts
    .map((t) => {
      if (t.kind === 'text') return t.text;
      if (t.kind === 'code') return `C[${t.text}]`;
      if (t.kind === 'block') return `K[${t.text}]`;
      return `${{ bold: 'B', italic: 'I', strike: 'S' }[t.kind]}[${show(t.children)}]`;
    })
    .join('');
const f = (s: string) => show(slackTokens(s));

describe('Slack marks', () => {
  it('the reported Home Credit RCA: bold headings and @here, bullets and line breaks left to the text', () => {
    const raw = [
      '*@here ,* please find the Home Credit RCA below.',
      '*RCA: Home Credit FI notification delay (7 Nov 2026)*',
      '',
      '*Summary*',
      'On 7 Nov, Home Credit’s monthly batch ran above capacity.',
      '',
      '*Root cause*',
      '• Capacity was provisioned at ~550/min, about 1.5x the previous rate (~350/min).',
      '• The batch ran at ~480-500/min this month, with bursts of 700-800/min.',
    ].join('\n');
    const out = f(raw);
    expect(out).toContain('B[@here ,] please find');
    expect(out).toContain('B[RCA: Home Credit FI notification delay (7 Nov 2026)]');
    expect(out).toContain('B[Summary]\nOn 7 Nov');
    expect(out).toContain('B[Root cause]\n• Capacity was provisioned at ~550/min');
    // No stray asterisk is left, and "~550" is not a strike-through.
    expect(out).not.toContain('*');
    expect(out).not.toContain('S[');
    // Taking the marks away gives back the words, with the lines and bullets as they were.
    expect(slackPlain(raw)).toBe(raw.replace(/\*/g, ''));
  });

  it('bold, italic and strike, alone and together', () => {
    expect(f('this is *bold* text')).toBe('this is B[bold] text');
    expect(f('_slanted_ and ~gone~ and *loud*')).toBe('I[slanted] and S[gone] and B[loud]');
    expect(f('*bold with _italic_ inside*')).toBe('B[bold with I[italic] inside]');
    expect(f('*first* then *second*')).toBe('B[first] then B[second]');
    expect(f('(*in brackets*) and "_quoted_"')).toBe('(B[in brackets]) and "I[quoted]"');
  });

  it('leaves ordinary text alone: approximations, snake_case, maths, lone and spaced marks', () => {
    for (const s of ['about ~550/min', 'roughly ~7 minutes', 'user_id and order_id', '2*3*4 = 24', 'a * b * c', 'a lone * star', 'tilde ~ alone', '~/Documents/file', 'snake_case_name and *', 'price ~$5 and ~$6', 'a_b c_d', '* not bold *', '_ not italic _']) {
      expect(f(s)).toBe(s);
    }
  });

  it('a mark must close on the same line', () => {
    expect(f('*open\nclose*')).toBe('*open\nclose*');
    expect(f('*one* and\n*two*')).toBe('B[one] and\nB[two]');
  });

  it('never reads inside code, inline or fenced', () => {
    expect(f('run `ls *.txt` then *check*')).toBe('run C[ls *.txt] then B[check]');
    expect(f('before\n```\n*not bold*\n• not a bullet\n```\nafter *bold*')).toBe('before\nK[*not bold*\n• not a bullet]\nafter B[bold]');
    expect(f('`*a*` and `_b_`')).toBe('C[*a*] and C[_b_]');
  });

  it('copes with empty text, odd input and a lot of marks', () => {
    expect(f('')).toBe('');
    expect(f('***')).toBe('***');
    expect(f('**already bold**')).toBe('**already bold**');
    expect(f('*a* '.repeat(300).trim()).split('B[a]').length - 1).toBe(300);
  });

  it('a list row preview drops the marks instead of showing them', () => {
    expect(slackPlain('*@here ,* please find the RCA below.')).toBe('@here , please find the RCA below.');
    expect(slackPlain('~old~ and *new*, about ~550/min')).toBe('old and new, about ~550/min');
    expect(slackPlain('run `x` now')).toBe('run x now');
    expect(slackPlain('')).toBe('');
  });
});

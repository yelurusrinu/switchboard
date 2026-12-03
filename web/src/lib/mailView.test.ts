import { beforeEach, describe, expect, it } from 'vitest';
import { answerPlainQuestion, mailView, noteHtmlSwitch, notePlainSwitch, PLAIN_SWITCHES_BEFORE_ASK, setMailView } from './mailView';

beforeEach(() => localStorage.clear());

describe('how mail opens', () => {
  it('opens as HTML unless you chose plain text', () => {
    expect(mailView()).toBe('html');
    setMailView('plain');
    expect(mailView()).toBe('plain');
    setMailView('html');
    expect(mailView()).toBe('html');
  });
  it('asks once you have turned to plain text enough times, not before', () => {
    const asks = Array.from({ length: PLAIN_SWITCHES_BEFORE_ASK }, () => notePlainSwitch());
    expect(asks.slice(0, -1).every((a) => !a)).toBe(true);
    expect(asks.at(-1)).toBe(true);
  });
  it('going back to HTML by hand starts the count over', () => {
    notePlainSwitch();
    notePlainSwitch();
    noteHtmlSwitch();
    expect(notePlainSwitch()).toBe(false);
  });
  it('Yes makes plain text the default, and it never asks again', () => {
    answerPlainQuestion(true);
    expect(mailView()).toBe('plain');
    for (let i = 0; i < 6; i++) expect(notePlainSwitch()).toBe(false);
  });
  it('No keeps HTML and never asks again', () => {
    for (let i = 0; i < PLAIN_SWITCHES_BEFORE_ASK; i++) notePlainSwitch();
    answerPlainQuestion(false);
    expect(mailView()).toBe('html');
    for (let i = 0; i < 6; i++) expect(notePlainSwitch()).toBe(false);
  });
  it('choosing it in Preferences settles the question', () => {
    notePlainSwitch();
    setMailView('html');
    for (let i = 0; i < 6; i++) expect(notePlainSwitch()).toBe(false);
  });
});

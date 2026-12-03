import { describe, expect, it } from 'vitest';
import { buildSpeechVocabulary, hasVoiceNote, VOICE_NOTE, withVoiceNote } from './voicePrompt';

// Dictation fails in a way nothing downstream can detect: the transcript is
// fluent English, just not the words that were said. These cover the two
// defences, biasing the engine beforehand and telling the agent afterwards.

describe('voice note', () => {
  it('marks a dictated message for the agent', () => {
    const framed = withVoiceNote('deploy RH to staging');
    expect(framed).toContain('deploy RH to staging');
    expect(framed).toContain(VOICE_NOTE);
  });

  it('keeps the instruction first', () => {
    // The note is context, not the request. Leading with it would bury a short
    // prompt under boilerplate in both the agent's view and the transcript.
    const framed = withVoiceNote('restart the worker');
    expect(framed.startsWith('restart the worker')).toBe(true);
  });

  it('does not stack when dictating twice into one draft', () => {
    const once = withVoiceNote('check the logs');
    const twice = withVoiceNote(once);
    expect(twice).toBe(once);
    expect(twice.split('[Dictated by voice')).toHaveLength(2);
  });

  it('leaves an empty draft alone', () => {
    // A note with no message would be an instruction to interpret nothing.
    expect(withVoiceNote('   ')).toBe('');
  });

  it('recognises its own marker', () => {
    expect(hasVoiceNote(withVoiceNote('hello'))).toBe(true);
    expect(hasVoiceNote('hello')).toBe(false);
  });
});

describe('speech vocabulary', () => {
  it('always includes the shorthand that is reliably misheard', () => {
    // The user's own example: unbiased, "RH" comes back as "Or H".
    const vocabulary = buildSpeechVocabulary({});
    expect(vocabulary).toContain('RH');
    expect(vocabulary).toContain('jcode');
  });

  it('harvests acronyms and identifiers from the session', () => {
    const vocabulary = buildSpeechVocabulary({
      title: 'RippleHire SCREENING_KIT failures',
      project: '/Users/x/Projects/idg-integration-hub',
      recentPrompts: ['check the EPFO check for this RHID'],
    });
    expect(vocabulary).toContain('RippleHire');
    expect(vocabulary).toContain('SCREENING');
    expect(vocabulary).toContain('EPFO');
  });

  it('ignores ordinary prose', () => {
    // Whisper weighs the tail of its prompt most, so filling it with common
    // words would push the terms that matter out of the window.
    const vocabulary = buildSpeechVocabulary({ title: 'fix the broken test' });
    expect(vocabulary).not.toContain('broken');
  });

  it('stays short enough for the prompt window', () => {
    const vocabulary = buildSpeechVocabulary({
      recentPrompts: Array.from({ length: 50 }, (_, i) => `TERM${i} ACRONYM${i} Thing${i}Name`),
    });
    expect(vocabulary.length).toBeLessThan(900);
  });
});

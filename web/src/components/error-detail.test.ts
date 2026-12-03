import { describe, expect, it } from 'vitest';
import { formatErrorDetail } from './SessionDetail';

/**
 * Provider errors arrive as one long line of JSON with the useful sentence
 * buried inside. Showing that verbatim is barely better than showing nothing,
 * which is what the transcript did before.
 */
describe('formatErrorDetail', () => {
  it('lifts the sentence out of an Anthropic error envelope', () => {
    // The real payload from session_flamingo, trimmed.
    const raw =
      '{"type":"error","error":{"type":"invalid_request_error","message":' +
      '"messages.362.content.1: unexpected `tool_use_id` found in `tool_result` blocks: toolu_01L6"},' +
      '"request_id":"req_011CeXx75aAukrUZsNTJuVUW"}';
    expect(formatErrorDetail(raw)).toBe(
      'messages.362.content.1: unexpected `tool_use_id` found in `tool_result` blocks: toolu_01L6',
    );
  });

  it('reads a message at the top level too', () => {
    expect(formatErrorDetail('{"message":"session is busy"}')).toBe('session is busy');
  });

  it('pretty-prints JSON that carries no message', () => {
    const out = formatErrorDetail('{"code":429,"retryAfter":30}');
    expect(out).toContain('\n');
    expect(out).toContain('"retryAfter": 30');
  });

  // Harness errors are usually plain sentences, and mangling those would make
  // the common case worse to serve the rare one.
  it('leaves plain text alone', () => {
    expect(formatErrorDetail('the bridge went away')).toBe('the bridge went away');
  });

  // Truncated or malformed JSON still carries information, so it is shown
  // rather than swallowed.
  it('falls back to the raw text when the JSON does not parse', () => {
    expect(formatErrorDetail('{"error": incomplete')).toBe('{"error": incomplete');
  });
});

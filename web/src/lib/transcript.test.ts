import { describe, expect, it } from 'vitest';
import { applyEvent, appendUserMessage, entriesFromHistory, type Entry } from './transcript';
import type { ManagerEvent } from './useEventSocket';

/**
 * The transcript reducer is the only place where a stream of events becomes the
 * thing a user reads, so a mistake here is invisible to the backend tests: the
 * API can be perfect while the UI shows duplicated text, a caret that never
 * resolves, or a tool that stays "Running" forever.
 */

let seq = 0;
function event(type: string, payload?: Record<string, unknown>): ManagerEvent {
  seq += 1;
  return { type, seq, timestamp: new Date().toISOString(), sessionId: 's1', payload };
}

function fold(events: ManagerEvent[], initial: Entry[] = []): Entry[] {
  return events.reduce(applyEvent, initial);
}

describe('entriesFromHistory', () => {
  it('maps each persisted role to a renderable kind', () => {
    const entries = entriesFromHistory([
      { role: 'user', content: 'hello' },
      { role: 'assistant', content: 'hi' },
      { role: 'tool', content: 'command output' },
      { role: 'system', content: 'a system note' },
    ]);

    expect(entries.map((e) => e.kind)).toEqual(['user', 'assistant', 'tool', 'system']);
  });

  it('renders a persisted tool entry as a completed result', () => {
    // Persisted tool messages carry only output: no call id, no name. Showing
    // them as running calls would leave permanent spinners in old transcripts.
    const [entry] = entriesFromHistory([{ role: 'tool', content: 'output text' }]);
    expect(entry.tool?.status).toBe('SUCCESS');
    expect(entry.tool?.output).toBe('output text');
    expect(entry.streaming).toBeFalsy();
  });

  it('leaves a historical tool name empty rather than inventing one', () => {
    // Verified with backend/cmd/inspect-history: persisted tool messages carry
    // output only. Labelling them all "tool" would present invented information
    // as if jcode had supplied it.
    const [entry] = entriesFromHistory([{ role: 'tool', content: 'some output' }]);
    expect(entry.tool?.name).toBe('');
  });

  it('gives every entry a unique id', () => {
    const entries = entriesFromHistory(
      Array.from({ length: 20 }, (_, i) => ({ role: 'user', content: `m${i}` })),
    );
    expect(new Set(entries.map((e) => e.id)).size).toBe(20);
  });

  it('handles an empty transcript', () => {
    expect(entriesFromHistory([])).toEqual([]);
  });
});

describe('text streaming', () => {
  it('appends consecutive deltas into one assistant entry', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'Hel' }),
      event('session.text_delta', { text: 'lo ' }),
      event('session.text_delta', { text: 'world' }),
    ]);

    const assistant = entries.filter((e) => e.kind === 'assistant');
    expect(assistant).toHaveLength(1);
    expect(assistant[0].text).toBe('Hello world');
    expect(assistant[0].streaming).toBe(true);
  });

  it('settles the streaming flag when the turn completes', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'done' }),
      event('session.turn_completed'),
    ]);

    // A caret that never resolves is a bug users notice immediately.
    expect(entries.every((e) => !e.streaming)).toBe(true);
  });

  it('starts a fresh entry for a second turn rather than appending to the first', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'first' }),
      event('session.turn_completed'),
      event('session.turn_started'),
      event('session.text_delta', { text: 'second' }),
    ]);

    const assistant = entries.filter((e) => e.kind === 'assistant');
    expect(assistant).toHaveLength(2);
    expect(assistant[0].text).toBe('first');
    expect(assistant[1].text).toBe('second');
  });

  it('ignores an empty delta', () => {
    const before = fold([event('session.turn_started')]);
    const after = applyEvent(before, event('session.text_delta', { text: '' }));
    // Returning the same array is what stops React re-rendering on no-ops.
    expect(after).toBe(before);
  });

  it('tolerates a delta arriving with no turn_started', () => {
    // Reconnect can drop the turn boundary, so text must still render.
    const entries = fold([event('session.text_delta', { text: 'orphan' })]);
    expect(entries).toHaveLength(1);
    expect(entries[0].text).toBe('orphan');
  });
});

describe('reasoning', () => {
  it('keeps reasoning separate from assistant text', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.reasoning_delta', { text: 'thinking...' }),
      event('session.text_delta', { text: 'answer' }),
    ]);

    expect(entries.find((e) => e.kind === 'reasoning')?.text).toBe('thinking...');
    // The visible answer must not absorb the reasoning text.
    expect(entries.filter((e) => e.kind === 'assistant').at(-1)?.text).toBe('answer');
  });

  it('settles reasoning on reasoning_done', () => {
    const entries = fold([
      event('session.reasoning_delta', { text: 'hmm' }),
      event('session.reasoning_done', { durationSecs: 2 }),
    ]);
    expect(entries.find((e) => e.kind === 'reasoning')?.streaming).toBeFalsy();
  });
});

describe('tool lifecycle', () => {
  it('creates a running entry then completes it in place', () => {
    const entries = fold([
      event('session.turn_started'),
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', { callId: 'c1', name: 'bash', output: 'ok' }),
    ]);

    const tools = entries.filter((e) => e.kind === 'tool');
    expect(tools).toHaveLength(1);
    expect(tools[0].tool).toMatchObject({ name: 'bash', status: 'SUCCESS', output: 'ok' });
  });

  it('marks a failed tool and keeps its error', () => {
    const entries = fold([
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.failed', { callId: 'c1', name: 'bash', output: '', error: 'exit 1' }),
    ]);

    expect(entries[0].tool).toMatchObject({ status: 'FAILED', error: 'exit 1' });
  });

  it('does not duplicate an entry when execution follows start', () => {
    // tool_start and tool_exec both arrive for the same call.
    const entries = fold([
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.execution', { callId: 'c1', name: 'bash' }),
    ]);
    expect(entries.filter((e) => e.kind === 'tool')).toHaveLength(1);
  });

  it('keeps concurrent tool calls independent', () => {
    const entries = fold([
      event('tool.started', { callId: 'c1', name: 'read' }),
      event('tool.started', { callId: 'c2', name: 'bash' }),
      event('tool.completed', { callId: 'c2', name: 'bash', output: 'second done' }),
    ]);

    const byCall = Object.fromEntries(
      entries.filter((e) => e.tool).map((e) => [e.tool!.callId, e.tool!]),
    );
    expect(byCall.c1.status).toBe('RUNNING');
    expect(byCall.c2.status).toBe('SUCCESS');
    expect(byCall.c2.output).toBe('second done');
  });

  it('closes open assistant text when a tool starts', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'let me check' }),
      event('tool.started', { callId: 'c1', name: 'bash' }),
    ]);

    const assistant = entries.find((e) => e.kind === 'assistant');
    // The model stopped talking to run a tool; leaving it streaming would show a
    // caret next to text that is finished.
    expect(assistant?.streaming).toBeFalsy();
  });

  it('resumes text in a new entry after a tool completes', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'checking' }),
      event('tool.started', { callId: 'c1', name: 'bash' }),
      event('tool.completed', { callId: 'c1', name: 'bash', output: 'ok' }),
      event('session.text_delta', { text: 'found it' }),
    ]);

    const texts = entries.filter((e) => e.kind === 'assistant').map((e) => e.text);
    expect(texts).toEqual(['checking', 'found it']);
    // Order must interleave: text, tool, text.
    expect(entries.map((e) => e.kind)).toEqual(['assistant', 'tool', 'assistant']);
  });

  it('ignores a completion for an unknown call id', () => {
    const before = fold([event('tool.started', { callId: 'c1', name: 'bash' })]);
    const after = applyEvent(before, event('tool.completed', { callId: 'unknown', output: 'x' }));
    expect(after).toBe(before);
  });
});

describe('errors and notices', () => {
  it('appends an error entry and stops streaming', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text: 'partial' }),
      event('session.error', { code: 'UNKNOWN', message: 'The agent reported an error.' }),
    ]);

    const error = entries.find((e) => e.kind === 'error');
    expect(error?.text).toBe('The agent reported an error.');
    expect(entries.every((e) => !e.streaming)).toBe(true);
  });

  /**
   * Claude Code reports a failed turn twice.
   *
   * It streams its explanation as ordinary assistant text and then repeats it
   * in the final frame flagged as an error. Rendering both put the same
   * sentence in the transcript as plain prose and again as an error card, and
   * the prose came first, so a wrong model read as a normal reply with the
   * styled card underneath repeating it. Observed against the real CLI with
   * `--model no-such-model-xyz`.
   */
  it('drops the plain copy when the error is an echo of the reply', () => {
    const text =
      "There's an issue with the selected model (no-such-model-xyz). It may not exist.";
    const entries = fold([
      event('session.turn_started'),
      event('session.text_delta', { text }),
      event('session.error', { message: text, duplicate: true }),
    ]);

    // One rendering of the sentence, and it is the error card.
    expect(entries.filter((e) => e.text.includes('no-such-model-xyz'))).toHaveLength(1);
    expect(entries.find((e) => e.text.includes('no-such-model-xyz'))?.kind).toBe('error');
    expect(entries.some((e) => e.kind === 'assistant')).toBe(false);
  });

  it('keeps a reply that the error does not merely repeat', () => {
    // The de-duplication compares the text rather than assuming: an error after
    // a genuine answer must not swallow the answer.
    const entries = fold([
      event('session.text_delta', { text: 'Here is the answer.' }),
      event('session.error', { message: 'Then the connection dropped.', duplicate: true }),
    ]);
    expect(entries.some((e) => e.kind === 'assistant' && e.text === 'Here is the answer.')).toBe(
      true,
    );
    expect(entries.some((e) => e.kind === 'error')).toBe(true);
  });

  it('keeps both when the backend has not marked an echo', () => {
    // jcode never duplicates, so an unmarked error leaves the transcript alone.
    const text = 'Something went wrong.';
    const entries = fold([
      event('session.text_delta', { text }),
      event('session.error', { message: text }),
    ]);
    expect(entries.some((e) => e.kind === 'assistant')).toBe(true);
    expect(entries.some((e) => e.kind === 'error')).toBe(true);
  });

  it('falls back to a generic message when the error has none', () => {
    const entries = fold([event('session.error', {})]);
    expect(entries.find((e) => e.kind === 'error')?.text).toBeTruthy();
  });

  // The friendly message is often the generic fallback, which literally says
  // "See details for the raw message". The backend sends that raw text as
  // `detail` and the UI used to drop it, so the sentence pointed at nothing.
  it('keeps the raw provider text alongside the friendly message', () => {
    const raw = '{"type":"error","error":{"message":"tool_use_id not found"}}';
    const entries = fold([
      event('session.error', {
        code: 'UNKNOWN',
        message: 'The agent reported an error. See details for the raw message.',
        detail: raw,
      }),
    ]);
    const error = entries.find((e) => e.kind === 'error');
    expect(error?.text).toContain('See details');
    expect(error?.detail).toBe(raw);
  });

  // No point showing the same sentence twice under a disclosure.
  it('omits the detail when it only repeats the message', () => {
    const entries = fold([
      event('session.error', { code: 'UNKNOWN', message: 'Boom', detail: 'Boom' }),
    ]);
    expect(entries.find((e) => e.kind === 'error')?.detail).toBeUndefined();
  });

  it('shows compaction as a notice', () => {
    const entries = fold([event('session.compacted', { message: 'Context compacted.' })]);
    expect(entries.find((e) => e.kind === 'notice')?.text).toBe('Context compacted.');
  });
});

describe('forward compatibility', () => {
  it('ignores unknown event types without changing the transcript', () => {
    // The harness may add events at any time within protocol v1, which
    // connection_phase already proved. An unknown type must never throw.
    const before = fold([event('session.turn_started'), event('session.text_delta', { text: 'hi' })]);
    const after = fold(
      [
        event('some.future.event', { anything: true }),
        event('session.connection_phase', { phase: 'retrying (2/3)' }),
      ],
      before,
    );
    expect(after).toBe(before);
  });

  it('survives a missing payload on every handled type', () => {
    const types = [
      'session.turn_started',
      'session.text_delta',
      'session.reasoning_delta',
      'session.reasoning_done',
      'tool.started',
      'tool.execution',
      'tool.completed',
      'tool.failed',
      'session.turn_completed',
      'session.error',
      'session.compacted',
    ];
    for (const type of types) {
      expect(() => applyEvent([], event(type))).not.toThrow();
    }
  });
});

describe('optimistic user message', () => {
  it('appends what the user just sent', () => {
    const entries = appendUserMessage([], 'my prompt');
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({ kind: 'user', text: 'my prompt' });
  });

  it('does not mutate the array it was given', () => {
    const original: Entry[] = [];
    appendUserMessage(original, 'x');
    expect(original).toHaveLength(0);
  });
});

describe('a realistic full turn', () => {
  it('produces the transcript a user expects', () => {
    const entries = fold([
      event('session.turn_started'),
      event('session.reasoning_delta', { text: 'plan it' }),
      event('session.reasoning_done', { durationSecs: 1 }),
      event('session.text_delta', { text: 'Reading the file' }),
      event('tool.started', { callId: 'c1', name: 'read' }),
      event('tool.completed', { callId: 'c1', name: 'read', output: 'file body' }),
      event('session.text_delta', { text: 'Here is the answer' }),
      event('usage.updated', { input: 100, output: 20 }),
      event('session.turn_completed'),
    ]);

    expect(entries.map((e) => e.kind)).toEqual([
      'reasoning',
      'assistant',
      'tool',
      'assistant',
    ]);
    // usage.updated is status, not transcript content.
    expect(entries.every((e) => !e.streaming)).toBe(true);
    expect(entries.at(-1)?.text).toBe('Here is the answer');
  });
});

describe('malformed history', () => {
  // A missing messages array crashed the transcript pane, taking the session view
  // with it, because the caller only checked that the response body existed.
  it('treats absent history as empty rather than throwing', () => {
    expect(entriesFromHistory(undefined)).toEqual([]);
    expect(entriesFromHistory(null)).toEqual([]);
  });
});

describe('system notices', () => {
  // jcode writes markdown into system notices as well as assistant text: a
  // background task summary arrives with bold labels, inline code, and a fenced
  // block. Rendering them as plain text printed the markers raw, which the browser
  // check caught on a real session.
  it('keeps notice text intact for the renderer to format', () => {
    const entries = entriesFromHistory([
      {
        role: 'system',
        content: '**Background task** `abc123` (`bash`) failed\n```text\noutput\n```',
      },
    ]);

    expect(entries).toHaveLength(1);
    // The reducer must not strip or escape the markup; formatting is the view's
    // job, and mangling it here would make the raw text unrecoverable.
    expect(entries[0].text).toContain('**Background task**');
    expect(entries[0].text).toContain('```text');
  });
});

describe('a prompt sent while a turn is running', () => {
  /**
   * jcode answers a mid-turn prompt with `error/internal "Already processing a
   * message"` and then queues and answers it anyway. The backend translates
   * that into its own event; here it must read as a quiet notice, never as the
   * red error the raw frame used to produce.
   */
  it('shows a notice rather than an error', () => {
    const entries = applyEvent([], {
      seq: 7,
      type: 'session.message_queued',
      sessionId: 's1',
      payload: { message: 'Queued until the current turn finishes.' },
    } as never);

    expect(entries).toHaveLength(1);
    expect(entries[0].kind).toBe('notice');
    expect(entries[0].text).toContain('Queued');
  });
});

/*
 * The exact sequence a Codex turn produces, taken from the socket.
 *
 * Recorded from the running app at high reasoning effort:
 *   turn_started, reasoning_delta, reasoning_done, text_delta, turn_completed
 *
 * The reasoning block appeared nowhere on screen despite every one of these
 * arriving correctly, so this pins the reducer's own behaviour rather than
 * trusting it.
 */
describe('a Codex turn that reasons', () => {
  it('keeps the reasoning summary and the answer as separate entries', () => {
    const entries = [
      event('session.turn_started', {}),
      event('session.reasoning_delta', { text: "**Constructing Euclid's proof**" }),
      event('session.reasoning_done', {}),
      event('session.text_delta', { text: 'Assume finitely many primes.' }),
      event('session.turn_completed', {}),
    ].reduce(applyEvent, []);

    const reasoning = entries.find((e) => e.kind === 'reasoning');
    expect(reasoning?.text).toContain('Euclid');
    const answer = entries.find((e) => e.kind === 'assistant');
    expect(answer?.text).toContain('Assume finitely many primes');
    // Reasoning first: it is what the model did before answering.
    expect(entries.indexOf(reasoning!)).toBeLessThan(entries.indexOf(answer!));
  });
});

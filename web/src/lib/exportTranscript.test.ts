import { describe, expect, it } from 'vitest';
import { exportFileName, transcriptToJson, transcriptToMarkdown } from './exportTranscript';
import type { Entry } from './transcript';

const at = new Date('2026-09-26T10:00:00Z');
const meta = { title: 'Fix the login bug', sessionId: 's1', workingDir: '/repo', model: 'opus', exportedAt: at };

const entries: Entry[] = [
  { id: '1', kind: 'user', text: 'Why does login fail?' },
  {
    id: '2',
    kind: 'tool',
    text: '',
    tool: { callId: 'c', name: 'read_file', status: 'SUCCESS', output: 'here is ```code``` inside' },
  },
  { id: '3', kind: 'assistant', text: 'The token **expired**.', streaming: true },
];

describe('transcript export', () => {
  it('writes a readable markdown document with every turn', () => {
    const md = transcriptToMarkdown(entries, meta);
    expect(md).toContain('# Fix the login bug');
    expect(md).toContain('- Directory: `/repo`');
    expect(md).toContain('### You\n\nWhy does login fail?');
    expect(md).toContain('### Tool: `read_file` (success)');
    expect(md).toContain('### Agent (in progress)\n\nThe token **expired**.');
  });

  it('fences tool output so backticks inside it cannot break out', () => {
    const md = transcriptToMarkdown(entries, meta);
    // The output contains a run of three backticks, so the fence needs four.
    expect(md).toContain('````\nhere is ```code``` inside\n````');
  });

  it('writes JSON that round-trips the entries', () => {
    const parsed = JSON.parse(transcriptToJson(entries, meta));
    expect(parsed.sessionId).toBe('s1');
    expect(parsed.exportedAt).toBe('2026-09-26T10:00:00.000Z');
    expect(parsed.entries).toHaveLength(3);
    expect(parsed.entries[1].tool.name).toBe('read_file');
    expect(parsed.entries[0]).not.toHaveProperty('tool');
  });

  it('names the file after the session, safely', () => {
    expect(exportFileName('Fix: the / login bug!', 'md', at)).toBe('fix-the-login-bug-2026-09-26.md');
    expect(exportFileName('???', 'json', at)).toBe('transcript-2026-09-26.json');
  });
});

// Generates importer fixtures from the real exporter, so the Go parser is
// tested against exactly what the app writes.
import { writeFileSync, mkdirSync } from 'node:fs';
const { transcriptToMarkdown, transcriptToJson } = await import('../src/lib/exportTranscript.ts');
const entries = [
  { id: '1', kind: 'user', text: 'Add a /health endpoint.\n\n---\nwith a divider in my prompt' },
  { id: '2', kind: 'reasoning', text: 'Look at the router first.' },
  { id: '3', kind: 'tool', text: '{"command":"ls"}', tool: { name: 'bash', status: 'DONE', output: 'main.go\n---\nrouter.go' } },
  { id: '4', kind: 'assistant', text: 'Done. Added it in `router.go`:\n\n```go\n// ---\nfunc health() {}\n```' },
  { id: '5', kind: 'error', text: 'Rate limited', detail: 'retry in 5s' },
];
const meta = { title: 'Health check', sessionId: 'session_fox_1_abc', workingDir: '/work/api', model: 'claude-opus-5', exportedAt: new Date('2026-09-27T10:00:00Z') };
const dir = '../backend/internal/importer/testdata';
mkdirSync(dir, { recursive: true });
writeFileSync(`${dir}/export.md`, transcriptToMarkdown(entries, meta));
writeFileSync(`${dir}/export.json`, transcriptToJson(entries, meta));
console.log('ok');

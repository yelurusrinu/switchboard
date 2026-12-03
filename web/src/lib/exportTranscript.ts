import type { Entry } from './transcript';

/**
 * A transcript as a file someone can keep, read, or paste elsewhere.
 *
 * Built from the same entries the transcript pane renders (full history plus
 * whatever has streamed in since), so the file says exactly what was on
 * screen. Streaming entries are included as they stand: exporting mid-turn is
 * a snapshot, and leaving the partial answer out would hide that one was in
 * progress.
 */
export interface ExportMeta {
  title: string;
  sessionId: string;
  workingDir?: string;
  model?: string;
  exportedAt?: Date;
}

const HEADINGS: Record<Entry['kind'], string> = {
  user: 'You',
  assistant: 'Agent',
  reasoning: 'Reasoning',
  tool: 'Tool',
  system: 'System',
  error: 'Error',
  notice: 'Notice',
};

/**
 * A code fence long enough not to be closed by the content it wraps.
 *
 * Tool output routinely contains ``` itself (it is often a markdown file or
 * another transcript), and a three-backtick fence would end at the first one,
 * spilling the rest into the document as formatting.
 */
function fence(text: string, lang = ''): string {
  const longest = Math.max(2, ...Array.from(text.matchAll(/`+/g), (m) => m[0].length));
  const ticks = '`'.repeat(longest + 1);
  return `${ticks}${lang}\n${text.replace(/\n$/, '')}\n${ticks}`;
}

export function transcriptToMarkdown(entries: Entry[], meta: ExportMeta): string {
  const when = (meta.exportedAt ?? new Date()).toISOString();
  const lines: string[] = [`# ${meta.title}`, ''];
  lines.push(`- Session: \`${meta.sessionId}\``);
  if (meta.workingDir) lines.push(`- Directory: \`${meta.workingDir}\``);
  if (meta.model) lines.push(`- Model: ${meta.model}`);
  lines.push(`- Exported: ${when}`, '');

  for (const entry of entries) {
    lines.push('---', '');
    if (entry.kind === 'tool' && entry.tool) {
      const { name, status, output, error } = entry.tool;
      lines.push(`### Tool: \`${name}\` (${status.toLowerCase()})`, '');
      if (entry.text.trim()) lines.push(fence(entry.text), '');
      if (output?.trim()) lines.push('Output:', '', fence(output), '');
      if (error?.trim()) lines.push('Error:', '', fence(error), '');
      continue;
    }
    lines.push(`### ${HEADINGS[entry.kind]}${entry.streaming ? ' (in progress)' : ''}`, '');
    // Reasoning and user prompts are the author's own words, kept verbatim;
    // the agent's answer is already markdown and is inlined as such.
    lines.push(entry.kind === 'reasoning' ? fence(entry.text) : entry.text.trim(), '');
    if (entry.detail?.trim()) lines.push(fence(entry.detail), '');
  }
  return `${lines.join('\n').trimEnd()}\n`;
}

export function transcriptToJson(entries: Entry[], meta: ExportMeta): string {
  return `${JSON.stringify(
    {
      ...meta,
      exportedAt: (meta.exportedAt ?? new Date()).toISOString(),
      entries: entries.map(({ id, kind, text, tool, streaming, detail }) => ({
        id,
        kind,
        text,
        ...(tool ? { tool } : {}),
        ...(streaming ? { streaming } : {}),
        ...(detail ? { detail } : {}),
      })),
    },
    null,
    2,
  )}\n`;
}

/** A filename from the session title, safe on every filesystem. */
export function exportFileName(title: string, ext: 'md' | 'json', now = new Date()): string {
  const slug =
    title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60) || 'transcript';
  const day = now.toISOString().slice(0, 10);
  return `${slug}-${day}.${ext}`;
}

/**
 * Hand the file to the user.
 *
 * An object URL and a synthetic click, which every browser and WKWebView
 * understands. The native shell turns the download into a save panel (see
 * main.swift); a browser saves it to Downloads.
 */
export function downloadText(fileName: string, text: string, type: string): void {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  document.body.appendChild(link);
  link.click();
  link.remove();
  // Revoked on the next turn, not immediately: some engines read the URL
  // asynchronously after the click returns.
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

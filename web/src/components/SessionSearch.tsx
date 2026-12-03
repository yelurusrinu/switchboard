import { useEffect, useMemo, useRef, useState } from 'react';
import { Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type TextMatch } from '../lib/api';
import { baseName, dirName, isWindowsPath } from '../lib/paths';

/**
 * Find text in the session's working directory, and read what you find.
 *
 * The `@` mention picker already ranks file *names*. This answers the other
 * question, the one you actually ask while reading a transcript: where is this
 * function called, does that string appear anywhere else, what does the file
 * the agent just edited look like now.
 *
 * Read-only throughout. There is no edit or save here for the same reason the
 * Changes panel has no commit button: a panel that can quietly alter a
 * checkout is a much larger promise than one that reports on it.
 */

/** How long to wait after a keystroke before searching. */
const DEBOUNCE_MS = 250;

/*
 * Every keystroke would be a repository-wide search.
 *
 * Typing "session" issues seven of them, six of which are thrown away, and the
 * bridge does the full walk for each. The pause is short enough that a
 * deliberate typist never notices it and long enough that a fast one issues
 * one search instead of a dozen.
 */
function useDebounced(value: string, ms: number): string {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return settled;
}

export function SessionSearch({ sessionId, runtime }: { sessionId: string; runtime?: string }) {
  const [typed, setTyped] = useState('');
  const [scope, setScope] = useState('');
  const [open, setOpen] = useState<TextMatch | null>(null);
  const query = useDebounced(typed.trim(), DEBOUNCE_MS);
  // Debounced too: it is a text field, and typing a path is as many keystrokes
  // as typing a query.
  const subdir = useDebounced(scope.trim(), DEBOUNCE_MS);

  /*
   * jcode only, and said so rather than shown broken.
   *
   * Claude Code and Codex run as subprocesses with no bridge to ask, so the
   * endpoint answers 501. Rendering the box anyway would offer a search that
   * always fails, which is worse than saying plainly that it is unavailable.
   */
  const supported = runtime !== 'codex' && runtime !== 'claude-code';

  const results = useQuery({
    queryKey: ['search', sessionId, query, subdir],
    queryFn: () => api.searchText(sessionId, query, subdir),
    enabled: supported && query.length > 0,
    staleTime: 30_000,
    retry: false,
  });

  if (!supported) {
    return (
      <p className="text-[12px] text-fg-subtle">
        Searching files is only available for jcode sessions.
      </p>
    );
  }

  return (
    <div className="space-y-2">
      <label className="flex items-center gap-1.5 rounded-lg border border-border bg-bg px-2 py-1.5 focus-within:border-brand-500/60">
        <UIcon name="solar:magnifer-bold-duotone" size={13} className="shrink-0 text-fg-subtle" aria-hidden />
        <input
          type="search"
          value={typed}
          onChange={(event) => setTyped(event.target.value)}
          placeholder="Find in files"
          aria-label="Find in files"
          className="w-full bg-transparent text-[12px] text-fg outline-none placeholder:text-fg-subtle"
        />
      </label>

      {/* Scope, secondary to the query and placed under it. A monorepo answers
          "where is this called" with hits from three packages at once, and
          narrowing to the one being read is the difference between a list you
          can scan and a list you cannot. */}
      <label className="flex items-center gap-1.5 rounded-lg border border-border/70 bg-bg/60 px-2 py-1 focus-within:border-brand-500/60">
        <UIcon name="solar:folder-bold-duotone" size={12} className="shrink-0 text-fg-subtle" aria-hidden />
        <input
          type="text"
          value={scope}
          onChange={(event) => setScope(event.target.value)}
          placeholder="Anywhere in the working directory"
          aria-label="Limit to a folder"
          className="w-full bg-transparent text-[11px] text-fg outline-none placeholder:text-fg-subtle"
        />
      </label>

      <Results
        sessionId={sessionId}
        query={query}
        typed={typed}
        subdir={subdir}
        results={results}
        open={open}
        setOpen={setOpen}
      />
    </div>
  );
}

function Results({
  sessionId,
  query,
  typed,
  subdir,
  results,
  open,
  setOpen,
}: {
  sessionId: string;
  query: string;
  typed: string;
  subdir: string;
  results: ReturnType<typeof useQuery<{ matches: TextMatch[]; query: string }>>;
  open: TextMatch | null;
  setOpen: (match: TextMatch | null) => void;
}) {
  // Nothing typed is not an empty state to apologise for.
  if (!typed.trim()) {
    return <p className="text-[12px] text-fg-subtle">Search this session&rsquo;s files.</p>;
  }
  // Typed but not yet searched: the debounce window. Saying "no matches" here
  // would be a lie that corrects itself a moment later.
  if (query !== typed.trim() || results.isLoading) {
    return <Spinner size="sm" label="Searching" />;
  }
  if (results.isError) {
    return <p className="text-[12px] text-danger">That search could not be run.</p>;
  }

  const matches = results.data?.matches ?? [];
  if (matches.length === 0) {
    return (
      <p className="text-[12px] text-fg-subtle">
        {/* Naming the folder matters: without it, a scoped search that finds
            nothing looks like the text is nowhere in the project. */}
        No matches for &ldquo;{query}&rdquo;
        {subdir ? ` in ${subdir}` : ''}.
      </p>
    );
  }

  return (
    <ul className="space-y-0.5">
      {matches.map((match) => (
        <Match
          // Path and line are not unique on their own: one line can hold two
          // matches, which differ only by column.
          key={`${match.path}:${match.line}:${match.column}`}
          sessionId={sessionId}
          match={match}
          query={query}
          open={
            open?.path === match.path && open?.line === match.line && open?.column === match.column
          }
          onToggle={() => setOpen(open?.path === match.path && open?.line === match.line ? null : match)}
        />
      ))}
    </ul>
  );
}

/**
 * One hit, with the file a click away.
 *
 * Fetched only when opened, for the same reason the Changes panel fetches a
 * diff only when opened: a result list is small and the files behind it are
 * not.
 */
function Match({
  sessionId,
  match,
  query,
  open,
  onToggle,
}: {
  sessionId: string;
  match: TextMatch;
  query: string;
  open: boolean;
  onToggle: () => void;
}) {
  const file = useQuery({
    queryKey: ['file', sessionId, match.path],
    queryFn: () => api.readFile(sessionId, match.path),
    enabled: open,
    staleTime: 15_000,
    retry: false,
  });

  return (
    <li>
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex w-full flex-col items-start gap-0.5 rounded px-1 py-1 text-left transition-colors hover:bg-bg-subtle/60"
      >
        <span className="flex w-full items-baseline gap-1.5">
          {/* The file name leads and the directory trails, muted: a list of
              twenty hits in one tree is unreadable when every row starts with
              the same forty characters.

              The directory yields first. All three competing equally truncated
              the name itself to "SessionDetail.tes...", which is the one part
              that identifies the row -- observed in the running panel, which
              is narrow. The name now shrinks only after the directory has
              given up all it can. */}
          <span className="shrink-0 truncate text-[12px] font-medium text-fg" title={match.path}>
            {basename(match.path)}
          </span>
          <span className="min-w-0 flex-1 truncate text-[11px] text-fg-subtle">
            {dirname(match.path)}
          </span>
          <span className="shrink-0 text-[11px] tabular-nums text-fg-subtle">:{match.line}</span>
        </span>
        <span className="w-full truncate font-mono text-[11px] leading-relaxed text-fg-muted">
          <Highlighted text={match.preview} query={query} />
        </span>
      </button>

      {open && (
        <div className="mt-1 mb-1.5 ml-1">
          {file.isLoading && <Spinner size="sm" label="Reading the file" />}
          {file.isError && <p className="text-[12px] text-danger">That file could not be read.</p>}
          {file.data && <FileView content={file.data.content} truncated={file.data.truncated} line={match.line} />}
        </div>
      )}
    </li>
  );
}

/**
 * The file, scrolled to the matching line.
 *
 * Line numbers are shown because the result that opened this names one, and a
 * viewer that cannot show you line 1,435 is not much of an answer.
 */
function FileView({
  content,
  truncated,
  line,
}: {
  content: string;
  truncated: boolean;
  line: number;
}) {
  const target = useRef<HTMLTableRowElement | null>(null);
  const lines = useMemo(() => content.split('\n'), [content]);

  useEffect(() => {
    // 'nearest' rather than 'center': centring scrolls the whole side panel,
    // taking the search box off screen along with it.
    target.current?.scrollIntoView({ block: 'nearest' });
  }, [content, line]);

  return (
    <div className="rounded-lg border border-border bg-bg-subtle/40">
      <div className="max-h-72 overflow-auto">
        <table className="w-full border-collapse font-mono text-[11px] leading-relaxed">
          <tbody>
            {lines.map((text, index) => {
              const number = index + 1;
              const hit = number === line;
              return (
                <tr
                  key={number}
                  ref={hit ? target : undefined}
                  className={hit ? 'bg-brand-500/10' : undefined}
                >
                  <td className="w-10 select-none border-r border-border/60 px-1.5 text-right align-top text-fg-subtle tabular-nums">
                    {number}
                  </td>
                  <td className="whitespace-pre-wrap break-words px-2 align-top text-fg-muted">
                    {text}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {/* A viewer that silently shows part of a large file as though it were
          the whole file is worse than one that says so. */}
      {truncated && (
        <p className="border-t border-border/60 px-2 py-1 text-[11px] text-fg-subtle">
          This file was too large to read in full.
        </p>
      )}
    </div>
  );
}

/**
 * Mark what matched inside the previewed line.
 *
 * Case-insensitive, because the search is: highlighting only exact-case
 * occurrences would leave a row that plainly matched with nothing marked.
 */
export function Highlighted({ text, query }: { text: string; query: string }) {
  const parts = useMemo(() => splitOnQuery(text, query), [text, query]);
  return (
    <>
      {parts.map((part, index) =>
        part.hit ? (
          <mark key={index} className="rounded-sm bg-brand-500/25 text-fg">
            {part.text}
          </mark>
        ) : (
          <span key={index}>{part.text}</span>
        ),
      )}
    </>
  );
}

export function splitOnQuery(text: string, query: string): { text: string; hit: boolean }[] {
  if (!query) return [{ text, hit: false }];

  const haystack = text.toLowerCase();
  const needle = query.toLowerCase();
  const parts: { text: string; hit: boolean }[] = [];
  let at = 0;

  for (;;) {
    const found = haystack.indexOf(needle, at);
    if (found < 0) break;
    if (found > at) parts.push({ text: text.slice(at, found), hit: false });
    parts.push({ text: text.slice(found, found + needle.length), hit: true });
    at = found + needle.length;
  }
  if (at < text.length) parts.push({ text: text.slice(at), hit: false });
  return parts;
}

function basename(path: string): string {
  return isWindowsPath(path) ? baseName(path) : path.slice(path.lastIndexOf('/') + 1);
}

function dirname(path: string): string {
  return isWindowsPath(path) ? dirName(path) : (path.lastIndexOf('/') < 0 ? '' : path.slice(0, path.lastIndexOf('/')));
}

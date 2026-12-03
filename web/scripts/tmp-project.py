#!/usr/bin/env python3
"""Stop repeating the project name on every row inside its own project folder.

At 64 rows the sidebar showed "tmp" as a heading and then again on each of the 64
rows beneath it. That is a wasted line per row in the densest part of the UI, and
the larger type made it more obvious.

A row keeps showing its project everywhere else, e.g. in flat search results, where
the folder is genuinely useful context.
"""
import io
import sys

# --- SessionRow: allow the project line to be suppressed --------------------
path = "src/components/SessionList.tsx"
source = io.open(path, encoding="utf-8").read()

EDITS = [
    (
        """  onRename,
  onArchive,
  onRestore,
}: {
  session: SessionSummary;
  selected: boolean;
  onSelect: (id: string) => void;
  /** Omitted where actions are not wanted; the row then renders without a menu. */
  onRename?: (session: SessionSummary) => void;
  onArchive?: (session: SessionSummary) => void;
  onRestore?: (session: SessionSummary) => void;
}) {""",
        """  onRename,
  onArchive,
  onRestore,
  hideProject = false,
}: {
  session: SessionSummary;
  selected: boolean;
  onSelect: (id: string) => void;
  /** Omitted where actions are not wanted; the row then renders without a menu. */
  onRename?: (session: SessionSummary) => void;
  onArchive?: (session: SessionSummary) => void;
  onRestore?: (session: SessionSummary) => void;
  /**
   * Set inside a project folder, where the heading already names the project and
   * repeating it costs a line on every row.
   */
  hideProject?: boolean;
}) {""",
    ),
    (
        """        <div className="mt-0.5 flex items-center gap-1.5 text-[12px] text-fg-muted">
          {session.project && <span className="truncate">{session.project}</span>}
          {session.model && (
            <>
              <span aria-hidden>\u00b7</span>
              <span className="truncate">{session.model}</span>
            </>
          )}
        </div>""",
        """        {/* Hidden entirely when it would be empty, so the row does not reserve a
            blank line for nothing. */}
        {((!hideProject && session.project) || session.model) && (
          <div className="mt-0.5 flex items-center gap-1.5 text-[12px] text-fg-muted">
            {!hideProject && session.project && (
              <span className="truncate">{session.project}</span>
            )}
            {session.model && (
              <>
                {!hideProject && session.project && <span aria-hidden>\u00b7</span>}
                <span className="truncate">{session.model}</span>
              </>
            )}
          </div>
        )}""",
    ),
]

for old, new in EDITS:
    if old not in source:
        sys.exit(f"{path}: pattern not found:\n{old[:200]}")
    source = source.replace(old, new, 1)
io.open(path, "w", encoding="utf-8").write(source)
print(f"{path}: project line is optional")

# --- GroupTree: tell the bucket's rows to hide it ---------------------------
path = "src/components/GroupTree.tsx"
source = io.open(path, encoding="utf-8").read()

# renderSession gains a second argument. Groups are not project-scoped, so only the
# project buckets pass it.
EDITS = [
    (
        """  renderSession: (session: SessionSummary) => ReactNode;""",
        """  renderSession: (session: SessionSummary, options?: { hideProject?: boolean }) => ReactNode;""",
    ),
    (
        """        <div className="max-h-[60vh] space-y-1 overflow-y-auto py-1 pl-3">
          {sessions.map((session) => renderSession(session))}
        </div>""",
        """        <div className="max-h-[60vh] space-y-1 overflow-y-auto py-1 pl-3">
          {/* The heading above already names the project. */}
          {sessions.map((session) => renderSession(session, { hideProject: true }))}
        </div>""",
    ),
]

for old, new in EDITS:
    if old not in source:
        sys.exit(f"{path}: pattern not found:\n{old[:200]}")
    source = source.replace(old, new, 1)
io.open(path, "w", encoding="utf-8").write(source)
print(f"{path}: buckets hide the repeated project")

# --- App: honour the option ------------------------------------------------
path = "src/App.tsx"
source = io.open(path, encoding="utf-8").read()

OLD = """                  renderSession={(session) => (
                    <SessionRow
                      key={session.sessionId}
                      session={session}
                      selected={session.sessionId === selectedId}
                      onSelect={setSelectedId}"""
NEW = """                  renderSession={(session, options) => (
                    <SessionRow
                      key={session.sessionId}
                      session={session}
                      selected={session.sessionId === selectedId}
                      onSelect={setSelectedId}
                      hideProject={options?.hideProject}"""
if OLD not in source:
    sys.exit("App.tsx: renderSession pattern not found")
source = source.replace(OLD, NEW, 1)
io.open(path, "w", encoding="utf-8").write(source)
print("App.tsx: forwards hideProject")

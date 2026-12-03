# Docs: shareable documents in a session (like Claude artifacts)

Asked 3 Nov: "an option like Claude artifacts (sharable docs) in our session, re-model the existing docs feature."

## What exists today

The "docs" in a session are jcode's **side-panel pages**: markdown files jcode keeps under
`~/.jcode/side_panel/<session>/`. Dispatch only reads them (`insights/sidepanel.go`) and shows them as a
tab inside Memory (`SessionPanel.tsx`). Limits:

- Read only, and owned by jcode's files. No history, no edit, nothing the agent can create on purpose.
- Hidden inside Memory, shown as a checklist when they look like a tracker.
- Cannot be shared, copied out or found again outside the session.

## The model

A **Doc** is a titled document that belongs to a session (or to nobody: a loose doc) and has versions.

- Kinds: `markdown` (default) and `html` (shown in a sandboxed frame, scripts off).
- The **agent creates and updates a doc by itself** with the MCP tool `doc_save` (`doc_list`, `doc_read` too),
  the same way Claude makes an artifact. Saving with the same `doc_id` adds a version.
- The **person** can open, edit (adds a version), restore an older version, rename, delete.
- Every save keeps the old version. The doc says who wrote each (agent or person).
- **Sharing** (honest scope):
  - Same access as the session: anyone the session is shared with can read its docs.
  - A share link `/docs/s/<token>`: read only, opens for any signed-in user of the same Dispatch server,
    off by default, revoked by one click (the token is deleted). On a single-user Mac it works on this Mac only.
  - Copy as markdown, download as `.md` or `.html`, so it can leave the app.
  - Not in this version: a public link for people with no Dispatch (needs a hosted copy, see ADR 014).
- jcode's side-panel pages stay readable and show up in the same list as "From jcode", with **Save as doc**
  so they become real docs.

## Where it shows

- Session: a **Docs** section (and full-width tab) above Memory; a new doc from the agent appears there and
  the pet says so once.
- Library: **Docs**, every doc across sessions, search by title.

## Build order (each step tested before the next)

1. Store: migration 46 `docs`, `doc_versions`; methods for save, list, read, versions, restore, delete, share token.
2. API: `/api/v1/sessions/{id}/docs`, `/api/v1/docs`, `/docs/{id}`, `/docs/{id}/versions`, `/docs/{id}/share`,
   `/docs/s/{token}`; session access checked with the existing visibility rules.
3. MCP tools: `doc_save` (change, undoable by restore), `doc_list`, `doc_read`; pet and agent prompt mention them.
4. Web: Docs section and page in the session, viewer, editor, versions, share and copy; Library Docs.
5. Tests with mutation checks; real check on a data copy; PENDING entry; release.

## Decisions taken (change by saying so)

- Docs live in Dispatch's database, not in jcode's files, so they survive and can be shared.
- Size cap 200 KB a version, 50 versions kept a doc.
- HTML docs render in a sandboxed iframe without scripts. Markdown goes through the app's sanitizing renderer.

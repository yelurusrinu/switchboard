# Web Requirements Traceability

Every explicit web-facing requirement, mapped to the concrete check that verifies
it and the result actually observed. Aggregate test counts do not establish this:
each row names a check and what it reported.

Legend for how a requirement is verified:

- **unit** — `pnpm test`, executed in jsdom
- **browser** — `node scripts/browser-check.mjs`, headless Chromium against live jcode
- **api** — `backend/cmd/e2e`, real HTTP/WebSocket against live jcode
- **n/a** — not supported by harness protocol v1; see HARNESS_API_MAPPING.md

---

## Public interfaces of the web app

These are the module boundaries other code depends on, so each is tested directly
rather than only through a component.

Counts below were read from a per-file run, not estimated.

| Module | Public surface | Check | Observed |
| --- | --- | --- | --- |
| `lib/api.ts` | `api.*`, `ApiError`, `tokenStore` | `lib/api.test.ts` | 34 pass: every method's verb/path/body, error envelope, query serialization, id encoding, token storage |
| `lib/transcript.ts` | `applyEvent`, `entriesFromHistory`, `appendUserMessage` | `lib/transcript.test.ts` | 27 pass |
| `lib/useEventSocket.ts` | `useEventSocket` | `lib/useEventSocket.test.ts` | 14 pass: subscribe on open, ordered batches, gap reporting, bounded backoff, unmount cleanup |
| `components/StateBadge.tsx` | `StateBadge`, `formatBytes`, `sessionLabel` | `components/StateBadge.test.tsx` | 14 pass |
| `components/SessionList.tsx` | `SessionList` | `components/SessionList.test.tsx` | 9 pass |
| `components/VirtualTranscript.tsx` | `VirtualTranscript` | `components/VirtualTranscript.test.tsx` | 8 pass |
| `components/ToolEntry.tsx` | `ToolEntry` | via `SessionDetail.test.tsx` | collapsed by default, staged reveal, copy takes the full body |
| `components/SessionDetail.tsx` | `SessionDetail` | `components/SessionDetail.test.tsx` | 21 pass |
| `components/GroupTree.tsx` | `GroupTree`, `SESSION_MIME`, `GROUP_MIME` | `components/GroupTree.test.tsx` | 31 pass |
| `components/SessionList.tsx` | `SessionRow` (draggable row, shared with the tree) | `components/SessionList.test.tsx` + GroupTree tests | drag payload asserted |
| `App.tsx` | `App` | `App.test.tsx` | 12 pass |
| regressions | one per bug found by rendering | `components/transcript-regressions.test.tsx` | 5 pass |

Total 176, all passing. `main.tsx` has no test: it is three lines of wiring with no
branching, and the browser check proves it boots.

## §25 Session input

| Requirement | Check | Observed |
| --- | --- | --- |
| Text prompt | `SessionDetail` "sends a prompt and shows it immediately" | POST issued to `/message`, prompt echoed |
| Multiline input | `SessionDetail` "submits on Enter and inserts a newline on Shift+Enter" | value contains `\n` |
| Submit | same | 202 accepted |
| Cancel draft | `SessionDetail` "does not send an empty or whitespace-only prompt" | no request issued |
| Keyboard submission | Enter test | request issued on Enter |
| Preserve draft during disconnect | not implemented | draft is local state; a full reload loses it. Documented in STATUS.md |
| Interleaved vs queue semantics | `api.steer` distinct from `api.sendMessage` | `lib/api.test.ts` asserts separate endpoints |
| Attachments | n/a | harness supports `images`; no UI yet |

## §26 Stop / interrupt

| Requirement | Check | Observed |
| --- | --- | --- |
| Interrupt current turn | `SessionDetail` "shows an interrupt control only while running" | button present when RUNNING, absent when IDLE |
| Stop/terminate distinct from interrupt | n/a | protocol v1 has only `cancel`; the UI offers one control, not two |
| Disconnect UI without stopping session | `api.closeSession` test | POST `/close` only |

## §27–29 Conversation and streaming

| Requirement | Check | Observed |
| --- | --- | --- |
| User messages | `transcript` "maps each persisted role" | kind `user` |
| Assistant messages | same | kind `assistant` |
| Streaming assistant output | `SessionDetail` "renders streamed text from live events" | text appears in DOM |
| Incremental text rendering | `transcript` "appends consecutive deltas into one assistant entry" | `Hello world` from 3 deltas |
| Avoid duplicate text | `transcript-regressions` "does not duplicate text when the component re-renders" | exactly 1 occurrence |
| Reasoning visibility | `transcript` "keeps reasoning separate from assistant text" | separate entry kinds |
| Tool activity interleaved with text | `transcript` "resumes text in a new entry after a tool completes" | order `assistant, tool, assistant` |
| Turn boundaries | `transcript` "starts a fresh entry for a second turn" | 2 assistant entries |
| Usage information | `SessionDetail` "shows the model and absolute token counts" | counts rendered, no percentage |
| Preserve event order | `useEventSocket` "delivers a batch in order" | seq ascending |
| Handle connection loss | `useEventSocket` "backs off exponentially and stops growing at the cap" | reconnect observed |
| Rehydrate after reconnect | `transcript-regressions` "rebuilds from history when the rehydrate key changes" | history refetched |
| Do not invent content | `transcript` "leaves a historical tool name empty" | name `''` |

## §31 Event ordering / gaps

| Requirement | Check | Observed |
| --- | --- | --- |
| Deduplicate / reject stale | derived transcript is idempotent | re-render yields 1 occurrence |
| Detect gaps | `useEventSocket` "reports a gap when the backend drops events" | `onGap` fired on `dropped: 12` |
| No false gap reports | `useEventSocket` "does not report a gap when nothing was dropped" | `onGap` not called |
| Tolerate a malformed frame | `useEventSocket` "survives a malformed frame" | connection still delivers afterwards |
| Do not treat browser transcript as authoritative | `transcript-regressions` rehydrate test | history replaces live state |

## §33/§34 Reconnection and refresh

| Requirement | Check | Observed |
| --- | --- | --- |
| Bounded exponential backoff | `useEventSocket` "backs off exponentially and stops growing at the cap" | measured delays grow, max observed ≤ 16s |
| No unbounded retry loops | same, plus "stops retrying once unmounted" | no new socket after unmount |
| Reset backoff after success | `useEventSocket` "resets the backoff after a successful connection" | quick retry after a later drop |
| Refresh restores state | `browser` boot + `App` "lists sessions" | dashboard renders from API on load |
| Browser refresh does not affect jcode | `api` e2e | session still listed and openable after Manager restart |

## §37/§38 Tool activity and output

| Requirement | Check | Observed |
| --- | --- | --- |
| Tool name | `SessionDetail` "renders a tool call" | `bash` shown |
| Status | `transcript` tool lifecycle tests | RUNNING → SUCCESS/FAILED |
| Output / error | `transcript` "marks a failed tool and keeps its error" | error retained |
| Expandable details | `SessionDetail` "reveals its output on demand" | hidden then shown |
| Collapsed large results | `ToolEntry` PREVIEW_LIMIT | collapsed by default |
| Truncation | `VirtualTranscript`/`ToolEntry` | first 2000 chars, count reported |
| No duplicate rendering | `transcript-regressions` | 1 occurrence |
| Copy | `SessionDetail` "copies the full output even when the DOM shows a truncated slice" | clipboard receives all 200,000 chars |
| Do not render megabytes (§103) | `SessionDetail` "truncates very large tool output" | 200,000 chars → under 10,000 in the DOM, with a Show more control |

## §46 Context and token usage

| Requirement | Check | Observed |
| --- | --- | --- |
| Input/output/cache tokens | `SessionDetail` usage test | `100 in / 20 out / 5 cached` |
| Context used vs limit | n/a | no limit in protocol v1 |
| Do not invent cost | asserted absent | no percentage or cost in DOM |

## §57–60 Dashboard, list, filters, sorting

| Requirement | Check | Observed |
| --- | --- | --- |
| Running count | `App` "answers which agents need me" | `1 running` |
| Attention required | same | `needs your attention` shown and clickable |
| Status indicators | `StateBadge` tests | distinct label per state |
| Project | `SessionList` "shows project, model, and current activity" | project rendered |
| Current activity | same | activity rendered |
| Provider/model | same | model rendered |
| Last activity | partial | ordered by transcript size; harness exposes no timestamp |
| 50+ sessions without architectural change | `SessionList` "renders 60 sessions without complaint" + `browser` (50 rows, 436 sessions) | renders without error |
| Quick filters | `App` filter buttons | All/Running/Needs attention/Idle/Errors present, `aria-pressed` set |
| Sorting | `api.test` sort parameter | passed through to the API |

## §63 Accessibility

| Requirement | Check | Observed |
| --- | --- | --- |
| Keyboard navigation | `SessionList` rows are buttons; `App` ⌘K/⌘N | focusable, shortcuts fire |
| Semantic labels | `SessionDetail` `getByLabelText('Message the agent')` | resolves |
| Not colour alone | `StateBadge` "gives every state a distinct word" | text differs per state |
| Accessible status | `App` `role="status"` on the running counter | present |
| Live-region noise control | `VirtualTranscript` `aria-live="off"` | asserted |
| Reduced motion | `index.css` media query | present (not asserted in jsdom) |

## §64/§65/§66 Loading, empty, error states

| Requirement | Check | Observed |
| --- | --- | --- |
| LOADING | `VirtualTranscript` "shows a loading state instead of an empty transcript" | spinner present |
| EMPTY | `VirtualTranscript` "explains an empty transcript" | "No messages yet" |
| ERROR, actionable | `SessionDetail` "reports a failure to open with a retry" | message + Retry |
| No server | `App` "explains a backend that is not reachable" | message + Retry |
| DISCONNECTED | `SessionDetail` "labels a non-live connection" | `RECONNECTING` shown |
| No stack traces | `api` e2e: details suppressed outside dev | `details` empty |

## §100 Browser security

| Requirement | Check | Observed |
| --- | --- | --- |
| Sanitize rendered agent content | `SessionDetail` "does not execute HTML from agent output" | no injected global, no `script` element, no live `img` |
| Sanitize live deltas | `SessionDetail` "does not execute HTML arriving in a live delta" | no injected global |
| Sanitize tool output | `SessionDetail` "does not execute HTML inside tool output" | no injected global |
| Prevent script execution in a real engine | `browser` step 8 | no injected global, 0 `script` elements in `main` |
| No secrets in local storage | `api.test` "stores only the Manager token" | `Object.keys` is exactly `['jcode-manager.token']` |

## §102 Transcript virtualization

| Requirement | Check | Observed |
| --- | --- | --- |
| Do not render the entire transcript | `browser` "only a window of rows is mounted" | 15 of 656 rows, 549 DOM nodes |
| Virtualized messages | `VirtualTranscript` "mounts a window rather than every row" | 500 entries → far fewer rows |
| Preserve scroll position | `VirtualTranscript` "positions rows absolutely" + browser scroll area | rows translated, document not reflowed |
| Follow new output only when pinned | implemented in `VirtualTranscript`; not asserted in jsdom, which has no scrolling | see gaps below |
| Lazy rendering | `VirtualTranscript` "grows the mounted set as entries are added, without mounting everything" | 400 entries → under 100 rows |
| Full-length scroll area | `VirtualTranscript` "sizes the scroll area for the full transcript" | > 1000px in jsdom; 52,544px in browser |

## Groups, sub-groups, and drag-and-drop

The user asked for groups, sub-groups, and the ability to drag existing sessions
into them, defaulting to grouping by project folder. Each capability below names
the check that verifies it and what it reported. "browser" rows come from
`scripts/groups-check.mjs`, which drives real mouse-driven drags in Chromium
against live jcode; jsdom dispatches drag events but performs no real drag.

| Requirement | Check | Observed |
| --- | --- | --- |
| Create a group | `GroupTree` "creates a top-level group" + browser step 4 | created via UI, appears in the tree |
| Create a sub-group | `GroupTree` "creates a sub-group under an existing group" + browser step 5 | parent id sent; depth 1 confirmed |
| Nest to arbitrary depth | `GroupTree` "shows nested groups at increasing depth" + browser step 3 | three levels rendered, indentation increases |
| Bounded nesting | store `TestNestingIsBounded` | 11th level refused with `ErrGroupDepth` |
| Move a subtree without overflowing the cap | store `TestMoveRespectsDepthForTheWholeSubtree` | refused; the moved group's own depth is not sufficient |
| Drag a session into a group | `GroupTree` "assigns it to that group" + browser step 6 | real mouse drag moved it, 0 → 1 session |
| Drag into a nested sub-group | `GroupTree` "assigns it to a nested sub-group" | assigned to the child, not the parent |
| Drag a session out | `GroupTree` "ungroups it when dropped on the ungrouped zone" + browser step 10 | real drag, 1 → 0 |
| Drag a group into another group | `GroupTree` "renests it under another group" + browser step 7 | depth 0 → 1 |
| A subtree travels with its parent | browser step 7 | the child reached depth 2 |
| Drag a group to the top level | `GroupTree` "moves it to the top level" | null parent sent |
| Refuse a cycle | store `TestMoveGroupRefusesToMakeAGroupItsOwnAncestor` (3 directions), API `TestMoveIntoOwnDescendantIsRefused…`, browser step 8 | 400 `OPERATION_REJECTED`, message names the cause, tree unchanged |
| Ignore a group dropped on itself | `GroupTree` "ignores a group dropped onto itself" | no request issued |
| Ignore an unrelated drag | `GroupTree` "does not respond to a drag carrying nothing it understands" | no highlight, no request |
| Visible drop feedback | `GroupTree` "highlights a group while a session hovers over it" | class changes on dragover, reverts on dragleave |
| Rename a group | `GroupTree` "renames a group on double-click" | patch issued with the new name |
| Cancel a rename | `GroupTree` "abandons a rename on Escape" | no request issued |
| Delete a group | `GroupTree` "deletes a group", store `TestDeleteGroupCascadesToSubtreeButNotSessions` | subtree removed; sessions ungrouped; unrelated metadata intact |
| Collapse and expand | `GroupTree` "toggles collapse", browser step 9 | persisted across a page reload |
| Collapse state is announced | `GroupTree` "reports collapse state to assistive technology" | `aria-expanded` reflects it |
| Session count per group | `GroupTree` "counts the sessions in each group" | badge scoped to the row |
| Default: group by project folder | `GroupTree` "buckets unfiled sessions by project folder", browser step 2 | 11 folders on the live machine |
| Busiest folder first | `GroupTree` "buckets unfiled sessions by project folder, busiest first" | order asserted |
| Sessions with no project are reachable | `GroupTree` "labels sessions with no project" | "No project" bucket |
| Folder health at a glance | `GroupTree` "surfaces running and attention counts on a project bucket" | running and attention counts rendered |
| The busiest folder opens on arrival | `App` "reveals a project bucket's sessions when it is expanded", groups step 2 | 80 rows visible with no clicking |
| Other folders start collapsed | `GroupTree` "surfaces running and attention counts on a project bucket", groups step 2 | `aria-expanded=false`; the fleet does not render at once |
| A busy folder does not hide its siblings | groups step 2 screenshot `g1-by-project.png` | the open list scrolls within itself; sibling folders stay on screen |
| Missing history does not crash the pane | `transcript` "treats absent history as empty rather than throwing" | an absent `messages` array renders empty |
| Rename a session | actions step 4 | header, sidebar, and jcode's own title all updated |
| Rename from a sidebar row | `SessionList` "offers rename and archive on a row", row-actions step 3 | jcode recorded the new title |
| Archive from a sidebar row | `SessionList` "offers rename and archive on a row", row-actions step 4 | confirmed, then archived rather than deleted |
| Nothing ever offers to delete | `SessionList` "never offers to delete" | no Delete item exists; protocol v1 cannot delete |
| Archived rows offer Restore | `SessionList` "offers restore instead of archive once archived", row-actions step 5 | round trip completed through the UI |
| Archived sessions stay reachable | `sessions` `TestIncludeArchivedOverridesTheHidingFilters`, row-actions step 5 | "Show archived" overrides the size and recency filters |
| Left pane is legible | `left pane legibility` "uses no font size below the floor" | nothing under 12px in the sidebar; was 10px |
| Small pills override the library's 10px | `left pane legibility` "every small StatusPill overrides the upstream 10px" | caught two real misses when written |
| Paste an image | `pasting an image` "uploads a pasted image and puts its path in the draft", paste step 3 | file written beside the session, path inserted |
| Pasted bytes are intact | paste step 4 | byte-identical on disk, still a PNG |
| Typed text is preserved | `pasting an image` "keeps what was already typed", paste step 3 | draft not overwritten |
| Text pastes are untouched | `pasting an image` "leaves ordinary text pastes alone", paste step 5 | no upload, no interception |
| Drop works like paste | `pasting an image` "accepts a dropped image too" | same handler |
| A failed paste is reported | `pasting an image` "says so when the upload fails, rather than losing the image silently" | error shown with a dismiss |
| Only real images are accepted | `TestSniffImageRejectsThingsThatAreNotImages` | SVG, scripts, and executables refused |
| The declared type is not trusted | `TestUploadImageIgnoresTheDeclaredType` | extension comes from the bytes; the client name is discarded |
| Images are size-bounded | `TestUploadImageRejectsBadInput` | over 10MB refused with 413 |
| Expanding a group shows its sessions | `expanding a group shows its sessions` "renders the sessions of an expanded group without needing it selected", expand step | selection is no longer required |
| Collapsing hides them | `expanding a group shows its sessions` "does not mount rows for a collapsed group" | rows are not mounted while closed |
| The group name expands too | `expanding a group shows its sessions` "toggles collapse when the group name is clicked" | same gesture as the disclosure |
| The group chevron changes | expand step | rotates 90deg; verified against the project folder's |
| Add Group is not a link | expand step | computed text-decoration is none |
| Groups do not toggle project folders | `project buckets are independent of the group selection` "does not toggle a bucket when a group is selected" | clicking a group leaves every folder untouched |
| Folder state ignores group selection | `project buckets are independent of the group selection` "does not toggle a bucket when the active group changes" | activeGroupId changing does not move a folder |
| Folders toggle independently | `project buckets are independent of the group selection` "still toggles the bucket that was clicked" | opening one does not close another |
| Notices render markdown | `system notices` "keeps notice text intact for the renderer to format" | background task summaries no longer print raw markers |
| Expand and collapse differ visibly | six-items step 1 | the disclosure rotates 90deg between states |
| Group actions need no hover | six-items steps 2+3 | opacity 1 at rest, 26x26, icons drawn |
| New session in a group | six-items steps 2+3 | action present; created session is filed into that group |
| Count sits beside the name | six-items step 4 | count 4px after the name, 100px before the actions |
| A session has its own URL | `session routing` "reads a session id out of the path", six-items step 5 | `/s/<id>`; the Go handler already falls back to index.html |
| Refresh reopens the session | six-items step 6 | same session id after reload |
| Malformed URL does not blank the app | `session routing` "survives a malformed escape rather than blanking the app" | `/s/%` yields no selection |
| Drafts survive reload | `per-session drafts` "keeps drafts separate per session", six-items step 6 | text intact after reload |
| Drafts do not leak between sessions | six-items step 6 | another session opens empty; returning restores the draft |
| Storage failure does not break typing | `per-session drafts` "survives a storage failure without throwing" | private browsing and full quotas both throw |
| Controls are icons, not characters | `left pane legibility` "tree controls use icons, not text glyphs" | text glyphs banned; +/x/chevrons are vector icons |
| Icon names are real | `left pane legibility` "every icon name is a full Iconify slug" | Iconify draws an empty svg for a typo rather than failing |
| Icons actually draw | row-actions step 2 | 2 shapes measured in a 26x26 target |
| Row actions are direct buttons | `row actions` "offers rename and archive on a row" | no menu; two icon buttons |
| Size sits on the metadata line | `row actions` "shows the transcript size on the metadata line" | off the title line, which carries state |
| Filters are toggles, not links | actions step 2 | Never-used and Archived are switches |
| Tree controls are tappable | `left pane legibility` "every tree glyph control declares a hit area" | chevron, +, and x each 26x26; were 8x18 |
| Bucket chevron is aligned and sized | `left pane legibility` "the project bucket chevron declares a box" | matches the group chevron beside it |
| No redundant project label | `project label` "omits the project when the container already names it" | inside a project folder the row drops the repeated name |
| Project shown where it is context | `project label` "shows the project by default" | flat search results keep it |
| No blank meta line | `project label` "renders no meta line when there is nothing to put in it" | the row does not reserve empty space |
| The row menu does not hijack selection | `SessionList` "does not select the session when the menu is opened" | opening the menu leaves the session closed |
| One selection per click | `SessionList` "selects once per click, not twice" | wrapper and inner button do not both fire |
| Archive a session | actions step 5 | confirmed, hidden from the default list, still present as archived |
| Archive never claims to delete | actions step 5 | dialog says the transcript is kept; protocol v1 has no session deletion |
| A running turn is visible | actions step 6 | header leaves "Idle" while the turn streams |
| Recent work is not buried | actions step 2, `sessions` `TestRecencyWindowNeverHidesRunningOrAttentionSessions` | 7 of 576 in the last 3 days; running and attention sessions exempt |
| Withheld sessions are disclosed | actions step 2 | "Show never-used sessions too" is offered |
| Newest first, not largest | `sessions` `TestDefaultSortPrefersNewestOverLargest` | creation time recovered from the session id |
| Session creation time | `sessions` `TestCreatedFromID` | parsed from the id; implausible values rejected |
| The active filter never hides live work | `sessions` `TestOnlyActiveHidesEmptyShellsButNeverLiveWork` | running, attention, watched, named, and grouped sessions always kept |
| Project is not a drop target | `GroupTree` "does not accept drops on a project bucket" | no assign call; the Manager cannot move a session between directories |
| Groups are per server | store `TestGroupsAreScopedPerServer` | a remote group does not appear in the local tree |
| Only authorized users rearrange | API `TestGroupEndpointsRequirePermission` | viewer reads 200, every mutation 403 |
| Route precedence | API `TestReorderRouteIsNotCapturedByTheIDRoute` | `/groups/reorder` reaches the reorder handler |

| Reorder siblings by drag | `GroupTree` "reorders siblings when dropped near a row's top edge", browser step 11 | drop in the top edge zone reorders; order changed and the group stayed at its level |
| Reorder vs nest are distinct | `GroupTree` "nests when dropped in the middle of a row" | mid-row drop nests, no reorder call |
| A session drop never reorders | `GroupTree` "always nests a session, regardless of where on the row it lands" | assignment issued, no reorder |
| Drop position is computed from the event | `GroupTree` "reorders on a drop with no preceding dragover" | correct branch without primed state |

### Built but not reachable from the UI

Stated plainly rather than implied:

- **Group colour** is stored and patchable, with no UI to set it.

Sibling reordering is now reachable: dropping a group on the top ~40% of a row (at
least 10px) places it before that row instead of nesting inside, shown by a line
above the row rather than a filled highlight.

## §137 Optimistic UI

| Requirement | Check | Observed |
| --- | --- | --- |
| Optimistic only for Manager state | prompt echo is local; jcode state comes from events | asserted in regressions |
| Replaced once confirmed | `transcript-regressions` "shows a sent prompt once, not twice" | 0 duplicates |
| Confirmed by history | `browser` "the prompt is recorded exactly once" | 1 in history |

---

## Known gaps

Stated rather than implied:

- **Draft survives a dropped connection but not a page reload** (§25). It is
  component state, not persisted.
- **"Follow new output when pinned" is not asserted in jsdom**, which does not
  scroll. The behaviour is implemented and visible in the browser screenshots, but
  no automated check covers it.
- **Last-activity ordering uses transcript size** as a proxy (§60); the harness
  exposes no per-session timestamp.
- **Reduced-motion CSS is not asserted**; jsdom does not evaluate media queries.
- **The browser check is Chromium-only** and is not in CI, because it needs both a
  Manager and a live jcode.
- **No router**, so a session is not addressable by URL (§34 partially).
- Filters for branch, server, and date (§59) are not built; the harness supplies no
  branch, and there is one server in Phase 1.

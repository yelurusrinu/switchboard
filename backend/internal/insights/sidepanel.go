package insights

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

/**
 * The agent's own side-panel pages.
 *
 * jcode lets a session keep long-lived notes beside the conversation: a page is
 * a markdown file, and the session's `index.json` names them and says which one
 * is focused. A pending tracker is the motivating case, a table of what is open
 * and who is waiting on whom, maintained across many turns and days.
 *
 * These are worth surfacing in the Manager for the same reason todos and memory
 * are: they are the durable state of a session, and reading them should not
 * require opening the terminal the agent runs in. Read-only and best effort,
 * exactly like every other insight here. jcode owns these files; the Manager
 * only looks.
 */

// SidePanelPage is one page of a session's side panel.
type SidePanelPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Markdown as written. Rendered by the client, which already sanitizes.
	Content string `json:"content"`
	// Focused is the page jcode last had open, so the Manager can show the same
	// one rather than guessing that the first is the interesting one.
	Focused   bool       `json:"focused"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	// Truncated says the page was longer than the read limit. Surfaced rather
	// than hidden: a tracker cut off mid-table would otherwise look complete.
	Truncated bool `json:"truncated,omitempty"`
}

// SidePanel is every page a session keeps, focused first.
type SidePanel struct {
	Pages []SidePanelPage `json:"pages"`
}

/**
 * A ceiling on how much of one page is read.
 *
 * These are hand-maintained notes, so a real one is a few kilobytes; the
 * observed pending tracker is under 4KB. The limit exists so a runaway or
 * accidentally-huge file cannot be pulled into memory and shipped to a browser
 * on every poll, not because a large page is expected.
 */
const maxSidePanelBytes = 256 * 1024

type rawSidePanelIndex struct {
	FocusedPageID string `json:"focused_page_id"`
	Pages         []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		FilePath  string `json:"file_path"`
		Format    string `json:"format"`
		Source    string `json:"source"`
		UpdatedAt int64  `json:"updated_at_ms"`
	} `json:"pages"`
}

/**
 * SidePanel reads the pages jcode keeps for a session.
 *
 * The session id becomes a path segment, so it is rejected unless it is a plain
 * id: a caller-supplied value must never escape the side_panel directory.
 *
 * A missing directory is not an error. Most sessions never open a side panel,
 * and an empty result is the honest answer for them.
 */
func (r Root) SidePanel(sessionID string) (*SidePanel, error) {
	out := &SidePanel{Pages: []SidePanelPage{}}
	if r.Dir == "" || !safeID(sessionID) {
		return out, nil
	}

	dir := filepath.Join(r.Dir, "side_panel", sessionID)
	data, err := os.ReadFile(filepath.Join(dir, "index.json"))
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		// A session that never opened a side panel simply has no pages.
		return out, nil
	default:
		return nil, err
	}

	var index rawSidePanelIndex
	if err := json.Unmarshal(data, &index); err != nil {
		// jcode owns this format and may extend it. An index this version
		// cannot parse means "no pages" rather than a broken session pane.
		return out, nil
	}

	for _, page := range index.Pages {
		/**
		 * The path in the index is trusted only after it is checked to be
		 * inside this session's own directory.
		 *
		 * It is jcode's file rather than user input, so this is not defence
		 * against an attacker so much as against a stale or hand-edited index
		 * pointing somewhere surprising: reading an arbitrary path off disk and
		 * serving it over HTTP is not a thing to do on trust.
		 */
		path := page.FilePath
		if path == "" {
			continue
		}
		resolved, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		if !withinDir(dir, resolved) {
			continue
		}

		content, truncated, err := readCapped(resolved, maxSidePanelBytes)
		if err != nil {
			// One unreadable page must not lose the others.
			continue
		}

		entry := SidePanelPage{
			ID:        page.ID,
			Title:     page.Title,
			Content:   content,
			Focused:   page.ID != "" && page.ID == index.FocusedPageID,
			Truncated: truncated,
		}
		// The index carries a timestamp, but the file is the fact: a page edited
		// outside jcode would leave the index stale.
		if st, statErr := os.Stat(resolved); statErr == nil {
			mod := st.ModTime().UTC()
			entry.UpdatedAt = &mod
		} else if page.UpdatedAt > 0 {
			mod := time.UnixMilli(page.UpdatedAt).UTC()
			entry.UpdatedAt = &mod
		}
		if entry.Title == "" {
			entry.Title = entry.ID
		}
		out.Pages = append(out.Pages, entry)
	}

	// Focused first, then most recently touched: the page jcode had open is the
	// one the user was last looking at, and after that recency is the best
	// available guess at interest.
	sort.SliceStable(out.Pages, func(i, j int) bool {
		if out.Pages[i].Focused != out.Pages[j].Focused {
			return out.Pages[i].Focused
		}
		a, b := out.Pages[i].UpdatedAt, out.Pages[j].UpdatedAt
		if a != nil && b != nil && !a.Equal(*b) {
			return a.After(*b)
		}
		return false
	})
	return out, nil
}

// withinDir reports whether path is dir itself or something inside it.
// Both sides are cleaned, so `..` cannot walk out through a crafted path.
func withinDir(dir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel != ".." && !hasDotDotPrefix(rel)
}

func hasDotDotPrefix(rel string) bool {
	return len(rel) >= 3 && rel[0] == '.' && rel[1] == '.' && os.IsPathSeparator(rel[2])
}

/**
 * readCapped reads at most limit bytes, reporting whether more was left.
 *
 * io.ReadFull rather than a bare Read: one Read is not required to fill the
 * buffer, so a large file could return a short first chunk and be reported as
 * complete when it was not. Reading one byte past the limit is what
 * distinguishes "exactly at the limit" from "longer than the limit".
 */
func readCapped(path string, limit int64) (string, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer file.Close()

	buf := make([]byte, limit+1)
	n, err := io.ReadFull(file, buf)
	// Both mean "the file ended", which is the normal case for a short page.
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", false, err
	}
	if int64(n) > limit {
		return string(buf[:limit]), true, nil
	}
	return string(buf[:n]), false, nil
}

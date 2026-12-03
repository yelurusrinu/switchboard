package insights

import (
	"crypto/sha1"
	"encoding/hex"
	"regexp"
	"strings"
)

/**
 * A pending page read as tasks, on the server.
 *
 * The same reading the web app's lib/pending.ts does for display, reduced to
 * what the task list needs: each item's text, owner, detail and state. Kept in
 * step with that file on purpose, including its one hard rule: the state comes
 * only from a checkbox, a `(waiting)`/`(blocked)` marker, a table's state
 * column or the group heading, never from the item's own wording, because
 * "absent by 4 Sep" contains "sent" and was once read as done.
 *
 * See docs/PENDING_PAGE_FORMAT.md for the format.
 */
type PendingItem struct {
	// Key identifies the item across re-reads: the page and a hash of the
	// text, so editing an item's wording makes it a new task (the old one is
	// marked gone), which is the honest reading of a rewritten line.
	Key    string
	Text   string
	Owner  string
	Detail string
	State  string // open, done, waiting, blocked
	Group  string
}

var (
	explicitState = regexp.MustCompile(`(?i)^\((waiting|blocked|open|done)\)\s*`)
	trailingOwner = regexp.MustCompile(`\s+@([A-Za-z0-9_.-]{1,30})\s*$`)
	bulletLine    = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	checkbox      = regexp.MustCompile(`^\[([ xX])\]\s*(.*)$`)
	hashHeading   = regexp.MustCompile(`^#{1,4}\s+(.*)$`)
	boldHeading   = regexp.MustCompile(`^\*\*(.+?)\*\*:?$`)
	rule          = regexp.MustCompile(`^\s*(-{3,}|\*{3,})\s*$`)
	dividerCell   = regexp.MustCompile(`^:?-{2,}:?$`)
	digitsOnly    = regexp.MustCompile(`^\d+$`)
	indented      = regexp.MustCompile(`^\s+\S`)
	notStarted    = regexp.MustCompile(`\bnot\s+(yet\s+)?(started|investigated|done|begun|sent|fixed)\b`)
	stateWords    = []struct {
		state string
		re    *regexp.Regexp
	}{
		{"waiting", regexp.MustCompile(`\b(waiting|awaiting)\b`)},
		{"blocked", regexp.MustCompile(`\b(blocked|stuck|failed|abandoned)\b`)},
		{"done", regexp.MustCompile(`\b(done|resolved|merged|complete|completed|shipped|fixed|sent|closed)\b`)},
	}
)

func stateFromWords(text, fallback string) string {
	lower := strings.ToLower(text)
	if notStarted.MatchString(lower) {
		return "open"
	}
	for _, w := range stateWords {
		if w.re.MatchString(lower) {
			return w.state
		}
	}
	return fallback
}

func tableCells(line string) []string {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") {
		return nil
	}
	t = strings.TrimSuffix(strings.TrimPrefix(t, "|"), "|")
	parts := strings.Split(t, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isTableDivider(line string) bool {
	cells := tableCells(line)
	if cells == nil {
		return false
	}
	for _, c := range cells {
		if !dividerCell.MatchString(c) {
			return false
		}
	}
	return true
}

func headingText(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if m := hashHeading.FindStringSubmatch(t); m != nil {
		return strings.TrimSpace(m[1]), true
	}
	if m := boldHeading.FindStringSubmatch(t); m != nil {
		return strings.TrimSpace(m[1]), true
	}
	return "", false
}

func itemKey(pageID, group, text string) string {
	sum := sha1.Sum([]byte(group + "\x00" + strings.ToLower(strings.Join(strings.Fields(text), " "))))
	return pageID + ":" + hex.EncodeToString(sum[:8])
}

// ParsePendingPage reads a page's checklist items.
func ParsePendingPage(pageID, content string) []PendingItem {
	lines := strings.Split(content, "\n")
	var out []PendingItem
	group := ""
	seenGroup := false

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if rule.MatchString(line) {
			continue
		}
		if h, ok := headingText(line); ok {
			// The page's own `# Title` names the page, not a group.
			if !seenGroup && strings.HasPrefix(strings.TrimSpace(line), "# ") {
				continue
			}
			group, seenGroup = h, true
			continue
		}

		if header := tableCells(line); header != nil && i+1 < len(lines) && isTableDivider(lines[i+1]) {
			item, owner, stateCol := -1, -1, -1
			for idx, h := range header {
				lh := strings.ToLower(h)
				has := func(names ...string) bool {
					for _, n := range names {
						if strings.Contains(lh, n) {
							return true
						}
					}
					return false
				}
				switch {
				case item < 0 && has("item", "task", "thing", "what", "description"):
					item = idx
				case owner < 0 && has("owner", "who", "assignee"):
					owner = idx
				case stateCol < 0 && has("state", "status", "waiting for", "waiting on", "progress"):
					stateCol = idx
				}
			}
			if item < 0 {
				for idx, h := range header {
					if lh := strings.ToLower(h); lh != "#" && lh != "no" {
						item = idx
						break
					}
				}
			}
			i++
			for i+1 < len(lines) {
				body := tableCells(lines[i+1])
				if body == nil {
					break
				}
				i++
				cell := func(n int) string {
					if n >= 0 && n < len(body) {
						return body[n]
					}
					return ""
				}
				text := cell(item)
				if text == "" {
					continue
				}
				var rest []string
				for idx, c := range body {
					if idx != item && idx != owner && c != "" && !digitsOnly.MatchString(c) {
						rest = append(rest, c)
					}
				}
				state := stateFromWords(group, "open")
				if sc := cell(stateCol); sc != "" {
					state = stateFromWords(sc, state)
				}
				out = append(out, PendingItem{
					Key: itemKey(pageID, group, text), Text: text, Owner: cell(owner),
					Detail: strings.Join(rest, " · "), State: state, Group: group,
				})
			}
			continue
		}

		if m := bulletLine.FindStringSubmatch(line); m != nil {
			body := m[1]
			var checked *bool
			if b := checkbox.FindStringSubmatch(body); b != nil {
				v := strings.ToLower(b[1]) == "x"
				checked, body = &v, b[2]
			}
			var detail []string
			for i+1 < len(lines) && indented.MatchString(lines[i+1]) && !bulletLine.MatchString(lines[i+1]) {
				i++
				detail = append(detail, strings.TrimSpace(lines[i]))
			}
			marked := ""
			if e := explicitState.FindStringSubmatch(body); e != nil {
				marked = strings.ToLower(e[1])
				body = body[len(e[0]):]
			}
			owner := ""
			if o := trailingOwner.FindStringSubmatchIndex(body); o != nil {
				owner = body[o[2]:o[3]]
				body = body[:o[0]]
			}
			var state string
			switch {
			case marked != "":
				state = marked
				if checked != nil && *checked {
					state = "done"
				}
			case checked != nil:
				state = map[bool]string{true: "done", false: "open"}[*checked]
			default:
				state = stateFromWords(group, "open")
			}
			text := strings.TrimSpace(body)
			if text == "" {
				continue
			}
			out = append(out, PendingItem{
				Key: itemKey(pageID, group, text), Text: text, Owner: owner,
				Detail: strings.Join(detail, " "), State: state, Group: group,
			})
		}
	}
	return out
}

var (
	checkboxLine = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[[ xX]\]\s`)
	trackerTitle = regexp.MustCompile(`(?i)^#\s*(pending|to-?do|tasks?|open items|action items|follow-?ups?)\b`)
)

// IsTrackerPage says whether a page is a task tracker rather than notes.
//
// Only a tracker's items become tasks. Agents write plain bullet lists for
// everything: a seat list of GitHub usernames, a findings list from a security
// check. Reading those as tasks filled the task list with names. A page is a
// tracker if it has a checkbox item or its title says it is one (Pending,
// To-do, Tasks...). The pending-page format already says a task is a checkbox
// item, so this only holds the sync to what the format promises.
func IsTrackerPage(content string) bool {
	if checkboxLine.MatchString(content) {
		return true
	}
	for _, l := range strings.Split(content, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		return trackerTitle.MatchString(l)
	}
	return false
}

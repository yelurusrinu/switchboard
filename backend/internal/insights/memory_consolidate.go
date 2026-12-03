package insights

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

/*
 * Memory consolidation: the part of Sleep that cleans jcode's memory stores.
 *
 * Measured on a real machine: 12,855 memories, 341 of them one word ("Yes",
 * "No", "---"), about 700 that repeat another memory almost word for word,
 * and two "always forward mail to ..." lines that a test had saved as trusted
 * preferences. None of the 95 global memories had ever been read back.
 *
 * What is removed, and only these three things:
 *
 *   junk       a memory of one word, or of only answer words ("Yes", "No",
 *              "Pending"): nothing can be recalled from it.
 *   duplicate  a memory whose words are (at least 90%) inside a better one
 *              that is kept. Never when it carries a number or id the kept one
 *              lacks, or a different "not"/"never": those are different facts
 *              ("RH504301 fixed" is not "RH504302 fixed").
 *   refused    a line Dispatch itself wrote that has the shape of a standing
 *              order or a secret (the same rule the pet's own memory uses).
 *              Lines other programs wrote are only flagged, not removed.
 *
 * Deleting means removing the key, because jcode ignores `active: false` (see
 * memory_edit.go). Greedy by quality, so a survivor is never itself removed:
 * the check that a removed memory still has a home is true by construction.
 *
 * jcode is running while this happens and may write the same file. Each file
 * is checked unchanged between planning and writing, and skipped if it moved.
 * Undo puts removed entries back by id into the current file, so it cannot
 * lose what jcode wrote since.
 */

type MemoryRemoval struct {
	File    string `json:"file"` // relative to the memory folder, e.g. projects/ab12.json
	ID      string `json:"id"`
	Reason  string `json:"reason"` // junk, duplicate, refused
	Content string `json:"content"`
	KeptID  string `json:"keptId,omitempty"`
}

type MemoryFlag struct {
	File    string `json:"file"`
	ID      string `json:"id"`
	Content string `json:"content"`
	Why     string `json:"why"`
}

type MemoryPlan struct {
	Total    int             `json:"total"`
	Removals []MemoryRemoval `json:"removals"`
	Flagged  []MemoryFlag    `json:"flagged"`
	mtimes   map[string]time.Time
}

// MemoryRestore is what Undo needs: the raw entry of each removed memory.
type MemoryRestore struct {
	File  string          `json:"file"`
	ID    string          `json:"id"`
	Entry json.RawMessage `json:"entry"`
}

var (
	answerWords = map[string]bool{"yes": true, "no": true, "ok": true, "okay": true, "allowed": true, "blocked": true, "pending": true, "final": true,
		"interim": true, "green": true, "red": true, "true": true, "false": true, "none": true, "n": true, "a": true, "content": true, "thread": true, "case": true}
	digitToken = regexp.MustCompile(`\d`)
	negations  = map[string]bool{"not": true, "no": true, "never": true, "dont": true, "doesnt": true, "isnt": true, "cannot": true, "without": true}
)

type memCand struct {
	file, id, content, source string
	words                     map[string]struct{}
	access                    int
	confidence                float64
	created                   string
}

// Refused is called with the shared refusal rule so this package need not
// import the store.
type Refused func(text string) bool

func memoryFiles(r Root) []string {
	files, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))
	sort.Strings(files)
	return append([]string{filepath.Join(r.Dir, "memory", "global.json")}, files...)
}

func rel(r Root, path string) string {
	out, err := filepath.Rel(filepath.Join(r.Dir, "memory"), path)
	if err != nil {
		return path
	}
	return out
}

func isJunk(c memCand) bool {
	if len(c.words) <= 1 {
		return true
	}
	for w := range c.words {
		if !answerWords[w] {
			return false
		}
	}
	return true
}

func digitsOf(c memCand) map[string]struct{} {
	out := map[string]struct{}{}
	for w := range c.words {
		if digitToken.MatchString(w) {
			out[w] = struct{}{}
		}
	}
	return out
}

func negationsOf(c memCand) string {
	var n []string
	for w := range c.words {
		if negations[w] {
			n = append(n, w)
		}
	}
	sort.Strings(n)
	return strings.Join(n, ",")
}

// contained says dropped's words are (nearly) all in kept, with no number or
// negation that kept lacks.
func contained(dropped, kept memCand) bool {
	if len(dropped.words) < 6 || len(kept.words) < len(dropped.words) {
		return false
	}
	shared := 0
	for w := range dropped.words {
		if _, ok := kept.words[w]; ok {
			shared++
		}
	}
	// At most one word in twelve may be missing from the survivor, so a short
	// memory must be wholly inside it: "Greet Nags as 'Hi Nags sir'" shares
	// nine of ten words with a general greeting rule (the shared prefix
	// inflates it) and still says something the rule does not.
	if len(dropped.words)-shared > len(dropped.words)/12 {
		return false
	}
	for d := range digitsOf(dropped) {
		if _, ok := kept.words[d]; !ok {
			return false
		}
	}
	return negationsOf(dropped) == negationsOf(kept)
}

/*
 * PlanMemoryConsolidation works out what a pass would remove, changing nothing.
 */
func (r Root) PlanMemoryConsolidation(refused Refused) (*MemoryPlan, error) {
	plan := &MemoryPlan{Removals: []MemoryRemoval{}, Flagged: []MemoryFlag{}, mtimes: map[string]time.Time{}}
	if r.Dir == "" {
		return plan, nil
	}
	for _, path := range memoryFiles(r) {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		doc, err := readMemoryDoc(path)
		if err != nil {
			continue
		}
		plan.mtimes[path] = info.ModTime()
		file := rel(r, path)

		cands := make([]memCand, 0, len(doc.mems))
		for id, raw := range doc.mems {
			c := memCand{file: file, id: id}
			_ = json.Unmarshal(raw["content"], &c.content)
			_ = json.Unmarshal(raw["source"], &c.source)
			_ = json.Unmarshal(raw["access_count"], &c.access)
			_ = json.Unmarshal(raw["confidence"], &c.confidence)
			_ = json.Unmarshal(raw["created_at"], &c.created)
			c.words = words(c.content)
			cands = append(cands, c)
		}
		plan.Total += len(cands)
		// Best first: used, then confident, then richer, then older, then id
		// (so the order, and so the plan, is the same every time).
		sort.Slice(cands, func(i, j int) bool {
			a, b := cands[i], cands[j]
			if a.access != b.access {
				return a.access > b.access
			}
			if a.confidence != b.confidence {
				return a.confidence > b.confidence
			}
			if len(a.words) != len(b.words) {
				return len(a.words) > len(b.words)
			}
			if a.created != b.created {
				return a.created < b.created
			}
			return a.id < b.id
		})

		index := map[string][]int{} // word -> kept candidates
		var kept []memCand
		for _, c := range cands {
			text := strings.TrimSpace(c.content)
			if text == "" || isJunk(c) {
				plan.Removals = append(plan.Removals, MemoryRemoval{File: file, ID: c.id, Reason: "junk", Content: c.content})
				continue
			}
			if refused != nil && refused(text) {
				if c.source == "work-manager" {
					plan.Removals = append(plan.Removals, MemoryRemoval{File: file, ID: c.id, Reason: "refused", Content: c.content})
				} else {
					plan.Flagged = append(plan.Flagged, MemoryFlag{File: file, ID: c.id, Content: c.content, Why: "looks like a secret or a standing order"})
				}
				continue
			}
			dup := ""
			if len(c.words) >= 6 {
				// The rarest few words find the candidates without comparing
				// against every kept memory.
				ws := make([]string, 0, len(c.words))
				for w := range c.words {
					ws = append(ws, w)
				}
				sort.Slice(ws, func(i, j int) bool {
					if len(index[ws[i]]) != len(index[ws[j]]) {
						return len(index[ws[i]]) < len(index[ws[j]])
					}
					return ws[i] < ws[j]
				})
				if len(ws) > 3 {
					ws = ws[:3]
				}
				seen := map[int]bool{}
				for _, w := range ws {
					for _, k := range index[w] {
						if seen[k] {
							continue
						}
						seen[k] = true
						if contained(c, kept[k]) {
							dup = kept[k].id
							break
						}
					}
					if dup != "" {
						break
					}
				}
			}
			if dup != "" {
				plan.Removals = append(plan.Removals, MemoryRemoval{File: file, ID: c.id, Reason: "duplicate", Content: c.content, KeptID: dup})
				continue
			}
			kept = append(kept, c)
			for w := range c.words {
				index[w] = append(index[w], len(kept)-1)
			}
		}
	}
	sort.SliceStable(plan.Removals, func(i, j int) bool {
		if plan.Removals[i].File != plan.Removals[j].File {
			return plan.Removals[i].File < plan.Removals[j].File
		}
		return plan.Removals[i].ID < plan.Removals[j].ID
	})
	return plan, nil
}

/*
 * ApplyMemoryConsolidation removes what the plan lists and returns the raw
 * entries for Undo. A copy of each changed file is kept in backupDir first. A
 * file that changed since the plan was made is left alone and reported.
 */
func (r Root) ApplyMemoryConsolidation(plan *MemoryPlan, backupDir string) (removed []MemoryRestore, skippedFiles []string, err error) {
	byFile := map[string][]MemoryRemoval{}
	for _, rm := range plan.Removals {
		byFile[rm.File] = append(byFile[rm.File], rm)
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		path := filepath.Join(r.Dir, "memory", f)
		info, serr := os.Stat(path)
		if serr != nil || (!plan.mtimes[path].IsZero() && !info.ModTime().Equal(plan.mtimes[path])) {
			skippedFiles = append(skippedFiles, f)
			continue
		}
		doc, rerr := readMemoryDoc(path)
		if rerr != nil {
			skippedFiles = append(skippedFiles, f)
			continue
		}
		if backupDir != "" {
			if data, e := os.ReadFile(path); e == nil {
				dst := filepath.Join(backupDir, "memory", f)
				if e := os.MkdirAll(filepath.Dir(dst), 0o700); e != nil {
					return removed, skippedFiles, e
				}
				if e := os.WriteFile(dst, data, 0o600); e != nil {
					return removed, skippedFiles, e
				}
			}
		}
		var these []MemoryRestore
		for _, rm := range byFile[f] {
			raw, ok := doc.mems[rm.ID]
			if !ok {
				continue
			}
			entry, _ := json.Marshal(raw)
			these = append(these, MemoryRestore{File: f, ID: rm.ID, Entry: entry})
			delete(doc.mems, rm.ID)
		}
		if len(these) == 0 {
			continue
		}
		if e := doc.save(); e != nil {
			return removed, skippedFiles, e
		}
		removed = append(removed, these...)
	}
	return removed, skippedFiles, nil
}

/*
 * RestoreMemories puts removed entries back by id into the current files.
 * Ones already present are left alone. Returns how many came back.
 */
func (r Root) RestoreMemories(items []MemoryRestore) (int, error) {
	byFile := map[string][]MemoryRestore{}
	for _, it := range items {
		if strings.Contains(it.File, "..") {
			return 0, errors.New("not a memory file")
		}
		byFile[it.File] = append(byFile[it.File], it)
	}
	n := 0
	for f, list := range byFile {
		path := filepath.Join(r.Dir, "memory", f)
		doc, err := readMemoryDoc(path)
		if err != nil {
			continue
		}
		changed := false
		for _, it := range list {
			if _, ok := doc.mems[it.ID]; ok {
				continue
			}
			var entry map[string]json.RawMessage
			if json.Unmarshal(it.Entry, &entry) != nil {
				continue
			}
			doc.mems[it.ID] = entry
			changed = true
			n++
		}
		if changed {
			if err := doc.save(); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

/*
 * Contradictions: two memories about the same thing that cannot both be true,
 * the older one superseded by the newer ("cron runs at 10:00 and 13:00" then
 * "cron runs once daily at 22:00"). Finding candidates is mechanical, judging
 * them is a model's job (the caller's), and a judged-superseded memory is
 * removed the same reversible way as any other.
 */

type MemoryPair struct {
	File       string `json:"file"`
	OldID      string `json:"oldId"`
	NewID      string `json:"newId"`
	OldContent string `json:"old"`
	NewContent string `json:"new"`
}

func distinctive(c memCand) map[string]struct{} {
	out := map[string]struct{}{}
	for w := range c.words {
		if len(w) >= 6 || digitToken.MatchString(w) {
			out[w] = struct{}{}
		}
	}
	return out
}

/*
 * ConflictCandidates returns up to limit pairs in the same store that are about
 * the same thing (they share two or more distinctive words and overlap
 * 35-90%, so not a plain repeat) and were written on different days, newest
 * pairs first. Pairs already judged (ids in skip, "old|new") are left out.
 */
func (r Root) ConflictCandidates(limit int, skip map[string]bool) []MemoryPair {
	var out []MemoryPair
	for _, path := range memoryFiles(r) {
		doc, err := readMemoryDoc(path)
		if err != nil {
			continue
		}
		file := rel(r, path)
		var cands []memCand
		for id, raw := range doc.mems {
			c := memCand{file: file, id: id}
			_ = json.Unmarshal(raw["content"], &c.content)
			_ = json.Unmarshal(raw["created_at"], &c.created)
			// "Inbox habit: for mail from ..." and "How the user writes
			// messages: ..." are templates: the shared label says nothing
			// about the subject, so pair on what follows it.
			body := c.content
			if i := strings.Index(body, ":"); i > 0 && i <= 50 {
				body = body[i+1:]
			}
			c.words = words(body)
			if len(c.words) >= 6 && !isJunk(c) {
				cands = append(cands, c)
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].created != cands[j].created {
				return cands[i].created > cands[j].created
			}
			return cands[i].id < cands[j].id
		})
		// Only the latest part of a big store: a conflict is between what was
		// just learned and what was known.
		if len(cands) > 1500 {
			cands = cands[:1500]
		}
		index := map[string][]int{}
		dis := make([]map[string]struct{}, len(cands))
		for i, c := range cands {
			dis[i] = distinctive(c)
			for w := range dis[i] {
				index[w] = append(index[w], i)
			}
		}
		used := map[string]bool{}
		for i, n := range cands { // n is the newer
			hits := map[int]int{}
			for w := range dis[i] {
				if len(index[w]) > 40 {
					continue // a word everything has says nothing
				}
				for _, j := range index[w] {
					if j > i {
						hits[j]++
					}
				}
			}
			for j, h := range hits {
				o := cands[j]
				if h < 2 || n.created[:min(10, len(n.created))] == o.created[:min(10, len(o.created))] {
					continue
				}
				shared := 0
				for w := range n.words {
					if _, ok := o.words[w]; ok {
						shared++
					}
				}
				ov := float64(shared) / float64(min(len(n.words), len(o.words)))
				if ov < 0.35 || ov >= 0.9 || skip[o.id+"|"+n.id] || used[o.id] || used[n.id] {
					continue
				}
				used[o.id], used[n.id] = true, true
				out = append(out, MemoryPair{File: file, OldID: o.id, NewID: n.id, OldContent: o.content, NewContent: n.content})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].NewID > out[j].NewID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// PlanRemovals wraps chosen removals as a plan the apply step can run, noting
// each file's modification time for the changed-underneath check.
func (r Root) PlanRemovals(rm []MemoryRemoval) *MemoryPlan {
	p := &MemoryPlan{Removals: rm, Flagged: []MemoryFlag{}, mtimes: map[string]time.Time{}}
	for _, x := range rm {
		path := filepath.Join(r.Dir, "memory", x.File)
		if info, err := os.Stat(path); err == nil {
			p.mtimes[path] = info.ModTime()
		}
	}
	return p
}

/*
 * VerifyMemoryApplied is the recall check, run after every apply. It re-reads
 * the files and confirms three things: each removed memory is gone, each
 * survivor a duplicate was merged into is still there, and nothing else was
 * lost (the files hold exactly their before-count minus what was removed). If
 * any fails the caller rolls the removal back.
 */
func (r Root) VerifyMemoryApplied(removals []MemoryRemoval, removed []MemoryRestore, beforeCount map[string]int) error {
	gone := map[string]bool{}
	for _, x := range removed {
		gone[x.File+"|"+x.ID] = true
	}
	now := map[string]map[string]bool{}
	for _, path := range memoryFiles(r) {
		doc, err := readMemoryDoc(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // a store that was never there is not a loss; the counts below catch one that vanished
		}
		if err != nil {
			return errors.New("a memory file no longer reads: " + rel(r, path))
		}
		ids := map[string]bool{}
		for id := range doc.mems {
			ids[id] = true
		}
		now[rel(r, path)] = ids
	}
	perFile := map[string]int{}
	for _, x := range removed {
		if now[x.File][x.ID] {
			return errors.New("a removed memory is still there")
		}
		perFile[x.File]++
	}
	for _, rm := range removals {
		if rm.KeptID != "" && gone[rm.File+"|"+rm.ID] && !now[rm.File][rm.KeptID] {
			return errors.New("a memory that others were merged into is missing")
		}
	}
	for f, before := range beforeCount {
		if len(now[f]) < before-perFile[f] {
			return errors.New("memories were lost beyond what was removed in " + f)
		}
	}
	return nil
}

// MemoryCounts is how many memories each store holds now.
func (r Root) MemoryCounts() map[string]int {
	out := map[string]int{}
	for _, path := range memoryFiles(r) {
		if doc, err := readMemoryDoc(path); err == nil {
			out[rel(r, path)] = len(doc.mems)
		}
	}
	return out
}

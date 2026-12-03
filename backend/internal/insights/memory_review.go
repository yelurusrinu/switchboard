package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

/*
 * Which memories are worth a second look.
 *
 * Not "old ones". That was the obvious framing and the data rejects it: on a
 * real store the oldest memory was 27 days old and the median was 8, because
 * these accumulate over weeks of work rather than years. Sorting by age would
 * have produced a list whose top entry was arbitrary.
 *
 * What the data does show, on the same 1,968-memory store:
 *
 *   - 70 pairs overlapping by more than 80% of their words. The agent
 *     re-records what it has already learned, in slightly different wording,
 *     and both copies then get retrieved.
 *   - 95 memories the agent itself marked below 0.35 confidence, 37 of which
 *     have never been retrieved at all. The clearest example was "the working
 *     directory is /tmp", which was true for one session and is now noise.
 *
 * Those are the two lists. Both are things the agent said about its own
 * memories rather than inferences this code invented, which matters because
 * the user is being asked to delete something on the strength of them.
 */

// ReviewReason says why a memory was surfaced, so the UI can explain itself.
type ReviewReason string

const (
	// ReasonDuplicate means another memory says nearly the same thing.
	ReasonDuplicate ReviewReason = "duplicate"
	// ReasonUnsure means the agent recorded it with low confidence and has
	// never retrieved it since.
	ReasonUnsure ReviewReason = "unsure"
)

// ReviewItem is one memory worth looking at, with the reason attached.
type ReviewItem struct {
	Memory
	Reason ReviewReason `json:"reason"`
	// Counterpart is the other memory in a duplicate pair. Empty otherwise.
	Counterpart *Memory `json:"counterpart,omitempty"`
}

// ReviewList is what a review pass has to offer.
type ReviewList struct {
	Items []ReviewItem `json:"items"`
	// Total is every memory considered, so the UI can say "12 of 1,968".
	Total int `json:"total"`
}

/*
 * The thresholds.
 *
 * Both are deliberately conservative. This list ends in someone deleting
 * things, so a false positive costs more than a miss: a memory that should
 * have been reviewed and was not is merely still there, while one wrongly
 * presented as a duplicate can be deleted on this code's say-so.
 */
const (
	// Word overlap at which two memories are treated as saying the same thing.
	duplicateOverlap = 0.8
	// Confidence below which the agent was, by its own account, guessing.
	unsureBelow = 0.35
	// Shorter than this and word overlap means little: two six-word memories
	// can share five common words and be unrelated.
	minWordsForOverlap = 6
)

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func words(text string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range nonWord.Split(strings.ToLower(text), -1) {
		if w != "" {
			out[w] = struct{}{}
		}
	}
	return out
}

func overlap(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shared := 0
	for w := range a {
		if _, ok := b[w]; ok {
			shared++
		}
	}
	smaller := len(a)
	if len(b) < smaller {
		smaller = len(b)
	}
	// Against the smaller of the two, so a short memory fully contained in a
	// longer one still reads as a duplicate. Against the union it would not.
	return float64(shared) / float64(smaller)
}

// reviewCandidate is a memory plus the raw fields the review needs.
type reviewCandidate struct {
	Memory
	confidence  float64
	accessCount int
	words       map[string]struct{}
}

/*
 * MemoriesToReview returns the memories worth a second look, across every
 * project store.
 *
 * Scanned whole rather than per project because duplication is not confined to
 * one: the same fact recorded from two directories is exactly the case a
 * per-project scan would miss.
 */
func (r Root) MemoriesToReview(limit int) (*ReviewList, error) {
	out := &ReviewList{Items: []ReviewItem{}}
	if r.Dir == "" {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}

	candidates, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))
	candidates = append(candidates, filepath.Join(r.Dir, "memory", "global.json"))

	all := make([]reviewCandidate, 0, 256)
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file struct {
			Memories map[string]struct {
				rawMemory
				Confidence float64 `json:"confidence"`
			} `json:"memories"`
		}
		if err := json.Unmarshal(data, &file); err != nil {
			// One unreadable store must not deny a review of the others.
			continue
		}
		for _, m := range file.Memories {
			if !m.Active || strings.TrimSpace(m.Content) == "" {
				continue
			}
			all = append(all, reviewCandidate{
				Memory: Memory{
					ID: m.ID, Category: m.Category, Content: m.Content,
					Tags: m.Tags, Trust: m.Trust, AccessCount: m.AccessCount,
				},
				confidence:  m.Confidence,
				accessCount: m.AccessCount,
				words:       words(m.Content),
			})
		}
	}
	out.Total = len(all)

	// Stable order in, stable order out: this list is presented to a person who
	// may act on it twice, and rows must not move between passes.
	sort.SliceStable(all, func(i, j int) bool { return all[i].ID < all[j].ID })

	seen := map[string]bool{}
	items := []ReviewItem{}

	/*
	 * Duplicates first, because they are the more actionable of the two: one
	 * of the pair can simply go, and the reader can see both to decide which.
	 */
	for i := range all {
		if len(all[i].words) < minWordsForOverlap || seen[all[i].ID] {
			continue
		}
		for j := i + 1; j < len(all); j++ {
			if len(all[j].words) < minWordsForOverlap || seen[all[j].ID] {
				continue
			}
			if overlap(all[i].words, all[j].words) < duplicateOverlap {
				continue
			}
			counterpart := all[j].Memory
			items = append(items, ReviewItem{
				Memory:      all[i].Memory,
				Reason:      ReasonDuplicate,
				Counterpart: &counterpart,
			})
			// Both are spoken for: the pair is one decision, and listing the
			// other half separately would ask the same question twice.
			seen[all[i].ID] = true
			seen[all[j].ID] = true
			break
		}
	}

	/*
	 * Then the ones the agent was unsure of and has never used since.
	 *
	 * Both conditions, not either. Low confidence alone catches memories that
	 * are hedged but useful and get retrieved constantly; never-retrieved
	 * alone catches most of the store, because 74% have never been retrieved.
	 */
	for i := range all {
		if seen[all[i].ID] {
			continue
		}
		if all[i].confidence < unsureBelow && all[i].accessCount == 0 {
			items = append(items, ReviewItem{Memory: all[i].Memory, Reason: ReasonUnsure})
			seen[all[i].ID] = true
		}
	}

	if len(items) > limit {
		items = items[:limit]
	}
	out.Items = items
	return out, nil
}

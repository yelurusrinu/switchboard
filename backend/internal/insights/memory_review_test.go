package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

/*
 * Choosing which memories to put in front of someone.
 *
 * This list ends in deletions, so a false positive costs more than a miss: a
 * memory that should have been reviewed and was not is merely still there,
 * while one wrongly presented as a duplicate can be deleted on this code's
 * say-so. The tests are written around that asymmetry.
 *
 * The two signals come from measuring a real 1,968-memory store rather than
 * from intuition. "Old ones" was the obvious framing and the data killed it:
 * the oldest memory was 27 days old and the median was 8.
 */

type fixtureMemory struct {
	id         string
	content    string
	confidence float64
	accessed   int
}

func writeReviewStore(t *testing.T, dir, file string, mems ...fixtureMemory) {
	t.Helper()
	memories := map[string]any{}
	for _, m := range mems {
		memories[m.id] = map[string]any{
			"id":           m.id,
			"category":     "fact",
			"content":      m.content,
			"confidence":   m.confidence,
			"access_count": m.accessed,
			"active":       true,
		}
	}
	path := filepath.Join(dir, "memory", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"memories": memories})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func reasonsByID(list *ReviewList) map[string]ReviewReason {
	out := map[string]ReviewReason{}
	for _, item := range list.Items {
		out[item.ID] = item.Reason
	}
	return out
}

/*
 * The agent re-records what it already knows, in slightly different words, and
 * then retrieves both copies. This was the largest signal in the real store:
 * 70 pairs above 80% overlap.
 */
func TestReviewFindsMemoriesThatSayTheSameThing(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{
			id:         "a",
			content:    "Pincode lookup fallback chain is DDB cache then the postalpincode API then pincode.net",
			confidence: 1,
		},
		fixtureMemory{
			id:         "b",
			content:    "Pincode lookup fallback order is DDB cache then the postalpincode API then pincode.net",
			confidence: 1,
		},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("got %d items, want one decision for the pair", len(list.Items))
	}
	item := list.Items[0]
	if item.Reason != ReasonDuplicate {
		t.Fatalf("reason = %q", item.Reason)
	}
	// Both halves are shown, because the reader has to pick which one to keep.
	if item.Counterpart == nil {
		t.Fatal("the other half of the pair was not included")
	}
	if item.Counterpart.ID == item.ID {
		t.Fatal("a memory was paired with itself")
	}
}

/*
 * A pair is one decision.
 *
 * Listing both halves separately would ask the same question twice and invite
 * deleting both, which loses the fact entirely.
 */
func TestReviewAsksAboutADuplicatePairOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{
			id:         "a",
			content:    "The deployment target for the integration hub is production and never staging",
			confidence: 1,
		},
		fixtureMemory{
			id: "b",
			// The same sentence with one word changed: comfortably over the
			// threshold, so this test is about the pairing and not about where
			// the threshold sits.
			content:    "The deployment target for the integration hub is production and never staging environments",
			confidence: 1,
		},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(list.Items))
	}

	// And the half that was paired away must not come back on its own.
	// Marking only the first of a pair as spoken for leaves the second free to
	// be surfaced again by any later rule, asking about the same fact twice.
	for _, item := range list.Items {
		if item.ID == "b" {
			t.Fatal("the second half of the pair was listed in its own right")
		}
		if item.Counterpart == nil || item.Counterpart.ID != "b" {
			t.Fatalf("the pair does not point at its other half: %+v", item)
		}
	}
}

/*
 * A memory already spoken for by a pair is not raised a second time.
 *
 * The duplicate pass marks both halves; if it marked only the one it reported,
 * the other would fall through to the low-confidence pass and the reader would
 * be asked about the same fact twice, from two directions.
 */
func TestReviewDoesNotRaiseAPairedMemoryAgain(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{
			id:         "keeper",
			content:    "The candidate band arrives inside the additional details payload from the job",
			confidence: 1,
		},
		fixtureMemory{
			id: "twin",
			// Nearly the same words, and separately it would qualify as
			// unsure: zero confidence, never retrieved.
			content:    "The candidate band arrives inside the additional details payload from the job run",
			confidence: 0,
		},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("got %d items, want the pair counted once: %+v", len(list.Items), list.Items)
	}
	if list.Items[0].Reason != ReasonDuplicate {
		t.Fatalf("reason = %q, want the pair to be reported as a duplicate", list.Items[0].Reason)
	}
}

/*
 * Where the line is, stated as a test rather than left to the constant.
 *
 * Two memories that share most of their wording but differ in what they
 * assert are the dangerous case: this list ends in a deletion, so a pair that
 * only nearly matches is left alone.
 */
func TestReviewLeavesNearMissesAlone(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		// 78% overlap: alike in shape, and they say opposite things about the
		// same subject, which is a distinction worth keeping.
		fixtureMemory{id: "a", content: "The deployment target for the hub is production not staging", confidence: 1},
		fixtureMemory{id: "b", content: "The deployment target of the hub is production rather than staging", confidence: 1},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("paired a near miss: %+v", list.Items)
	}
}

// Two memories about different things are not duplicates however alike in shape.
func TestReviewLeavesUnrelatedMemoriesAlone(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{id: "a", content: "The deployment target for the hub is production not staging", confidence: 1},
		fixtureMemory{id: "b", content: "Candidate band arrives inside additional details from the job payload", confidence: 1},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("flagged %d unrelated memories: %+v", len(list.Items), list.Items)
	}
}

/*
 * Short memories are excluded from overlap entirely.
 *
 * Two six-word sentences can share five common words and mean unrelated
 * things, and this list ends in someone deleting one of them.
 */
func TestReviewDoesNotPairVeryShortMemories(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		// Chosen so overlap alone would pair them: four of five words shared
		// against the shorter, which is 100% and well past the threshold. Only
		// the length rule keeps these apart, and they mean different things.
		fixtureMemory{id: "a", content: "Deploy from the staging queue", confidence: 1},
		fixtureMemory{id: "b", content: "Deploy from the staging queue bucket", confidence: 1},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list.Items) != 0 {
		t.Fatalf("paired two short memories: %+v", list.Items)
	}
}

/*
 * Low confidence AND never retrieved. Both, not either.
 *
 * On the real store 74% had never been retrieved, so that alone would surface
 * most of the store; and a hedged memory that gets retrieved constantly is
 * earning its place.
 */
func TestReviewFindsMemoriesTheAgentWasUnsureOf(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{id: "guess", content: "The current working directory is /tmp for this session", confidence: 0.0},
		fixtureMemory{id: "hedged-but-used", content: "Something uncertain but repeatedly useful to know", confidence: 0.1, accessed: 12},
		fixtureMemory{id: "confident", content: "A well established fact about the deployment pipeline", confidence: 1},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	reasons := reasonsByID(list)
	if reasons["guess"] != ReasonUnsure {
		t.Fatalf("the unsure, unused memory was not surfaced: %+v", reasons)
	}
	if _, present := reasons["hedged-but-used"]; present {
		t.Fatal("a low-confidence memory that is retrieved constantly was surfaced")
	}
	if _, present := reasons["confident"]; present {
		t.Fatal("a confident memory was surfaced")
	}
}

/*
 * Duplication is not confined to one project.
 *
 * The same fact recorded from two directories is exactly the case a
 * per-project scan would miss, and exactly the case worth catching.
 */
func TestReviewSpansEveryStore(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "one.json"),
		fixtureMemory{id: "a", content: "The release pipeline promotes to production after the staging smoke test", confidence: 1})
	writeReviewStore(t, dir, filepath.Join("projects", "two.json"),
		fixtureMemory{id: "b", content: "The release pipeline promotes into production after a staging smoke test", confidence: 1})

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Reason != ReasonDuplicate {
		t.Fatalf("cross-project duplicate not found: %+v", list.Items)
	}
}

// The total counts everything considered, so the UI can say "12 of 1,968".
func TestReviewReportsHowMuchWasConsidered(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{id: "a", content: "A well established fact about the deployment pipeline", confidence: 1},
		fixtureMemory{id: "b", content: "Another distinct fact concerning candidate band resolution", confidence: 1},
	)

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 2 {
		t.Fatalf("total = %d, want 2", list.Total)
	}
	if len(list.Items) != 0 {
		t.Fatal("nothing here needs reviewing")
	}
}

/*
 * The order is stable.
 *
 * Someone works down this list deleting things and the page refetches as they
 * go. Rows that reshuffle between passes mean deleting the wrong one.
 */
func TestReviewOrderDoesNotMoveBetweenPasses(t *testing.T) {
	dir := t.TempDir()
	writeReviewStore(t, dir, filepath.Join("projects", "p.json"),
		fixtureMemory{id: "m3", content: "The third uncertain guess about something or other entirely", confidence: 0.1},
		fixtureMemory{id: "m1", content: "The first uncertain guess concerning an unrelated matter here", confidence: 0.1},
		fixtureMemory{id: "m2", content: "A second uncertain note regarding yet another separate topic", confidence: 0.1},
	)
	root := Root{Dir: dir}

	first, err := root.MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 3; pass++ {
		again, err := root.MemoriesToReview(50)
		if err != nil {
			t.Fatal(err)
		}
		if len(again.Items) != len(first.Items) {
			t.Fatalf("pass %d returned %d items, first returned %d", pass, len(again.Items), len(first.Items))
		}
		for i := range again.Items {
			if again.Items[i].ID != first.Items[i].ID {
				t.Fatalf("pass %d reordered: %s where %s was", pass, again.Items[i].ID, first.Items[i].ID)
			}
		}
	}
}

// One unreadable store must not deny a review of the others.
func TestReviewSkipsAnUnreadableStore(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "memory", "projects", "broken.json")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeReviewStore(t, dir, filepath.Join("projects", "good.json"),
		fixtureMemory{id: "guess", content: "An uncertain claim nobody has ever needed to look up", confidence: 0.0})

	list, err := (Root{Dir: dir}).MemoriesToReview(50)
	if err != nil {
		t.Fatalf("a corrupt neighbour denied the review: %v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("got %d items, want the one from the readable store", len(list.Items))
	}
}

// An empty machine has nothing to review and must not be an error.
func TestReviewOnAMachineWithNoMemories(t *testing.T) {
	list, err := (Root{Dir: t.TempDir()}).MemoriesToReview(50)
	if err != nil {
		t.Fatal(err)
	}
	if list.Items == nil {
		t.Fatal("items must be an empty list, never null: the UI maps over it")
	}
	if len(list.Items) != 0 || list.Total != 0 {
		t.Fatalf("got %+v", list)
	}
}

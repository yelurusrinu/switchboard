package store

import (
	"context"
	"errors"
	"testing"
)

// Groups are a hierarchy the user arranges by hand, so the failure modes worth
// testing are structural: a cycle that makes a subtree unreachable, a cascade that
// deletes more or less than expected, and a move that quietly loses sessions.

func TestCreateGroupAtRootAndNested(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	root, err := s.CreateGroup(ctx, "local", "Work", nil)
	if err != nil {
		t.Fatal(err)
	}
	if root.ParentID != nil {
		t.Errorf("a root group should have no parent: %+v", root.ParentID)
	}

	child, err := s.CreateGroup(ctx, "local", "Backend", &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentID == nil || *child.ParentID != root.ID {
		t.Errorf("child parent = %v, want %s", child.ParentID, root.ID)
	}

	grandchild, err := s.CreateGroup(ctx, "local", "Auth service", &child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if grandchild.ParentID == nil || *grandchild.ParentID != child.ID {
		t.Error("sub-groups must nest arbitrarily deep")
	}
}

func TestCreateGroupRejectsEmptyName(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.CreateGroup(context.Background(), "local", "   ", nil); err == nil {
		t.Error("an unnamed group would be unusable in the sidebar")
	}
}

func TestSiblingsGetIncreasingPositions(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	first, _ := s.CreateGroup(ctx, "local", "First", nil)
	second, _ := s.CreateGroup(ctx, "local", "Second", nil)
	third, _ := s.CreateGroup(ctx, "local", "Third", nil)

	// A new group must land at the end, not jump above what the user already has.
	if !(first.Position < second.Position && second.Position < third.Position) {
		t.Errorf("positions did not increase: %d %d %d",
			first.Position, second.Position, third.Position)
	}
}

func TestMoveGroupRefusesToMakeAGroupItsOwnAncestor(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	parent, _ := s.CreateGroup(ctx, "local", "Parent", nil)
	child, _ := s.CreateGroup(ctx, "local", "Child", &parent.ID)
	grandchild, _ := s.CreateGroup(ctx, "local", "Grandchild", &child.ID)

	// Dragging a parent into its own descendant. Allowing it would detach the
	// whole subtree from the root, and nothing in the UI could reach it again.
	if err := s.MoveGroup(ctx, "local", parent.ID, &grandchild.ID, nil); !errors.Is(err, ErrGroupCycle) {
		t.Errorf("moving a parent into its grandchild = %v, want ErrGroupCycle", err)
	}
	if err := s.MoveGroup(ctx, "local", parent.ID, &child.ID, nil); !errors.Is(err, ErrGroupCycle) {
		t.Errorf("moving a parent into its child = %v, want ErrGroupCycle", err)
	}
	if err := s.MoveGroup(ctx, "local", parent.ID, &parent.ID, nil); !errors.Is(err, ErrGroupCycle) {
		t.Errorf("moving a group into itself = %v, want ErrGroupCycle", err)
	}

	// The tree must be unchanged after the refusals.
	reloaded, err := s.Group(ctx, "local", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ParentID != nil {
		t.Errorf("the refused move still altered the tree: parent = %v", reloaded.ParentID)
	}
}

func TestMoveGroupToAnotherBranchAndToRoot(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	work, _ := s.CreateGroup(ctx, "local", "Work", nil)
	personal, _ := s.CreateGroup(ctx, "local", "Personal", nil)
	task, _ := s.CreateGroup(ctx, "local", "Task", &work.ID)

	if err := s.MoveGroup(ctx, "local", task.ID, &personal.ID, nil); err != nil {
		t.Fatal(err)
	}
	moved, _ := s.Group(ctx, "local", task.ID)
	if moved.ParentID == nil || *moved.ParentID != personal.ID {
		t.Errorf("parent after move = %v, want %s", moved.ParentID, personal.ID)
	}

	// Dragging to the top level must be expressible.
	if err := s.MoveGroup(ctx, "local", task.ID, nil, nil); err != nil {
		t.Fatal(err)
	}
	atRoot, _ := s.Group(ctx, "local", task.ID)
	if atRoot.ParentID != nil {
		t.Errorf("parent after moving to root = %v, want nil", atRoot.ParentID)
	}
}

func TestMoveGroupRejectsUnknownIDs(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	real, _ := s.CreateGroup(ctx, "local", "Real", nil)

	if err := s.MoveGroup(ctx, "local", "grp_missing", nil, nil); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("moving an unknown group = %v, want ErrGroupNotFound", err)
	}
	missing := "grp_missing"
	if err := s.MoveGroup(ctx, "local", real.ID, &missing, nil); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("moving into an unknown parent = %v, want ErrGroupNotFound", err)
	}
}

func TestNestingIsBounded(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// Build to the limit, then prove the next level is refused: unbounded depth
	// would produce a tree the sidebar cannot render sensibly.
	var parent *string
	for i := 0; i < MaxGroupDepth; i++ {
		group, err := s.CreateGroup(ctx, "local", "level", parent)
		if err != nil {
			t.Fatalf("creating level %d: %v", i+1, err)
		}
		parent = &group.ID
	}
	if _, err := s.CreateGroup(ctx, "local", "one too deep", parent); !errors.Is(err, ErrGroupDepth) {
		t.Errorf("exceeding the depth limit = %v, want ErrGroupDepth", err)
	}
}

func TestMoveRespectsDepthForTheWholeSubtree(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// A three-level subtree.
	top, _ := s.CreateGroup(ctx, "local", "Top", nil)
	mid, _ := s.CreateGroup(ctx, "local", "Mid", &top.ID)
	if _, err := s.CreateGroup(ctx, "local", "Leaf", &mid.ID); err != nil {
		t.Fatal(err)
	}

	// A deep chain to move it under.
	var deep *string
	for i := 0; i < MaxGroupDepth-1; i++ {
		group, err := s.CreateGroup(ctx, "local", "chain", deep)
		if err != nil {
			t.Fatal(err)
		}
		deep = &group.ID
	}

	// Moving a 3-level subtree under a 9-level chain would exceed the limit, and
	// checking only the moved group's own depth would miss that.
	if err := s.MoveGroup(ctx, "local", top.ID, deep, nil); !errors.Is(err, ErrGroupDepth) {
		t.Errorf("move that overflows via the subtree = %v, want ErrGroupDepth", err)
	}
}

func TestDeleteGroupCascadesToSubtreeButNotSessions(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	parent, _ := s.CreateGroup(ctx, "local", "Parent", nil)
	child, _ := s.CreateGroup(ctx, "local", "Child", &parent.ID)
	grandchild, _ := s.CreateGroup(ctx, "local", "Grandchild", &child.ID)

	if err := s.AssignSession(ctx, "local", "session_a", grandchild.ID, nil); err != nil {
		t.Fatal(err)
	}
	// Session metadata is separate from grouping and must survive.
	favorite := true
	if _, err := s.UpdateSessionMetadata(ctx, "local", "session_a", MetadataPatch{Favorite: &favorite}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteGroup(ctx, "local", parent.ID); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{parent.ID, child.ID, grandchild.ID} {
		if _, err := s.Group(ctx, "local", id); !errors.Is(err, ErrGroupNotFound) {
			t.Errorf("group %s survived the cascade", id)
		}
	}

	// The session must simply be ungrouped, with its own metadata intact.
	assignments, err := s.SessionGroups(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, still := assignments["session_a"]; still {
		t.Error("the session is still assigned to a deleted group")
	}
	metadata, err := s.SessionMetadata(ctx, "local", "session_a")
	if err != nil {
		t.Fatal(err)
	}
	if !metadata.Favorite {
		t.Error("deleting a group destroyed unrelated session metadata")
	}
}

func TestDeleteUnknownGroupReports(t *testing.T) {
	s := openTestStore(t)
	if err := s.DeleteGroup(context.Background(), "local", "grp_nope"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("deleting an unknown group = %v, want ErrGroupNotFound", err)
	}
}

func TestAssignSessionMovesRatherThanDuplicates(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	first, _ := s.CreateGroup(ctx, "local", "First", nil)
	second, _ := s.CreateGroup(ctx, "local", "Second", nil)

	if err := s.AssignSession(ctx, "local", "session_a", first.ID, nil); err != nil {
		t.Fatal(err)
	}
	// Dragging a session from one group to another must move it, not list it twice.
	if err := s.AssignSession(ctx, "local", "session_a", second.ID, nil); err != nil {
		t.Fatal(err)
	}

	tree, err := s.GroupTree(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, group := range tree {
		counts[group.ID] = len(group.SessionIDs)
	}
	if counts[first.ID] != 0 {
		t.Errorf("the session is still in its old group (%d entries)", counts[first.ID])
	}
	if counts[second.ID] != 1 {
		t.Errorf("the new group has %d entries, want 1", counts[second.ID])
	}
}

func TestAssignSessionToEmptyGroupUngroups(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	group, _ := s.CreateGroup(ctx, "local", "Group", nil)
	if err := s.AssignSession(ctx, "local", "session_a", group.ID, nil); err != nil {
		t.Fatal(err)
	}
	// Dragging a session out of every group.
	if err := s.AssignSession(ctx, "local", "session_a", "", nil); err != nil {
		t.Fatal(err)
	}

	assignments, _ := s.SessionGroups(ctx, "local")
	if _, still := assignments["session_a"]; still {
		t.Error("the session was not ungrouped")
	}
}

func TestGroupNamesForSessionReturnsAncestors(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	root, err := s.CreateGroup(ctx, "local", "IHub", nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.CreateGroup(ctx, "local", "Daily Cron - HDFC", &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AssignSession(ctx, "local", "session_a", child.ID, nil); err != nil {
		t.Fatal(err)
	}

	got, err := s.GroupNamesForSession(ctx, "local", "session_a")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Daily Cron - HDFC", "IHub"}
	if len(got) != len(want) {
		t.Fatalf("names = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("names = %+v, want %+v", got, want)
		}
	}
}

func TestAssignSessionRejectsUnknownGroup(t *testing.T) {
	s := openTestStore(t)
	if err := s.AssignSession(context.Background(), "local", "session_a", "grp_nope", nil); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("assigning into an unknown group = %v, want ErrGroupNotFound", err)
	}
}

func TestGroupTreeNestsAndCarriesSessions(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	work, _ := s.CreateGroup(ctx, "local", "Work", nil)
	backend, _ := s.CreateGroup(ctx, "local", "Backend", &work.ID)
	auth, _ := s.CreateGroup(ctx, "local", "Auth", &backend.ID)
	personal, _ := s.CreateGroup(ctx, "local", "Personal", nil)

	_ = s.AssignSession(ctx, "local", "session_1", auth.ID, nil)
	_ = s.AssignSession(ctx, "local", "session_2", auth.ID, nil)
	_ = s.AssignSession(ctx, "local", "session_3", personal.ID, nil)

	tree, err := s.GroupTree(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 {
		t.Fatalf("root groups = %d, want 2", len(tree))
	}

	var workNode *Group
	for _, group := range tree {
		if group.ID == work.ID {
			workNode = group
		}
	}
	if workNode == nil {
		t.Fatal("Work is not at the root")
	}
	if len(workNode.Children) != 1 || workNode.Children[0].ID != backend.ID {
		t.Fatalf("Work children = %+v", workNode.Children)
	}
	authNode := workNode.Children[0].Children
	if len(authNode) != 1 || authNode[0].ID != auth.ID {
		t.Fatalf("Backend children = %+v", authNode)
	}
	if len(authNode[0].SessionIDs) != 2 {
		t.Errorf("Auth sessions = %v, want 2", authNode[0].SessionIDs)
	}
}

func TestGroupTreeSurfacesOrphansRatherThanHidingThem(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	parent, _ := s.CreateGroup(ctx, "local", "Parent", nil)
	child, _ := s.CreateGroup(ctx, "local", "Child", &parent.ID)

	// Break the link directly, simulating a row whose parent vanished. Foreign keys
	// prevent this through the API, so enforcement is lifted for this one statement;
	// skipping instead would mean orphan handling was never actually exercised.
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatalf("could not relax foreign keys: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE session_groups SET parent_id = 'grp_gone' WHERE id = ?`, child.ID); err != nil {
		t.Fatalf("could not orphan the row: %v", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("could not restore foreign keys: %v", err)
	}

	tree, err := s.GroupTree(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, group := range tree {
		if group.ID == child.ID {
			found = true
		}
	}
	if !found {
		t.Error("an orphaned group vanished from the tree instead of appearing at the root")
	}
}

func TestUpdateGroupPatchesOnlyWhatIsGiven(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	group, _ := s.CreateGroup(ctx, "local", "Original", nil)

	color := "#ff0000"
	if _, err := s.UpdateGroup(ctx, "local", group.ID, GroupPatch{Color: &color}); err != nil {
		t.Fatal(err)
	}
	collapsed := true
	updated, err := s.UpdateGroup(ctx, "local", group.ID, GroupPatch{Collapsed: &collapsed})
	if err != nil {
		t.Fatal(err)
	}

	// Collapsing a group must not clear its name or colour.
	if updated.Name != "Original" || updated.Color != color || !updated.Collapsed {
		t.Errorf("patch clobbered other fields: %+v", updated)
	}

	name := "Renamed"
	renamed, err := s.UpdateGroup(ctx, "local", group.ID, GroupPatch{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "Renamed" || !renamed.Collapsed {
		t.Errorf("rename lost state: %+v", renamed)
	}

	if _, err := s.UpdateGroup(ctx, "local", "grp_nope", GroupPatch{Name: &name}); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("patching an unknown group = %v, want ErrGroupNotFound", err)
	}
}

func TestReorderGroups(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	a, _ := s.CreateGroup(ctx, "local", "A", nil)
	b, _ := s.CreateGroup(ctx, "local", "B", nil)
	c, _ := s.CreateGroup(ctx, "local", "C", nil)

	// A drag within one level reverses the order.
	if err := s.ReorderGroups(ctx, "local", []string{c.ID, b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}

	tree, err := s.GroupTree(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{tree[0].ID, tree[1].ID, tree[2].ID}
	want := []string{c.ID, b.ID, a.ID}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestGroupsAreScopedPerServer(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.CreateGroup(ctx, "local", "Local group", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateGroup(ctx, "remote", "Remote group", nil); err != nil {
		t.Fatal(err)
	}

	// Server is a first-class entity, so groups must not bleed across servers when
	// remote support arrives.
	local, err := s.GroupTree(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(local) != 1 || local[0].Name != "Local group" {
		t.Errorf("local tree = %+v", local)
	}
}

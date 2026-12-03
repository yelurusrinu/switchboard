package api

import (
	"context"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func TestOrgTreePlacesPeopleMachinesAndRecurringProblems(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()
	usePack(t, s, store.PackFactory)
	nodes, err := s.buildOrgTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]orgNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	line2 := byID["fa-line2"]
	if len(line2.Assets) != 1 || line2.Assets[0].ID != "P-3" || line2.Lead == nil || line2.Lead.ID != "ravi" {
		t.Fatalf("line 2 = %+v", line2)
	}
	if len(line2.Recurring) == 0 || len(line2.History) == 0 {
		t.Fatalf("line 2 should carry P-3's history and recurring problem: %+v", line2)
	}
	root := byID["fa"]
	if root.Rollup.People != 4 || root.Rollup.Assets != 3 || root.Rollup.Alerts == 0 {
		t.Fatalf("plant rollup = %+v", root.Rollup)
	}

	for _, pack := range []string{store.PackSoftware, store.PackFieldService} {
		usePack(t, s, pack)
		nodes, err := s.buildOrgTree(ctx)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, n := range nodes {
			for _, p := range n.People {
				seen[p.ID] = true
			}
			if n.Parent == "" && n.Rollup.People == 0 {
				t.Fatalf("%s root has no people", pack)
			}
		}
		people, _ := s.Store.People(ctx)
		for _, p := range people {
			if !seen[p.ID] {
				t.Errorf("%s: %s is not placed in the org tree", pack, p.ID)
			}
		}
	}
}

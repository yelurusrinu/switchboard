package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestTemplatesOwnSharedAndVars(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := st.SaveTemplate(ctx, Template{Owner: "u1", Name: "Review PR", Body: "x"}); err == nil {
		t.Fatal("name with a space and capitals should be refused")
	}
	a, err := st.SaveTemplate(ctx, Template{Owner: "u1", Name: "review-pr", Body: "Review {{branch}} for {{focus}}; then {{ branch }} again"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Vars) != 2 || a.Vars[0] != "branch" || a.Vars[1] != "focus" {
		t.Fatalf("vars %v", a.Vars)
	}
	if _, err := st.SaveTemplate(ctx, Template{Owner: "u1", Name: "review-pr", Body: "dup"}); err == nil {
		t.Fatal("duplicate name for the same owner")
	}
	_, _ = st.SaveTemplate(ctx, Template{Owner: "u2", Name: "standup", Body: "Standup", Shared: true})
	_, _ = st.SaveTemplate(ctx, Template{Owner: "u2", Name: "private", Body: "mine"})
	list, _ := st.Templates(ctx, "u1")
	if len(list) != 2 {
		t.Fatalf("u1 sees own + shared, got %d", len(list))
	}
	st.UseTemplate(ctx, list[1].ID)
	st.UseTemplate(ctx, list[1].ID)
	if list, _ = st.Templates(ctx, "u1"); list[0].Uses != 2 {
		t.Fatalf("most used first: %+v", list[0])
	}
	// Not yours: cannot edit or delete.
	if _, err := st.SaveTemplate(ctx, Template{ID: a.ID, Owner: "u2", Name: "review-pr", Body: "hijack"}); err == nil {
		t.Fatal("edit by another owner")
	}
	if err := st.DeleteTemplate(ctx, a.ID, "u2"); err == nil {
		t.Fatal("delete by another owner")
	}
	if err := st.DeleteTemplate(ctx, a.ID, "u1"); err != nil {
		t.Fatal(err)
	}
}

package store

import (
	"context"
	"strings"
	"testing"
)

func TestDocSaveKeepsVersionsAndSkipsNoChange(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d, err := s.SaveDoc(ctx, Doc{SessionID: "s1", Title: "Plan", Content: "# one", By: DocByAgent}, "")
	if err != nil || d.Version != 1 || d.By != DocByAgent {
		t.Fatalf("create: %+v %v", d, err)
	}
	// Same content again: no new version.
	same, _ := s.SaveDoc(ctx, Doc{ID: d.ID, Title: "Plan", Content: "# one", By: DocByAgent}, "")
	if same.Version != 1 {
		t.Fatalf("an unchanged save made version %d", same.Version)
	}
	v2, _ := s.SaveDoc(ctx, Doc{ID: d.ID, Title: "Plan", Content: "# two", By: DocByPerson}, "typo")
	if v2.Version != 2 || v2.SessionID != "s1" {
		t.Fatalf("second: %+v", v2)
	}
	got, _ := s.Doc(ctx, d.ID)
	if got.Content != "# two" || got.By != DocByPerson {
		t.Fatalf("latest wrong: %+v", got)
	}
	vs, _ := s.DocVersions(ctx, d.ID)
	if len(vs) != 2 || vs[0].Version != 2 || vs[1].Content != "# one" || vs[1].By != DocByAgent {
		t.Fatalf("history lost: %+v", vs)
	}
}

func TestDocRestoreMovesForward(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d, _ := s.SaveDoc(ctx, Doc{Title: "T", Content: "a"}, "")
	s.SaveDoc(ctx, Doc{ID: d.ID, Title: "T2", Content: "b"}, "")
	r, err := s.RestoreDoc(ctx, d.ID, 1, DocByPerson)
	if err != nil || r.Version != 3 {
		t.Fatalf("restore should be a NEW version 3: %+v %v", r, err)
	}
	got, _ := s.Doc(ctx, d.ID)
	if got.Content != "a" || got.Title != "T" {
		t.Fatalf("restored wrong: %+v", got)
	}
	if _, err := s.RestoreDoc(ctx, d.ID, 99, DocByPerson); err != ErrDocNotFound {
		t.Fatalf("a missing version must say so, got %v", err)
	}
}

func TestDocLimits(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, err := s.SaveDoc(ctx, Doc{Title: "x", Content: strings.Repeat("a", MaxDocBytes+1)}, ""); err != ErrDocTooBig {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := s.SaveDoc(ctx, Doc{Title: " ", Content: "a"}, ""); err != ErrDocEmpty {
		t.Fatalf("no title: %v", err)
	}
	if _, err := s.SaveDoc(ctx, Doc{ID: "nope", Title: "x", Content: "a"}, ""); err != ErrDocNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	d, _ := s.SaveDoc(ctx, Doc{Title: "x", Content: "0"}, "")
	for i := 1; i <= MaxDocVersions+5; i++ {
		s.SaveDoc(ctx, Doc{ID: d.ID, Title: "x", Content: strings.Repeat("v", i)}, "")
	}
	vs, _ := s.DocVersions(ctx, d.ID)
	if len(vs) != MaxDocVersions || vs[0].Version != MaxDocVersions+6 {
		t.Fatalf("kept %d versions, newest %d", len(vs), vs[0].Version)
	}
}

func TestDocKindOnlyMarkdownOrHTML(t *testing.T) {
	s := openTestStore(t)
	d, _ := s.SaveDoc(context.Background(), Doc{Title: "x", Content: "<b>", Kind: "script"}, "")
	if d.Kind != DocMarkdown {
		t.Fatalf("an unknown kind became %q", d.Kind)
	}
	h, _ := s.SaveDoc(context.Background(), Doc{Title: "x", Content: "<b>", Kind: "HTML"}, "")
	if h.Kind != DocHTML {
		t.Fatalf("html kind lost: %q", h.Kind)
	}
}

func TestDocShareLinkOnOffAndHidesOwner(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d, _ := s.SaveDoc(ctx, Doc{Title: "Shared", Content: "hi", Owner: "u1"}, "")
	if got, _ := s.Doc(ctx, d.ID); got.Shared {
		t.Fatal("a new doc must not be shared")
	}
	tok, err := s.ShareDoc(ctx, d.ID, true)
	if err != nil || len(tok) < 32 {
		t.Fatalf("token %q %v", tok, err)
	}
	via, err := s.DocByShareToken(ctx, tok)
	if err != nil || via.Content != "hi" || via.ShareToken != "" || via.Owner != "" {
		t.Fatalf("link reader got %+v %v (must see content, not the token or owner)", via, err)
	}
	// Off: the old link dies. On again: a different link, and the old one stays dead.
	s.ShareDoc(ctx, d.ID, false)
	if _, err := s.DocByShareToken(ctx, tok); err != ErrDocNotFound {
		t.Fatalf("a revoked link still opens: %v", err)
	}
	tok2, _ := s.ShareDoc(ctx, d.ID, true)
	if tok2 == tok {
		t.Fatal("re-sharing reused the old link")
	}
	if _, err := s.DocByShareToken(ctx, tok); err != ErrDocNotFound {
		t.Fatal("the old link came back")
	}
	if _, err := s.DocByShareToken(ctx, ""); err != ErrDocNotFound {
		t.Fatal("an empty token found something")
	}
}

func TestDocListFiltersAndDelete(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	a, _ := s.SaveDoc(ctx, Doc{SessionID: "s1", Title: "Release notes", Content: "x"}, "")
	s.SaveDoc(ctx, Doc{SessionID: "s2", Title: "Design", Content: "x"}, "")
	if l, _ := s.Docs(ctx, "s1", ""); len(l) != 1 || l[0].Content != "" {
		t.Fatalf("session filter / content in a list: %+v", l)
	}
	if l, _ := s.Docs(ctx, "", "notes"); len(l) != 1 || l[0].ID != a.ID {
		t.Fatalf("title search: %+v", l)
	}
	if err := s.DeleteDoc(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Doc(ctx, a.ID); err != ErrDocNotFound {
		t.Fatal("deleted doc still there")
	}
	if vs, _ := s.DocVersions(ctx, a.ID); len(vs) != 0 {
		t.Fatal("versions outlived the doc")
	}
	if err := s.DeleteDoc(ctx, a.ID); err != ErrDocNotFound {
		t.Fatalf("deleting twice: %v", err)
	}
}

// A link that is short, empty or for a doc that is not there opens nothing, and sharing a doc that does not exist
// says so instead of reporting a link.
func TestDocShareEdges(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if _, err := s.ShareDoc(ctx, "no-such-doc", true); err != ErrDocNotFound {
		t.Fatalf("sharing a missing doc: %v", err)
	}
	d, _ := s.SaveDoc(ctx, Doc{Title: "x", Content: "y"}, "")
	// A doc whose stored token is short (hand-edited or from a bug) must still not open by that short token.
	s.db.ExecContext(ctx, `UPDATE docs SET share_token = 'abc' WHERE id = ?`, d.ID)
	if _, err := s.DocByShareToken(ctx, "abc"); err != ErrDocNotFound {
		t.Fatal("a short token opened a doc")
	}
	// Two docs never share a token.
	a, _ := s.SaveDoc(ctx, Doc{Title: "a", Content: "1"}, "")
	b, _ := s.SaveDoc(ctx, Doc{Title: "b", Content: "2"}, "")
	ta, _ := s.ShareDoc(ctx, a.ID, true)
	tb, _ := s.ShareDoc(ctx, b.ID, true)
	if ta == tb || len(ta) != 48 {
		t.Fatalf("tokens: %q %q", ta, tb)
	}
	if got, _ := s.DocByShareToken(ctx, tb); got.ID != b.ID {
		t.Fatalf("link opened the wrong doc: %s", got.ID)
	}
}

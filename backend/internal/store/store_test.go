package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	// Not t.TempDir(): its cleanup would run before the store is closed, because
	// t.Cleanup is LIFO, and RemoveAll then races SQLite's -wal and -shm files.
	// That fails intermittently with "directory not empty" under load.
	dir, err := os.MkdirTemp("", "jcode-manager-store-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	s, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestMigrationsAreIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migrate.db")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	_ = first.Close()

	// Reopening must not re-apply migrations or fail: this is what happens on
	// every Manager restart and every upgrade.
	second, err := Open(path)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer second.Close()

	var count int
	if err := second.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(migrations) {
		t.Errorf("applied %d migrations, want %d", count, len(migrations))
	}
}

func TestSessionMetadataDefaultsAreEmptyNotMissing(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	// A session with no metadata must read back as zero values rather than an
	// error, so the list endpoint does not need to special-case unknown sessions.
	md, err := s.SessionMetadata(ctx, "local", "never-seen")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if md.Favorite || md.DisplayName != "" || md.Tags == nil {
		t.Errorf("unexpected defaults: %+v", md)
	}
	if len(md.Tags) != 0 {
		t.Errorf("tags = %v, want empty", md.Tags)
	}
}

func TestPatchOnlyChangesSuppliedFields(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	name := "First name"
	favorite := true
	if _, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{
		DisplayName: &name,
		Favorite:    &favorite,
		Tags:        &[]string{"alpha", "beta"},
	}); err != nil {
		t.Fatal(err)
	}

	// A patch that mentions only notes must leave the name, favorite, and tags
	// intact; the UI sends only what the user edited.
	notes := "some notes"
	md, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{Notes: &notes})
	if err != nil {
		t.Fatal(err)
	}
	if md.DisplayName != name {
		t.Errorf("display name = %q, want %q", md.DisplayName, name)
	}
	if !md.Favorite {
		t.Error("favorite was cleared by an unrelated patch")
	}
	if len(md.Tags) != 2 {
		t.Errorf("tags = %v, want 2", md.Tags)
	}
	if md.Notes != notes {
		t.Errorf("notes = %q", md.Notes)
	}
}

func TestTagsAreNormalizedAndDeduplicated(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	md, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{
		Tags: &[]string{"Backend", "backend", "  urgent  ", "", "URGENT"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(md.Tags) != 2 {
		t.Fatalf("tags = %v, want backend and urgent only", md.Tags)
	}
	if md.Tags[0] != "backend" || md.Tags[1] != "urgent" {
		t.Errorf("tags = %v", md.Tags)
	}
}

func TestTagsAreReplacedNotAppended(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{Tags: &[]string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	md, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{Tags: &[]string{"c"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(md.Tags) != 1 || md.Tags[0] != "c" {
		t.Errorf("tags = %v, want [c]", md.Tags)
	}
}

func TestAllSessionMetadataIncludesTagOnlyRows(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.UpdateSessionMetadata(ctx, "local", "s1", MetadataPatch{Tags: &[]string{"x"}}); err != nil {
		t.Fatal(err)
	}
	favorite := true
	if _, err := s.UpdateSessionMetadata(ctx, "local", "s2", MetadataPatch{Favorite: &favorite}); err != nil {
		t.Fatal(err)
	}

	all, err := s.AllSessionMetadata(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("got %d rows, want 2", len(all))
	}
	if len(all["s1"].Tags) != 1 || !all["s2"].Favorite {
		t.Errorf("unexpected rows: %+v", all)
	}
}

func TestProjectsAreKeyedByServerAndPath(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	first, err := s.UpsertProject(ctx, Project{ServerID: "local", Name: "app", Path: "/work/app"})
	if err != nil {
		t.Fatal(err)
	}

	// The same path on the same server must update, not duplicate.
	second, err := s.UpsertProject(ctx, Project{ServerID: "local", Name: "app renamed", Path: "/work/app"})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Errorf("upsert created a duplicate: %s then %s", first.ID, second.ID)
	}
	if second.Name != "app renamed" {
		t.Errorf("name = %q", second.Name)
	}

	// The same path on a different server is a different project, which is what
	// makes remote servers possible later.
	remote, err := s.UpsertProject(ctx, Project{ServerID: "remote", Name: "app", Path: "/work/app"})
	if err != nil {
		t.Fatal(err)
	}
	if remote.ID == first.ID {
		t.Error("the same path on another server must be a separate project")
	}

	local, err := s.Projects(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(local) != 1 {
		t.Errorf("local projects = %d, want 1", len(local))
	}
}

func TestUserTokensAreHashedAndVerifiable(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	user, token, err := s.CreateUser(ctx, "alice", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || len(token) < 32 {
		t.Errorf("token looks too weak: %d chars", len(token))
	}

	// The plaintext token must never be stored.
	var stored string
	if err := s.db.QueryRow(`SELECT token_hash FROM users WHERE id = ?`, user.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token {
		t.Fatal("the plaintext token was stored")
	}

	found, err := s.UserByToken(ctx, token)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if found.ID != user.ID || found.Role != RoleAdmin {
		t.Errorf("resolved the wrong user: %+v", found)
	}

	if _, err := s.UserByToken(ctx, "wrong-token"); err != ErrUserNotFound {
		t.Errorf("wrong token error = %v, want ErrUserNotFound", err)
	}
	if _, err := s.UserByToken(ctx, ""); err != ErrUserNotFound {
		t.Errorf("empty token error = %v", err)
	}
}

func TestRolePermissions(t *testing.T) {
	if !Can(RoleAdmin, PermManageUsers) {
		t.Error("admin should manage users")
	}

	// A developer drives agents but must not mint accounts.
	if Can(RoleDeveloper, PermManageUsers) {
		t.Error("a developer must not manage users")
	}
	if !Can(RoleDeveloper, PermSendMessage) {
		t.Error("a developer should send messages")
	}

	/**
	 * Operator is read-only, and SEND_MESSAGE is the permission that decides
	 * it.
	 *
	 * A message to an agent is how files get written: "read-only" that could
	 * still send one would be a label rather than a rule. This assertion
	 * previously said the opposite, because the word used to mean read-write,
	 * which is exactly why migration 9 moves existing operators to developer
	 * rather than redefining their access underneath them.
	 */
	if Can(RoleOperator, PermSendMessage) {
		t.Error("an operator must not send messages: that is how files get written")
	}
	if !Can(RoleOperator, PermReadSession) {
		t.Error("an operator should read sessions")
	}
	// Interrupt is deliberately granted: stopping a runaway agent is a safety
	// action, not an edit, and the person watching is the one who notices.
	if !Can(RoleOperator, PermInterrupt) {
		t.Error("an operator should be able to stop a running agent")
	}

	// The old name for Operator, kept so stored rows keep working rather than
	// resolving to a role with no permissions at all.
	if Can(RoleViewer, PermSendMessage) {
		t.Error("viewer must stay read-only")
	}
	if !Can(RoleViewer, PermReadSession) {
		t.Error("viewer should read sessions")
	}

	if Can("nonexistent-role", PermReadSession) {
		t.Error("an unknown role must grant nothing")
	}
}

func TestCreateUserRejectsBadInput(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, _, err := s.CreateUser(ctx, "  ", RoleAdmin); err == nil {
		t.Error("an empty name must be rejected")
	}
	if _, _, err := s.CreateUser(ctx, "bob", "wizard"); err == nil {
		t.Error("an unknown role must be rejected")
	}
}

func TestUserCountAndDelete(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	count, err := s.UserCount(ctx)
	if err != nil || count != 0 {
		t.Fatalf("count = %d, err = %v", count, err)
	}

	user, _, err := s.CreateUser(ctx, "carol", RoleOperator)
	if err != nil {
		t.Fatal(err)
	}
	if count, _ := s.UserCount(ctx); count != 1 {
		t.Errorf("count = %d, want 1", count)
	}
	if err := s.DeleteUser(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, user.ID); err != ErrUserNotFound {
		t.Errorf("deleting twice = %v, want ErrUserNotFound", err)
	}
}

func TestPreferences(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, ok, err := s.Preference(ctx, "theme"); err != nil || ok {
		t.Errorf("missing preference reported present: ok=%v err=%v", ok, err)
	}
	if err := s.SetPreference(ctx, "theme", `"dark"`); err != nil {
		t.Fatal(err)
	}
	// Setting again must update rather than fail on the primary key.
	if err := s.SetPreference(ctx, "theme", `"light"`); err != nil {
		t.Fatal(err)
	}
	value, ok, err := s.Preference(ctx, "theme")
	if err != nil || !ok || value != `"light"` {
		t.Errorf("value = %q ok = %v err = %v", value, ok, err)
	}

	all, err := s.Preferences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(all["theme"]) != `"light"` {
		t.Errorf("preferences = %v", all)
	}
}

// Migration versions must be unique and ascending.
//
// A duplicate version is silently skipped rather than rejected, because the
// applied-check sees the earlier row and moves on, so the table it was meant to
// create never appears. That happened once when two people added a migration at
// the same time; this makes the collision a failing test instead of a missing
// table discovered at runtime.
func TestMigrationVersionsAreUniqueAndAscending(t *testing.T) {
	seen := map[int]string{}
	previous := 0
	for _, m := range migrations {
		if other, duplicate := seen[m.version]; duplicate {
			t.Errorf("migration version %d used by both %q and %q", m.version, other, m.name)
		}
		seen[m.version] = m.name
		if m.version <= previous {
			t.Errorf("migration %q has version %d, which does not follow %d", m.name, m.version, previous)
		}
		previous = m.version
	}
}

/*
Codex sessions are recorded so a restart can re-adopt them.

The thread id is the part that matters: it is the CLI's own handle on the
conversation, and without it a restarted Manager starts a fresh one and
silently loses the context of every session it ever ran.
*/
func TestCodexSessionRoundTrip(t *testing.T) {
	s := openTestStore(t)
	created := time.Now().UTC().Truncate(time.Second)

	if err := s.RecordCodexSession("sess-1", "/tmp/work", "thread-abc", created); err != nil {
		t.Fatalf("record: %v", err)
	}

	got, err := s.ListCodexSessions()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want one session, got %d", len(got))
	}
	if got[0].ThreadID != "thread-abc" || got[0].WorkingDir != "/tmp/work" {
		t.Fatalf("round trip lost something: %+v", got[0])
	}
}

/*
A later record without a thread id must not erase the one already known.

The row is written when the session is created, before any turn has run, so the
thread id arrives afterwards. Anything that re-records the session in between,
or after, without knowing it would otherwise wipe the only handle on the
conversation.
*/
func TestRecordingCodexSessionAgainKeepsAKnownThread(t *testing.T) {
	s := openTestStore(t)
	now := time.Now().UTC()

	if err := s.RecordCodexSession("sess-2", "/tmp/work", "", now); err != nil {
		t.Fatalf("first record: %v", err)
	}
	if err := s.RecordCodexSession("sess-2", "/tmp/work", "thread-xyz", now); err != nil {
		t.Fatalf("learning the thread: %v", err)
	}
	// The case this exists for: a re-record that does not know the thread.
	if err := s.RecordCodexSession("sess-2", "/tmp/elsewhere", "", now); err != nil {
		t.Fatalf("third record: %v", err)
	}

	got, _ := s.ListCodexSessions()
	if len(got) != 1 {
		t.Fatalf("want one session, got %d", len(got))
	}
	if got[0].ThreadID != "thread-xyz" {
		t.Fatalf("the known thread must survive, got %q", got[0].ThreadID)
	}
	// The directory, unlike the thread, is meant to be updated.
	if got[0].WorkingDir != "/tmp/elsewhere" {
		t.Fatalf("want the directory updated, got %q", got[0].WorkingDir)
	}
}

func TestForgettingACodexSession(t *testing.T) {
	s := openTestStore(t)
	if err := s.RecordCodexSession("sess-3", "/tmp/work", "t", time.Now()); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := s.ForgetCodexSession("sess-3"); err != nil {
		t.Fatalf("forget: %v", err)
	}
	got, _ := s.ListCodexSessions()
	if len(got) != 0 {
		t.Fatalf("want none left, got %d", len(got))
	}
}

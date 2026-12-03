package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

/*
The migration must apply to a database that already exists in the field.

Versions 5 and 6 are applied in real databases by work that has not reached
this branch, and a migration numbered below the highest a database has seen
never runs: the table would silently not exist and the first query against it
would fail. This copies the developer's own database, if there is one, and
checks the table is really there afterwards.

Skipped when there is no such database, so the suite stays green anywhere else.
*/
func TestMigrationAppliesToAnExistingDatabase(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	live := filepath.Join(home, "Library", "Application Support", "jcode-manager", "manager.db")
	data, err := os.ReadFile(live)
	if err != nil {
		t.Skip("no existing database to upgrade")
	}

	// A copy: this test must never touch the real thing.
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("copy: %v", err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("opening an existing database should migrate it: %v", err)
	}
	defer s.Close()

	// The proof is a query against the new table, not the migration row: a
	// version recorded without its statements having run is exactly the bug.
	if _, err := s.ListCodexSessions(); err != nil {
		t.Fatalf("codex_sessions should exist after migrating: %v", err)
	}
	if err := s.RecordCodexSession("upgrade-check", t.TempDir(), "thread-1", time.Now()); err != nil {
		t.Fatalf("writing to the new table: %v", err)
	}
}

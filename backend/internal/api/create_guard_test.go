package api

import "testing"

// Every default agent runs in the one default-agent folder, so two different tasks started together must not be
// mistaken for a double click; the same task twice still is.
func TestCreateGuardKeyTellsTasksApartInTheSameFolder(t *testing.T) {
	dir := "/home/x/.dispatch/workspaces/default-agent"
	if createGuardKey(dir, "write the report", "") == createGuardKey(dir, "fix the build", "") {
		t.Fatal("two different tasks in one folder share a guard key")
	}
	if createGuardKey(dir, "write the report", "") != createGuardKey(dir, "write the report", "") {
		t.Fatal("the same task twice has two keys, so a double click would start two sessions")
	}
	if createGuardKey(dir, "a", "") == createGuardKey("/other", "a", "") {
		t.Fatal("the same task in two folders shares a key")
	}
}

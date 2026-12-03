package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * The super administrator can be given the whole machine, on purpose.
 *
 * Per-account workspaces are right for a shared server and wrong for a laptop,
 * where the one person running this owns every checkout on disk and their own
 * repositories were unreachable. JCM_SUPERADMIN_ROOT is the switch, and the
 * point of this test is that it is a switch: unset, nothing changes, and it
 * never applies to a lesser role.
 */
func TestSuperAdminRootIsOptedInto(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("JCM_WORKSPACE_ROOT", parent)

	super := &store.User{ID: "usr_super", Name: "Root", Role: store.RoleSuperAdmin}
	developer := &store.User{ID: "usr_dev", Name: "Dev", Role: store.RoleDeveloper}

	// Unset: everyone keeps their own workspace beneath the parent.
	t.Setenv("JCM_SUPERADMIN_ROOT", "")
	got, err := workspaceFor(super)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(got) != parent {
		t.Errorf("workspace = %q, want a directory under %q when the override is unset", got, parent)
	}

	wide := t.TempDir()
	t.Setenv("JCM_SUPERADMIN_ROOT", wide)

	got, err = workspaceFor(super)
	if err != nil {
		t.Fatal(err)
	}
	if got != wide {
		t.Errorf("super administrator root = %q, want %q", got, wide)
	}

	// A developer is unaffected: this widens one role, not the server.
	got, err = workspaceFor(developer)
	if err != nil {
		t.Fatal(err)
	}
	if got == wide || filepath.Dir(got) != parent {
		t.Errorf("developer root = %q, want their own workspace under %q", got, parent)
	}

	// "~" spells the home directory, because that is what a person types.
	home, err := os.UserHomeDir()
	if err == nil {
		t.Setenv("JCM_SUPERADMIN_ROOT", "~")
		got, err = workspaceFor(super)
		if err != nil {
			t.Fatal(err)
		}
		if got != home {
			t.Errorf("~ resolved to %q, want %q", got, home)
		}
	}
}

package brand

import "testing"

func TestSlugAndIdentifier(t *testing.T) {
	old := Name
	defer func() { Name = old }()
	Name = "Acme Hub!"
	if Slug() != "acmehub" || Identifier() != "work.equal.acmehub" {
		t.Fatalf("%s %s", Slug(), Identifier())
	}
	Name = "!!!"
	if Slug() != "app" {
		t.Fatal("an unusable name must still give a folder-safe slug")
	}
}

// The Mac and Linux data folder must never follow the name: an upgrade would lose the user's database.
func TestLegacyFolderIsNotTheName(t *testing.T) {
	if LegacyDataDir != "jcode-manager" {
		t.Fatal("the legacy data folder changed: existing installs would be orphaned")
	}
}

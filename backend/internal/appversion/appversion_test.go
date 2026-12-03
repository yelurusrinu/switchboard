package appversion

import "testing"

/*
Version gating decides whether someone can open the app at all, so the tests
here are mostly about not locking people out by accident. The dangerous
direction is unsupported: every other verdict costs a notification, that one
costs the application.
*/

func TestCurrentWhenUpToDate(t *testing.T) {
	got := Evaluate("1.2.0", Policy{Latest: "1.2.0", MinSupported: "1.0.0", MinRecommended: "1.1.0"})
	if got.Status != StatusCurrent {
		t.Fatalf("want current, got %q", got.Status)
	}
	if got.Message != "" {
		t.Fatalf("a current build should have nothing to say, got %q", got.Message)
	}
}

func TestNewerThanLatestIsCurrent(t *testing.T) {
	// A developer running ahead of the published build is not out of date.
	// Reporting "1.2.0 is available" to someone on 1.3.0 would be nonsense.
	got := Evaluate("1.3.0", Policy{Latest: "1.2.0", MinSupported: "1.0.0"})
	if got.Status != StatusCurrent {
		t.Fatalf("want current for a newer build, got %q", got.Status)
	}
}

func TestOutdatedNamesTheNewVersion(t *testing.T) {
	got := Evaluate("1.1.0", Policy{Latest: "1.2.0", MinSupported: "1.0.0", MinRecommended: "1.1.0"})
	if got.Status != StatusOutdated {
		t.Fatalf("want outdated, got %q", got.Status)
	}
	if got.Latest != "1.2.0" {
		t.Fatalf("the message has to name what to update to, got %q", got.Latest)
	}
}

func TestDeprecatedWarnsButDoesNotBlock(t *testing.T) {
	got := Evaluate("1.0.5", Policy{Latest: "1.2.0", MinSupported: "1.0.0", MinRecommended: "1.1.0"})
	if got.Status != StatusDeprecated {
		t.Fatalf("want deprecated, got %q", got.Status)
	}
	if got.Message == "" {
		t.Fatal("a deprecation the user cannot read is not a warning")
	}
}

func TestUnsupportedBelowTheFloor(t *testing.T) {
	got := Evaluate("0.9.0", Policy{Latest: "1.2.0", MinSupported: "1.0.0", MinRecommended: "1.1.0"})
	if got.Status != StatusUnsupported {
		t.Fatalf("want unsupported, got %q", got.Status)
	}
	if got.Message == "" {
		t.Fatal("refusing to start must say why")
	}
}

// The boundary is inclusive: the minimum supported version is supported. Off by
// one here locks out exactly the people who did update, to the version they
// were told to.
func TestMinimumSupportedVersionIsItselfSupported(t *testing.T) {
	got := Evaluate("1.0.0", Policy{Latest: "1.2.0", MinSupported: "1.0.0", MinRecommended: "1.0.0"})
	if got.Status == StatusUnsupported {
		t.Fatal("the minimum supported version must not be refused")
	}
}

/*
A pre-release suffix is the same version.

Every developer build carries one, and treating "0.1.0-dev" as older than
"0.1.0" would refuse the app to the people building it.
*/
func TestPreReleaseComparesEqualToItsRelease(t *testing.T) {
	got := Evaluate("1.0.0-dev", Policy{Latest: "1.2.0", MinSupported: "1.0.0"})
	if got.Status == StatusUnsupported {
		t.Fatal("a -dev build of the minimum version must not be refused")
	}
}

/*
An unreadable version is not an old one.

This is the failure that would be worst to get wrong: refusing to open because
a version string had an unexpected shape takes the app away over a formatting
difference. Fail open, and let the other three states do the work.
*/
func TestUnreadableVersionIsNotRefused(t *testing.T) {
	for _, value := range []string{"", "unknown", "v1.2", "1.2.3.4", "abc.def"} {
		got := Evaluate(value, Policy{Latest: "1.2.0", MinSupported: "1.0.0"})
		if got.Status != StatusCurrent {
			t.Fatalf("version %q should be treated as current, got %q", value, got.Status)
		}
	}
}

/*
A server with no policy refuses nobody.

The zero Policy is what a Manager has before anyone configures one, and it must
not mean "every client is too old".
*/
func TestEmptyPolicyRefusesNobody(t *testing.T) {
	got := Evaluate("0.0.1", Policy{})
	if got.Status != StatusCurrent {
		t.Fatalf("an unconfigured policy must not gate anything, got %q", got.Status)
	}
}

func TestMinorAndPatchAreComparedNumerically(t *testing.T) {
	// String comparison would put "1.10.0" below "1.9.0", which is the classic
	// way a version check starts refusing the newest builds.
	got := Evaluate("1.10.0", Policy{Latest: "1.9.0", MinSupported: "1.9.0"})
	if got.Status == StatusUnsupported {
		t.Fatal("1.10.0 is newer than 1.9.0 and must not be refused")
	}
}

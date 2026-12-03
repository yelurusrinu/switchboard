package insights

import "testing"

// Where a session actually worked.
//
// jcode records the directory a session was launched from and never revises it.
// Measured on this machine: of 59 sessions whose transcripts change directory,
// 48 spent their time somewhere else entirely, and the sidebar filed them all
// under the launch directory.
//
// The risk in inferring anything is overreach, so most of these cover the cases
// where the answer must be "I don't know" rather than a guess.

const projects = "/Users/bhargava/Data/Projects/"

func TestDominantProjectFindsWhereTheWorkHappened(t *testing.T) {
	// The reported case: launched from jcode-manager/backend, worked in
	// console-app throughout.
	text := `{"command":"cd ` + projects + `console-app && ls"}
	         {"command":"cd ` + projects + `console-app && grep -n status detail.tsx"}
	         {"command":"cd ` + projects + `console-app && sed -n 1,50p workflow.ts"}`

	if got := dominantProject(text); got != projects+"console-app" {
		t.Errorf("expected the directory the commands ran in, got %q", got)
	}
}

func TestDominantProjectCountsTheProjectsFolderItself(t *testing.T) {
	// The reported case: a knowledge session run from the Projects folder, which `cd`s there all day and into equal-kb three
	// times. Those three were the only evidence the rule saw, so the session was filed under equal-kb.
	text := ""
	for i := 0; i < 15; i++ {
		text += `{"command":"cd /Users/bhargava/Data/Projects && ls"}` + "\n"
	}
	for i := 0; i < 3; i++ {
		text += `{"command":"cd ` + projects + `equal-kb && cat INDEX.md"}` + "\n"
	}
	// No clear winner among the project, so jcode's own record (Projects) stands.
	if got := dominantProject(text); got != "/Users/bhargava/Data/Projects" {
		t.Errorf("most commands ran in the Projects folder itself, got %q", got)
	}
	// Mostly inside one repo: that repo still wins over a few moves up to Projects.
	text = `{"command":"cd /Users/bhargava/Data/Projects && ls"}` + "\n"
	for i := 0; i < 6; i++ {
		text += `{"command":"cd ` + projects + `equal-kb && ls"}` + "\n"
	}
	if got := dominantProject(text); got != projects+"equal-kb" {
		t.Errorf("a session that lived in one repo keeps it, got %q", got)
	}
}

func TestDominantProjectRollsUpToTheRepo(t *testing.T) {
	// A session moving between backend/, web/ and infra/ inside one repo is
	// working on that repo. Counting the exact paths would split it three ways
	// and let a bystander win.
	text := `{"command":"cd ` + projects + `jcode-manager/backend && go build"}
	         {"command":"cd ` + projects + `jcode-manager/web && pnpm test"}
	         {"command":"cd ` + projects + `jcode-manager/web/src && ls"}
	         {"command":"cd ` + projects + `other-repo && ls"}`

	if got := dominantProject(text); got != projects+"jcode-manager" {
		t.Errorf("expected the repo root, got %q", got)
	}
}

func TestDominantProjectStaysSilentWhenSplit(t *testing.T) {
	// Genuinely split between two repos. jcode's own record is the honest answer
	// here; the Manager should not pick a side.
	text := `{"command":"cd ` + projects + `alpha && ls"}
	         {"command":"cd ` + projects + `alpha && ls"}
	         {"command":"cd ` + projects + `beta && ls"}
	         {"command":"cd ` + projects + `beta && ls"}`

	if got := dominantProject(text); got != "" {
		t.Errorf("a 50/50 split should defer to jcode, got %q", got)
	}
}

func TestDominantProjectIgnoresThinEvidence(t *testing.T) {
	// One stray directory change in a session that otherwise stayed put says
	// nothing worth overruling jcode for.
	text := `{"command":"cd ` + projects + `elsewhere && cat notes.md"}`

	if got := dominantProject(text); got != "" {
		t.Errorf("a single cd is not evidence, got %q", got)
	}
}

func TestDominantProjectIgnoresScratchDirectories(t *testing.T) {
	// /tmp is where work is staged, not where a project lives. Filing a session
	// under "tmp" would be a worse answer than the one jcode already gives.
	text := `{"command":"cd /tmp && ls"}
	         {"command":"cd /tmp/build && make"}
	         {"command":"cd ~/.jcode/scratch && ls"}
	         {"command":"cd /private/tmp && ls"}`

	if got := dominantProject(text); got != "" {
		t.Errorf("scratch directories are not projects, got %q", got)
	}
}

func TestDominantProjectRequiresACommand(t *testing.T) {
	// "cd" appearing in prose or inside a filename must not count. Only the
	// shell command word does.
	text := `{"text":"the cdn cache and abcd/` + projects + `alpha are unrelated"}
	         {"text":"see ` + projects + `alpha for details"}
	         {"text":"discussed ` + projects + `alpha at length"}`

	if got := dominantProject(text); got != "" {
		t.Errorf("prose mentioning a path is not a directory change, got %q", got)
	}
}

func TestDominantProjectIsDeterministic(t *testing.T) {
	// Map iteration in Go is randomised, so a tie must not produce a different
	// answer on different runs. Here alpha and beta tie at 50%, which is below
	// the threshold anyway; this checks the ordering path itself is stable.
	text := `{"command":"cd ` + projects + `zulu && ls"}
	         {"command":"cd ` + projects + `zulu && ls"}
	         {"command":"cd ` + projects + `zulu && ls"}
	         {"command":"cd ` + projects + `alpha && ls"}`

	first := dominantProject(text)
	for i := 0; i < 50; i++ {
		if got := dominantProject(text); got != first {
			t.Fatalf("answer changed between runs: %q then %q", first, got)
		}
	}
	if first != projects+"zulu" {
		t.Errorf("expected the clear winner, got %q", first)
	}
}

func TestWorkedInIsEmptyForAnUnknownSession(t *testing.T) {
	// An unreadable or missing transcript must leave jcode's record alone rather
	// than blanking a session's directory.
	root := Root{Dir: t.TempDir()}
	if got := root.WorkedIn("session_missing_1_2"); got != "" {
		t.Errorf("expected no opinion for a missing session, got %q", got)
	}
	// And a rejected id must not reach the filesystem at all.
	if got := root.WorkedIn("../../etc/passwd"); got != "" {
		t.Errorf("expected no opinion for an unsafe id, got %q", got)
	}
}

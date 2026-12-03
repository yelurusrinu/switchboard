package insights

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

/*
 * Reading git.
 *
 * These run real git against real repositories rather than feeding fixtures to
 * the parser. The parser is the easy half; what breaks in practice is git's
 * output shape — paths with spaces, renames separated by a tab, a detached
 * HEAD — and a fixture is only ever my belief about that shape. Every case
 * below was first observed by running the command.
 */

func gitAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
}

// run fails the test rather than returning an error: a broken fixture is not
// a result worth interpreting.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func newRepo(t *testing.T) string {
	t.Helper()
	gitAvailable(t)
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "kept.txt", "unchanged\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-qm", "first")
	return dir
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func statusOf(t *testing.T, dir string) *GitStatus {
	t.Helper()
	status, err := GitStatusFor(context.Background(), dir)
	if err != nil {
		t.Fatalf("GitStatusFor: %v", err)
	}
	return status
}

func fileNamed(status *GitStatus, path string) *GitFileChange {
	for i := range status.Files {
		if status.Files[i].Path == path {
			return &status.Files[i]
		}
	}
	return nil
}

/*
 * A directory that is not a repository is a normal answer.
 *
 * Sessions run in /tmp, in a downloads folder, anywhere. Reporting "no
 * repository" is correct; an error would make the panel shout about something
 * that is not wrong.
 */
func TestGitStatusOnSomethingThatIsNotARepository(t *testing.T) {
	gitAvailable(t)
	status := statusOf(t, t.TempDir())

	if status.Repository {
		t.Fatal("an empty directory was reported as a repository")
	}
	if status.Files == nil {
		t.Fatal("files must be an empty list, never null: the UI maps over it")
	}
}

func TestGitStatusOnADirectoryThatDoesNotExist(t *testing.T) {
	gitAvailable(t)
	status := statusOf(t, filepath.Join(t.TempDir(), "nope"))
	if status.Repository {
		t.Fatal("a missing directory was reported as a repository")
	}
}

func TestGitStatusReportsTheBranch(t *testing.T) {
	dir := newRepo(t)
	status := statusOf(t, dir)

	if !status.Repository {
		t.Fatal("a real repository was not recognised")
	}
	if status.Branch != "main" {
		t.Fatalf("branch = %q, want main", status.Branch)
	}
	if status.Detached {
		t.Fatal("a checked-out branch was reported as detached")
	}
	if len(status.Files) != 0 {
		t.Fatalf("a clean repository reported %d changes", len(status.Files))
	}
}

/*
 * Staged and unstaged are separate answers.
 *
 * They decide different things: what an agent prepared to commit, and what it
 * left lying about. Collapsing them into "modified" loses the distinction that
 * says whether a session finished tidily.
 */
func TestGitStatusSeparatesStagedFromUnstaged(t *testing.T) {
	dir := newRepo(t)

	write(t, dir, "staged.txt", "new\n")
	run(t, dir, "add", "staged.txt")
	write(t, dir, "kept.txt", "edited\n")

	status := statusOf(t, dir)

	staged := fileNamed(status, "staged.txt")
	if staged == nil || staged.Staged != "A" || staged.Unstaged != "" {
		t.Fatalf("staged.txt = %+v, want staged A and nothing unstaged", staged)
	}

	unstaged := fileNamed(status, "kept.txt")
	if unstaged == nil || unstaged.Unstaged != "M" || unstaged.Staged != "" {
		t.Fatalf("kept.txt = %+v, want unstaged M and nothing staged", unstaged)
	}
}

func TestGitStatusFindsUntrackedFiles(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "fresh.txt", "hello\n")

	found := fileNamed(statusOf(t, dir), "fresh.txt")
	if found == nil || !found.Untracked {
		t.Fatalf("fresh.txt = %+v, want it marked untracked", found)
	}
}

/*
 * A path with a space in it.
 *
 * This is why the parser reads porcelain v2 rather than v1: v1's fields are
 * positional and a space in a path shifts them, so a file called "my notes.md"
 * either vanishes or arrives truncated.
 */
func TestGitStatusHandlesPathsWithSpaces(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "my notes.md", "written\n")
	run(t, dir, "add", "my notes.md")

	if found := fileNamed(statusOf(t, dir), "my notes.md"); found == nil {
		t.Fatalf("a path with a space was lost: %+v", statusOf(t, dir).Files)
	}
}

/*
 * A rename, whose two paths are separated by a TAB rather than a space.
 *
 * Observed by running the command: "2 R. ... R100 renamed.txt\ta.txt". Reading
 * that as space-separated would put half the old path in the new one.
 */
func TestGitStatusReportsWhereARenamedFileCameFrom(t *testing.T) {
	dir := newRepo(t)
	run(t, dir, "mv", "kept.txt", "moved.txt")

	found := fileNamed(statusOf(t, dir), "moved.txt")
	if found == nil {
		t.Fatalf("the renamed file was not found: %+v", statusOf(t, dir).Files)
	}
	if found.RenamedFrom != "kept.txt" {
		t.Fatalf("renamedFrom = %q, want kept.txt", found.RenamedFrom)
	}
}

// A rename of a file whose name contains a space: both hazards at once.
func TestGitStatusHandlesARenamedPathWithSpaces(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "old name.txt", "content\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-qm", "second")
	run(t, dir, "mv", "old name.txt", "new name.txt")

	found := fileNamed(statusOf(t, dir), "new name.txt")
	if found == nil || found.RenamedFrom != "old name.txt" {
		t.Fatalf("renamed path with spaces = %+v", found)
	}
}

/*
 * A detached HEAD says so, rather than reporting a blank branch.
 *
 * git answers "(detached)" where a branch name would be, and a UI showing an
 * empty string there looks broken rather than informative.
 */
func TestGitStatusSaysWhenHeadIsDetached(t *testing.T) {
	dir := newRepo(t)
	run(t, dir, "checkout", "-q", "--detach", "HEAD")

	status := statusOf(t, dir)
	if !status.Detached {
		t.Fatal("a detached HEAD was not reported as detached")
	}
	if status.Branch != "" {
		t.Fatalf("branch = %q, want it empty while detached", status.Branch)
	}
}

/*
 * Ahead and behind, and whether an upstream exists at all.
 *
 * Zero ahead and zero behind is ambiguous on its own: it means both "in step
 * with the upstream" and "there is no upstream", which are different things to
 * report.
 */
func TestGitStatusReportsUpstreamDistance(t *testing.T) {
	origin := newRepo(t)
	clone := t.TempDir()
	run(t, filepath.Dir(clone), "clone", "-q", origin, filepath.Base(clone))

	status := statusOf(t, clone)
	if !status.HasUpstream {
		t.Fatal("a clone reported no upstream")
	}
	if status.Ahead != 0 || status.Behind != 0 {
		t.Fatalf("a fresh clone is %d ahead, %d behind", status.Ahead, status.Behind)
	}

	write(t, clone, "local.txt", "mine\n")
	run(t, clone, "add", ".")
	run(t, clone, "commit", "-qm", "local work")

	after := statusOf(t, clone)
	if after.Ahead != 1 {
		t.Fatalf("ahead = %d, want 1 after one local commit", after.Ahead)
	}

	// And a repository with no remote says so, rather than implying it is in
	// step with something.
	if plain := statusOf(t, origin); plain.HasUpstream {
		t.Fatal("a repository with no remote claimed an upstream")
	}
}

/*
 * A huge working tree is summarised rather than sent whole.
 *
 * A repository mid-rebase, or one with a generated tree, can report thousands
 * of paths. The panel does not need them all to say "a lot", and the response
 * should not be the largest thing the Manager sends.
 */
func TestGitStatusCapsTheListButCountsEverything(t *testing.T) {
	dir := newRepo(t)
	for i := 0; i < gitFileLimit+25; i++ {
		write(t, dir, "gen/f"+strconv.Itoa(i)+".txt", "x\n")
	}

	status := statusOf(t, dir)
	if len(status.Files) != gitFileLimit {
		t.Fatalf("returned %d files, want the cap of %d", len(status.Files), gitFileLimit)
	}
	if status.Total < gitFileLimit+25 {
		t.Fatalf("total = %d, want the real count, not the capped one", status.Total)
	}
}

func TestGitDiffShowsWhatChanged(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "kept.txt", "edited\n")

	diff, err := GitDiffFor(context.Background(), dir, "kept.txt", false)
	if err != nil {
		t.Fatalf("GitDiffFor: %v", err)
	}
	if !strings.Contains(diff, "-unchanged") || !strings.Contains(diff, "+edited") {
		t.Fatalf("diff does not show the change:\n%s", diff)
	}
}

// Staged and unstaged diffs are different diffs, and asking for one must not
// return the other.
func TestGitDiffCanAskForTheStagedVersion(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "kept.txt", "staged change\n")
	run(t, dir, "add", "kept.txt")
	write(t, dir, "kept.txt", "and then more\n")

	staged, err := GitDiffFor(context.Background(), dir, "kept.txt", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(staged, "+staged change") {
		t.Fatalf("staged diff missing the staged content:\n%s", staged)
	}

	unstaged, err := GitDiffFor(context.Background(), dir, "kept.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unstaged, "+and then more") {
		t.Fatalf("unstaged diff missing the later edit:\n%s", unstaged)
	}
}

/*
 * A path from a client must not be able to leave the session's directory.
 *
 * `--` stops a path being read as a flag and does nothing about this: a
 * traversal is a perfectly well-formed path to a file the session has no
 * business showing.
 */
func TestGitDiffRefusesToLeaveTheSessionDirectory(t *testing.T) {
	dir := newRepo(t)

	for _, path := range []string{
		"../outside.txt",
		"../../etc/passwd",
		"sub/../../escape.txt",
		"/etc/passwd",
	} {
		if _, err := GitDiffFor(context.Background(), dir, path, false); err != ErrPathOutsideSession {
			t.Fatalf("GitDiffFor(%q) = %v, want ErrPathOutsideSession", path, err)
		}
	}

	// And a path that merely looks alarming but stays inside is allowed.
	write(t, dir, "sub/inner.txt", "fine\n")
	run(t, dir, "add", ".")
	if _, err := GitDiffFor(context.Background(), dir, "sub/../sub/inner.txt", false); err == ErrPathOutsideSession {
		t.Fatal("a contained path was refused")
	}
}

// git missing, or a directory git refuses, is "no data" rather than a failure
// the caller has to handle.
func TestGitStatusSurvivesAFileWhereADirectoryWasExpected(t *testing.T) {
	gitAvailable(t)
	dir := t.TempDir()
	write(t, dir, "a-file", "not a directory\n")

	status := statusOf(t, filepath.Join(dir, "a-file"))
	if status.Repository {
		t.Fatal("a file was reported as a repository")
	}
}

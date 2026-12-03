package insights

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

/*
 * What git says about a session's working directory.
 *
 * The Manager shows what an agent did; this says what it changed. Those are
 * not the same question, and the second one is the one you ask before trusting
 * the first: a session that reports success while leaving forty modified files
 * is a different situation from one that touched three.
 *
 * Read-only, and shelled out rather than linked. The protocol carries no git
 * data, so it has to come from somewhere, and the alternative is a Go git
 * implementation that would have to agree with the user's actual git about
 * ignore rules, submodules, worktrees and config. Running the git that is
 * already there cannot disagree with itself.
 *
 * Nothing here writes. There is no stage, no commit, no checkout, because a
 * management pane that can silently alter a repository is a much larger
 * promise than one that reports on it, and undoing a wrong click is not
 * something this could offer.
 */

// ErrNotARepository means the directory is not inside a git work tree.
var ErrNotARepository = errors.New("not a git repository")

/*
 * ErrPathOutsideSession means the requested path leaves the working directory.
 *
 * Its own error rather than a generic failure, because the two mean different
 * things to a caller: one is "there is nothing here", the other is "you asked
 * for something you are not allowed to have", and only the second is worth
 * logging.
 */
var ErrPathOutsideSession = errors.New("path is outside the session directory")

// GitFileChange is one path git considers changed.
type GitFileChange struct {
	Path string `json:"path"`
	/*
	 * Staged and unstaged are reported separately because they answer
	 * different questions: what an agent has prepared to commit, and what it
	 * has merely left lying about. Collapsing them into one "modified" hides
	 * the distinction that decides whether a session finished tidily.
	 */
	Staged   string `json:"staged,omitempty"`
	Unstaged string `json:"unstaged,omitempty"`
	/** Set only for a rename, naming where the file came from. */
	RenamedFrom string `json:"renamedFrom,omitempty"`
	/** True for a path git is not tracking at all. */
	Untracked bool `json:"untracked"`
}

// GitStatus is the state of one working directory.
type GitStatus struct {
	// Repository is false when the directory is not in a work tree, which is a
	// normal answer rather than a failure: plenty of sessions run in /tmp.
	Repository bool   `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	/** Set when HEAD is not on a branch, so the UI can say so rather than blank. */
	Detached bool `json:"detached"`
	/** Commits ahead of and behind the upstream, when there is one. */
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	/** Whether an upstream exists at all; zero ahead/behind is ambiguous. */
	HasUpstream bool            `json:"hasUpstream"`
	Files       []GitFileChange `json:"files"`
	/**
	 * Total changed paths, which can exceed len(Files) when the list is
	 * capped. A repository mid-rebase or with a large generated tree can
	 * report thousands, and a panel does not need them all to say "a lot".
	 */
	Total int `json:"total"`
}

/*
 * The cap on returned paths.
 *
 * Enough to read, and small enough that a repository with a huge working tree
 * cannot make the response the largest thing the Manager sends. `Total` still
 * reports the real figure.
 */
const gitFileLimit = 200

/*
 * GitStatusFor reports what git says about a directory.
 *
 * A directory that is not a repository is not an error. Sessions run in /tmp,
 * in a downloads folder, anywhere; answering "no repository here" is the
 * correct result and the caller renders nothing rather than an alarm.
 */
func GitStatusFor(ctx context.Context, dir string) (*GitStatus, error) {
	out := &GitStatus{Files: []GitFileChange{}}
	if strings.TrimSpace(dir) == "" {
		return out, nil
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return out, nil
	}

	/*
	 * `-C dir` rather than setting the process working directory.
	 *
	 * The Manager serves many sessions from one process, so changing its own
	 * cwd would be a race between requests. git's own flag has no such
	 * problem.
	 *
	 * Also deliberately not `--no-optional-locks`-free: reading status can
	 * take the index lock and a concurrent agent commit would then fail.
	 * Reporting must never interfere with the work being reported on.
	 */
	/*
	 * `--untracked-files=all`, not the default `normal`.
	 *
	 * `normal` collapses an untracked directory to a single entry ending in a
	 * slash: a session that created forty files under `output/` reports one
	 * path, which reads as "one new thing" when it is forty. The count is the
	 * number this pane exists to show.
	 */
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "--no-optional-locks",
		"status", "--porcelain=v2", "--branch", "--untracked-files=all")
	// A repository whose hooks or config would prompt must not hang a request.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")

	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			// 128 is git's "not a repository", among other things. Either way
			// there is nothing to report and nothing is wrong with the Manager.
			return out, nil
		}
		// git missing from PATH is the same shape of answer: no git data.
		return out, nil
	}

	out.Repository = true
	parseGitStatus(string(data), out)
	return out, nil
}

/*
 * parseGitStatus reads porcelain v2.
 *
 * v2 rather than v1 because v1 cannot be parsed unambiguously: it separates a
 * rename's two paths with " -> " and does not quote paths that contain it,
 * and its status letters are positional in a way that breaks on paths with
 * leading spaces. v2 is line-oriented with a fixed field count.
 */
func parseGitStatus(data string, out *GitStatus) {
	scanner := bufio.NewScanner(strings.NewReader(data))
	// Paths can be long, and the default 64KB token limit would silently drop
	// a line rather than fail loudly.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		switch line[0] {
		case '#':
			parseGitHeader(line, out)
		case '1', '2':
			out.Total++
			if len(out.Files) < gitFileLimit {
				if change, ok := parseGitEntry(line); ok {
					out.Files = append(out.Files, change)
				}
			}
		case '?':
			out.Total++
			if len(out.Files) < gitFileLimit {
				out.Files = append(out.Files, GitFileChange{
					Path:      strings.TrimPrefix(line, "? "),
					Untracked: true,
				})
			}
		case 'u':
			// Unmerged: a conflict, which matters more than an edit.
			out.Total++
			if len(out.Files) < gitFileLimit {
				fields := strings.SplitN(line, " ", 11)
				if len(fields) == 11 {
					out.Files = append(out.Files, GitFileChange{
						Path:     fields[10],
						Staged:   "U",
						Unstaged: "U",
					})
				}
			}
		}
	}
}

func parseGitHeader(line string, out *GitStatus) {
	switch {
	case strings.HasPrefix(line, "# branch.head "):
		head := strings.TrimPrefix(line, "# branch.head ")
		if head == "(detached)" {
			out.Detached = true
			return
		}
		out.Branch = head
	case strings.HasPrefix(line, "# branch.upstream "):
		out.HasUpstream = true
	case strings.HasPrefix(line, "# branch.ab "):
		// "+2 -3": ahead of and behind the upstream.
		for _, part := range strings.Fields(strings.TrimPrefix(line, "# branch.ab ")) {
			value, err := strconv.Atoi(part[1:])
			if err != nil {
				continue
			}
			if part[0] == '+' {
				out.Ahead = value
			} else if part[0] == '-' {
				out.Behind = value
			}
		}
	}
}

/*
 * parseGitEntry reads a changed-file line.
 *
 * "1" is an ordinary change and "2" a rename or copy, which carries one extra
 * field and puts the original path after a TAB — not a space, which is what
 * makes a path containing spaces survive.
 */
func parseGitEntry(line string) (GitFileChange, bool) {
	renamed := line[0] == '2'

	// The path is the last field, and everything before it is fixed-width.
	// 1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>
	// 2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <score> <path><TAB><origPath>
	fieldCount := 8
	if renamed {
		fieldCount = 9
	}
	parts := strings.SplitN(line, " ", fieldCount+1)
	if len(parts) < fieldCount+1 {
		return GitFileChange{}, false
	}

	xy := parts[1]
	if len(xy) < 2 {
		return GitFileChange{}, false
	}

	change := GitFileChange{}
	// "." means no change on that side; reported as empty rather than a dot,
	// so a caller can test for presence instead of knowing git's notation.
	if xy[0] != '.' {
		change.Staged = string(xy[0])
	}
	if xy[1] != '.' {
		change.Unstaged = string(xy[1])
	}

	path := parts[fieldCount]
	if renamed {
		// TAB, because a path may contain spaces but not a tab.
		if tab := strings.IndexByte(path, '\t'); tab >= 0 {
			change.RenamedFrom = path[tab+1:]
			path = path[:tab]
		}
	}
	change.Path = path
	return change, true
}

/*
 * GitDiffFor returns the diff for one path in a session's directory.
 *
 * Separate from status because a status is small and a diff is not: fetching
 * every diff to render a list would send megabytes to describe a panel nobody
 * has opened yet.
 */
func GitDiffFor(ctx context.Context, dir, path string, staged bool) (string, error) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(path) == "" {
		return "", ErrNotARepository
	}
	/*
	 * The path comes from a client, so it is checked before it reaches git.
	 *
	 * `--` stops a path being read as a flag, but it does nothing about a path
	 * that points somewhere else entirely: `../../.ssh/id_rsa` is a perfectly
	 * valid path to a file this session has no business showing.
	 */
	if !gitPathIsInside(dir, path) {
		return "", ErrPathOutsideSession
	}

	/*
	 * The path is passed after `--`, so a name that looks like a flag is
	 * treated as a path. Without it a file called `--output=x` would be read
	 * as an argument to git.
	 */
	args := []string{"-C", dir, "--no-optional-locks", "diff", "--no-color"}
	if staged {
		args = append(args, "--staged")
	}
	args = append(args, "--", path)

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")

	data, err := cmd.Output()
	if err != nil {
		return "", ErrNotARepository
	}
	return string(data), nil
}

/*
 * gitPathIsInside guards against a path escaping the session's directory.
 *
 * The path comes from a client, and `../../etc/passwd` is a request the server
 * has to refuse rather than pass to git. Cleaned first, because "a/../../b"
 * only looks contained.
 */
func gitPathIsInside(dir, path string) bool {
	if filepath.IsAbs(path) {
		return false
	}
	clean := filepath.Clean(filepath.Join(dir, path))
	base := filepath.Clean(dir)
	return clean == base || strings.HasPrefix(clean, base+string(filepath.Separator))
}

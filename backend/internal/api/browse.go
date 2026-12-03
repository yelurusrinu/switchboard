package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * Browsing for a folder, and cloning a repository into one.
 *
 * Starting a session needed a path typed from memory, which works if you
 * already know the machine and not otherwise. On a shared server nobody knows
 * it: the directories are on someone else's box.
 *
 * Both endpoints are rooted at the caller's own workspace, and that is the
 * whole of their security. The Manager runs as a unix user with access to that
 * user's entire home directory, so an unrooted browse endpoint is a file
 * explorer for anything that user can read — including ~/.jcode/auth.json,
 * ~/.ssh, and the Manager's own database. It was rooted at that home directory
 * until someone asked why every account could see all of it. See workspace.go.
 */

type browseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Dir is false for a file (listed only with ?files=1, for the in-app
	// file selector).
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size,omitempty"`
	Modified time.Time `json:"modified,omitempty"`
	// IsRepo marks a directory that is itself a git working tree, which is
	// almost always what someone is looking for.
	IsRepo bool `json:"isRepo"`
}

/**
 * handleBrowse lists the directories under a path.
 *
 * Directories only. A file cannot be a working directory, and listing every
 * file in a home directory would be both noise and a disclosure of what is
 * there.
 */
func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	requested := r.URL.Query().Get("path")
	// The in-app file selector asks for files too. Dot entries stay hidden
	// either way: ~/.jcode and ~/.ssh are exactly what must not be browsable.
	withFiles := r.URL.Query().Get("files") == "1"

	if strings.TrimSpace(requested) == "" {
		if root, err := workspaceFor(userFrom(r.Context())); err == nil {
			requested = startingFolder(userFrom(r.Context()), root)
		}
	}
	dir, err := resolveWithinWorkspace(userFrom(r.Context()), requested)
	if err != nil {
		// One answer for "outside the root" and "does not exist", so the
		// endpoint cannot be used to discover what exists elsewhere.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", nil)
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError,
			"That folder could not be read.", err)
		return
	}

	items := make([]browseEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		// Dot entries are configuration and caches, not work. ~/.jcode and
		// ~/.ssh are both here, which is reason enough on its own.
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			// A symlink to a folder browses like a folder.
			if st, err := os.Stat(full); err == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			if !withFiles || !entry.Type().IsRegular() {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			items = append(items, browseEntry{Name: name, Path: full, Size: info.Size(), Modified: info.ModTime().UTC()})
			continue
		}
		e := browseEntry{Name: name, Path: full, Dir: true, IsRepo: isGitRepo(full)}
		if withFiles {
			if info, err := entry.Info(); err == nil {
				e.Modified = info.ModTime().UTC()
			}
		}
		items = append(items, e)
	}
	// Folders first, then files, each by name.
	sort.Slice(items, func(i, j int) bool {
		if items[i].Dir != items[j].Dir {
			return items[i].Dir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})

	root, err := workspaceFor(userFrom(r.Context()))
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, sessions.CodeFilesystemError,
			"Your workspace is not available.", err)
		return
	}
	parent := ""
	if dir != root {
		if candidate := filepath.Dir(dir); candidate != dir {
			// Only offered while it stays inside the workspace, so "up" cannot
			// walk out of the tree one level at a time.
			if _, err := resolveWithinWorkspace(userFrom(r.Context()), candidate); err == nil {
				parent = candidate
			}
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"path":   dir,
		"parent": parent,
		"root":   root,
		"items":  items,
	})
}

func isGitRepo(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

/**
 * handleClone clones a repository into the caller's workspace.
 *
 * The alternative to browsing: on a fresh server there may be nothing to pick
 * yet, and the first thing anyone wants is their repository on the box.
 *
 * Deliberately narrow. The URL is passed to git as a single argument with no
 * shell involved, the destination is always inside the root, and the work is
 * bounded by a timeout. Credentials are the machine's — whatever ssh keys or
 * git config the service user already has — because a clone endpoint that
 * accepted a token would be an endpoint that logs one.
 */
func (s *Server) handleClone(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
		// Directory name to clone into. Optional; git's own default is used
		// when it is empty.
		Name string `json:"name"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	url := strings.TrimSpace(body.URL)
	if url == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A repository URL is required.", nil)
		return
	}
	/**
	 * Reject anything that is not plainly a remote URL.
	 *
	 * `git clone` accepts local paths and `ext::` transports that run
	 * arbitrary commands, so an unchecked URL is remote code execution with
	 * extra steps. Only https and ssh remotes are allowed, and a leading dash
	 * is refused so a URL cannot be read as a flag.
	 */
	if strings.HasPrefix(url, "-") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That does not look like a repository URL.", nil)
		return
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "git@") &&
		!strings.HasPrefix(url, "ssh://") {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"Only https:// and ssh remotes can be cloned.", nil)
		return
	}

	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = repoNameFromURL(url)
	}
	// A name is a single path component, never a path: "../x" would otherwise
	// place the clone outside the root.
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder name cannot be used.", nil)
		return
	}

	destination, err := resolveWithinWorkspace(userFrom(r.Context()), name)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", nil)
		return
	}
	if _, err := os.Stat(destination); err == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			"A folder with that name already exists.", nil)
		return
	}

	/**
	 * Bounded, and never interactive.
	 *
	 * GIT_TERMINAL_PROMPT=0 matters more than the timeout: without it a private
	 * repository the machine cannot read makes git block on a username prompt
	 * that nobody will ever answer, and the request hangs until the client
	 * gives up.
	 */
	ctx, cancel := contextWithTimeout(r.Context(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "clone", "--", url, destination)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		s.Log.Warn("clone failed", "url", url, "error", err, "output", string(output))
		// git's own message, trimmed: it says "repository not found" or
		// "permission denied", which is what the person needs to know.
		s.fail(w, r, http.StatusBadRequest, sessions.CodeOperationRejected,
			cloneFailureMessage(string(output)), nil)
		return
	}

	s.Log.Info("cloned a repository", "url", url, "path", destination)
	s.writeJSON(w, http.StatusCreated, map[string]any{
		"path": destination,
		"name": name,
	})
}

// repoNameFromURL derives a directory name the way git does.
func repoNameFromURL(url string) string {
	trimmed := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if idx := strings.LastIndexAny(trimmed, "/:"); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	return strings.TrimSpace(trimmed)
}

/**
 * cloneFailureMessage picks the useful line out of git's output.
 *
 * git writes progress to stderr, so the last non-empty line is usually the
 * error while the rest is noise. Returning the whole thing would put a wall of
 * progress counters in a toast.
 */
func cloneFailureMessage(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return strings.TrimPrefix(line, "fatal: ")
		}
	}
	return "The repository could not be cloned."
}

/**
 * handleMakeFolder creates a directory inside the caller's workspace.
 *
 * The picker could browse and clone, which covers "work on something that
 * exists" and "work on something from a remote". It had no answer for
 * "somewhere new to put things", and on a fresh account the workspace is empty,
 * so the only way to start was to clone something.
 *
 * The name is a single path component, never a path. `../escape` would place
 * the directory outside the workspace, and `a/b` would quietly create a tree
 * where the person asked for a folder. Both are refused rather than
 * interpreted, because a control that silently does something adjacent to what
 * was asked is worse than one that says no.
 */
func (s *Server) handleMakeFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Where to create it. Empty means the workspace root.
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if !s.decode(w, r, &body) {
		return
	}

	user := userFrom(r.Context())
	name := strings.TrimSpace(body.Name)
	if name == "" {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "A folder name is required.", nil)
		return
	}
	if name != filepath.Base(name) || name == "." || name == ".." ||
		strings.ContainsRune(name, filepath.Separator) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"A folder name cannot contain a path.", nil)
		return
	}

	// No parent means the folder the picker is showing, which on the desktop is your home folder, not the root of the
	// machine (on Windows that root is C:\, so the new folder landed there).
	where := body.Parent
	if strings.TrimSpace(where) == "" {
		if root, rerr := workspaceFor(user); rerr == nil {
			where = startingFolder(user, root)
		}
	}
	parent, err := resolveWithinWorkspace(user, where)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", err)
		return
	}
	// Checked again on the joined path, not only on the name: the parent was
	// resolved through symlinks and the destination must still be inside.
	destination, err := resolveWithinWorkspace(user, filepath.Join(parent, name))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput,
			"That folder is not available.", err)
		return
	}

	if _, err := os.Stat(destination); err == nil {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected,
			"A folder with that name already exists.", nil)
		return
	}

	// 0755 rather than 0700: the sandbox and the workspace's own mode decide
	// who can reach this, and a directory the runtime cannot traverse would be
	// a folder that exists and cannot be used.
	if err := os.Mkdir(destination, 0o755); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError,
			"That folder could not be created.", err)
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"path": destination,
		"name": name,
	})
}

/**
 * handleBrowseFile returns a text file chosen in the in-app file selector (for
 * example a transcript to import). Bounded like browse: inside the caller's
 * workspace, no dot paths, regular files only, and at most 8 MB.
 */
func (s *Server) handleBrowseFile(w http.ResponseWriter, r *http.Request) {
	requested := r.URL.Query().Get("path")
	path, err := resolveWithinWorkspace(userFrom(r.Context()), requested)
	root, rootErr := workspaceFor(userFrom(r.Context()))
	if resolvedRoot, e := filepath.EvalSymlinks(root); e == nil {
		root = resolvedRoot
	}
	rel, relErr := filepath.Rel(root, path)
	if wholeMachine(root) {
		// Nothing to be relative to (on Windows Rel refuses a drive path against "\"): judge the path itself.
		rel, relErr = strings.TrimPrefix(path, filepath.VolumeName(path)), nil
	}
	// Hidden components below the workspace root are refused, as browse hides
	// them; the root's own location may contain dots (a temp dir, ~/.local).
	if err != nil || rootErr != nil || relErr != nil || hasDotSegment(rel) {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That file is not available.", nil)
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "That file is not available.", err)
		return
	}
	const limit = 8 << 20
	if info.Size() > limit {
		s.fail(w, r, http.StatusRequestEntityTooLarge, sessions.CodeInvalidInput, "That file is over 8 MB.", nil)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeFilesystemError, "That file could not be read.", err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"path": path, "name": filepath.Base(path), "size": info.Size(), "content": string(data)})
}

// hasDotSegment reports a path with any hidden component, however it was reached.
func hasDotSegment(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
	}
	return false
}

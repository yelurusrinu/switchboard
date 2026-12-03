// Project file discovery for the composer's `@` mentions.
//
// Typing `@` in the composer should offer the files of the session's project,
// the way a terminal agent does. jcode's protocol does not expose a file list,
// so the Manager walks the working directory itself. This is the same
// arrangement as skills and memory: local, read-only, best effort.
//
// The walk is deliberately bounded. A project can hold a build directory with
// a hundred thousand files, and a picker that has to read all of them before
// showing anything is a picker nobody waits for.

package insights

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ProjectFile is one file offered to an `@` mention.
type ProjectFile struct {
	// Path is relative to the session's working directory, which is what the
	// agent's own file tools expect and what a human recognises.
	Path string `json:"path"`
	// Name is the base name, so the picker can show it prominently.
	Name string `json:"name"`
	// Dir is the parent directory, relative and empty at the project root. Two
	// files with the same name are only tellable apart by this.
	Dir string `json:"dir,omitempty"`
}

// maxFileScan bounds the walk. Above this the answer is still useful, because
// the query is applied while walking and matches are ranked afterwards.
const maxFileScan = 20000

// skippedDirs never contain files a person means to mention. Walking them is
// the difference between a picker that answers instantly and one that reads a
// dependency tree first.
var skippedDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"vendor":       true,
	".next":        true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	".idea":        true,
	".turbo":       true,
	".cache":       true,
	"coverage":     true,
	".pnpm-store":  true,
	".gradle":      true,
	"Pods":         true,
	".terraform":   true,
}

/**
 * Files lists project files for an `@` mention, ranked against query.
 *
 * workingDir must be a real directory; anything else yields no files rather
 * than an error, because an unopened session still has a usable composer.
 *
 * The query is matched against the whole relative path, so `api/ins` finds
 * `backend/internal/api/insights.go`. Ranking prefers a base-name prefix, then
 * a base-name match, then anywhere in the path, which is the order that makes
 * typing a file name feel direct.
 */
func (r Root) Files(workingDir, query string, limit int) []ProjectFile {
	if workingDir == "" {
		return []ProjectFile{}
	}
	info, err := os.Stat(workingDir)
	if err != nil || !info.IsDir() {
		return []ProjectFile{}
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	needle := strings.ToLower(strings.TrimSpace(query))

	var prefix, named, anywhere []ProjectFile
	scanned := 0

	_ = filepath.WalkDir(workingDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// An unreadable directory is skipped, never fatal: a picker must not
			// fail because one folder has awkward permissions.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != workingDir && (skippedDirs[name] || strings.HasPrefix(name, ".")) {
				return fs.SkipDir
			}
			return nil
		}
		// Symlinks are reported as irregular entries by WalkDir and are skipped:
		// following them can leave the project or loop.
		if !d.Type().IsRegular() {
			return nil
		}
		scanned++
		if scanned > maxFileScan {
			return fs.SkipAll
		}

		rel, relErr := filepath.Rel(workingDir, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		base := filepath.Base(rel)
		if strings.HasPrefix(base, ".") {
			return nil
		}

		if needle != "" {
			lowerRel := strings.ToLower(rel)
			lowerBase := strings.ToLower(base)
			switch {
			case strings.HasPrefix(lowerBase, needle):
				prefix = append(prefix, projectFile(rel, base))
			case strings.Contains(lowerBase, needle):
				named = append(named, projectFile(rel, base))
			case strings.Contains(lowerRel, needle):
				anywhere = append(anywhere, projectFile(rel, base))
			}
			return nil
		}
		prefix = append(prefix, projectFile(rel, base))
		return nil
	})

	for _, tier := range [][]ProjectFile{prefix, named, anywhere} {
		// Shorter paths first within a tier: a file at the project root is more
		// likely the one meant than a namesake buried six directories down.
		sort.SliceStable(tier, func(i, j int) bool {
			if len(tier[i].Path) != len(tier[j].Path) {
				return len(tier[i].Path) < len(tier[j].Path)
			}
			return tier[i].Path < tier[j].Path
		})
	}

	out := make([]ProjectFile, 0, limit)
	for _, tier := range [][]ProjectFile{prefix, named, anywhere} {
		for _, file := range tier {
			if len(out) == limit {
				return out
			}
			out = append(out, file)
		}
	}
	return out
}

func projectFile(rel, base string) ProjectFile {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		dir = ""
	}
	return ProjectFile{Path: rel, Name: base, Dir: dir}
}

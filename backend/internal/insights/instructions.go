// Project instructions discovery.
//
// Agents read standing instructions from markdown files: AGENTS.md (the
// cross-runtime convention), CLAUDE.md, and their user-wide counterparts. The
// agent follows them and the Manager never showed them, so behaviour that came
// from a line in one of these files looked arbitrary. This lists the files a
// session is working under, nearest first, with their contents.
//
// Same arrangement as skills: local, read-only, best effort. A missing or
// unreadable file contributes nothing and is never an error.

package insights

import (
	"os"
	"path/filepath"
)

// Instruction is one instructions file in force for a session.
type Instruction struct {
	// Path is the absolute path of the file.
	Path string `json:"path"`
	// Name is the file's base name, e.g. AGENTS.md.
	Name string `json:"name"`
	// Scope says where it applies: "project" for the working directory,
	// "parent" for a directory above it within the repository, "user" for the
	// user-wide file that applies to every session.
	Scope string `json:"scope"`
	// Content is the file's text, cut at maxInstructionBytes.
	Content string `json:"content"`
	// Truncated is set when Content was cut.
	Truncated bool `json:"truncated,omitempty"`
}

// maxInstructionBytes keeps one enormous file from dominating the response.
// Real instruction files are a few kilobytes; anything past this is better
// read in an editor.
const maxInstructionBytes = 64 * 1024

// instructionNames are the files agents read, in the order they are shown
// within one directory.
var instructionNames = []string{"AGENTS.md", "CLAUDE.md", "CLAUDE.local.md"}

/**
 * Instructions lists the instruction files that apply to workingDir.
 *
 * Walks from workingDir up to the repository root (the first directory with a
 * .git entry), or to the home directory if there is no repository, collecting
 * the files agents read at each level. User-wide files come last. workingDir
 * may be empty, in which case only user-wide files are found.
 */
func (r Root) Instructions(workingDir string) []Instruction {
	var out []Instruction
	seen := map[string]bool{}
	add := func(dir, scope string) {
		for _, name := range instructionNames {
			path := filepath.Join(dir, name)
			if seen[path] {
				continue
			}
			if item, ok := readInstruction(path, name, scope); ok {
				seen[path] = true
				out = append(out, item)
			}
		}
	}

	home := r.home()
	if workingDir != "" {
		dir := filepath.Clean(workingDir)
		scope := "project"
		for {
			add(dir, scope)
			scope = "parent"
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				break // the repository root is the last level an agent reads
			}
			parent := filepath.Dir(dir)
			if parent == dir || dir == home {
				break
			}
			dir = parent
		}
	}

	if home != "" {
		for _, candidate := range []struct{ dir, name string }{
			{filepath.Join(home, ".claude"), "CLAUDE.md"},
			{filepath.Join(home, ".jcode"), "AGENTS.md"},
			{filepath.Join(home, ".codex"), "AGENTS.md"},
		} {
			path := filepath.Join(candidate.dir, candidate.name)
			if seen[path] {
				continue
			}
			if item, ok := readInstruction(path, candidate.name, "user"); ok {
				seen[path] = true
				out = append(out, item)
			}
		}
	}
	return out
}

func readInstruction(path, name, scope string) (Instruction, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Instruction{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return Instruction{}, false
	}
	defer f.Close()
	buf := make([]byte, maxInstructionBytes+1)
	n, _ := f.Read(buf)
	for n < len(buf) {
		m, readErr := f.Read(buf[n:])
		n += m
		if readErr != nil || m == 0 {
			break
		}
	}
	truncated := n > maxInstructionBytes
	if truncated {
		n = maxInstructionBytes
	}
	return Instruction{Path: path, Name: name, Scope: scope, Content: string(buf[:n]), Truncated: truncated}, true
}

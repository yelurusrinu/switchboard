package insights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

/**
 * Every memory, grouped by the folder it belongs to, for the Library.
 *
 * jcode keeps one store per project, named by a hash of the directory that is
 * internal to it, plus a global store. The folder behind each project file is
 * recovered the same way the side panel does it (the memory event log, which
 * says which session, and so which directory, wrote each memory), so the
 * Library and the panel cannot disagree about where a memory lives. A file
 * whose folder cannot be recovered is still listed, under its file name.
 */
type MemoryGroup struct {
	// Folder is the project directory, "" for the global store.
	Folder string `json:"folder"`
	// Label is what to show: the folder's last segment, "Global", or the
	// store's file name when the folder is unknown.
	Label    string   `json:"label"`
	Total    int      `json:"total"`
	Memories []Memory `json:"memories"`
}

type MemoryGroups struct {
	Groups []MemoryGroup `json:"groups"`
	Total  int           `json:"total"`
}

// AllMemories reads every active memory, grouped by folder, largest group
// first. q filters by content or tag (case-insensitive).
func (r Root) AllMemories(q string) (*MemoryGroups, error) {
	out := &MemoryGroups{Groups: []MemoryGroup{}}
	if r.Dir == "" {
		return out, nil
	}
	projectFiles, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))
	folderOf := r.folderForMemoryFiles(projectFiles)
	files := append([]string{filepath.Join(r.Dir, "memory", "global.json")}, projectFiles...)

	needle := strings.ToLower(strings.TrimSpace(q))
	byFolder := map[string]*MemoryGroup{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file rawMemoryFile
		if json.Unmarshal(data, &file) != nil {
			continue
		}
		folder, label := "", "Global"
		if !strings.HasSuffix(path, "global.json") {
			folder = folderOf[path]
			if folder != "" {
				label = filepath.Base(folder)
			} else {
				label = "Unknown project (" + strings.TrimSuffix(filepath.Base(path), ".json") + ")"
				folder = "file:" + filepath.Base(path)
			}
		}
		group := byFolder[folder]
		if group == nil {
			group = &MemoryGroup{Folder: strings.TrimPrefix(folder, "file:"), Label: label}
			if strings.HasPrefix(folder, "file:") {
				group.Folder = ""
			}
			byFolder[folder] = group
		}
		for _, m := range file.Memories {
			if !m.Active || strings.TrimSpace(m.Content) == "" {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(m.Content+" "+strings.Join(m.Tags, " ")), needle) {
				continue
			}
			group.Memories = append(group.Memories, Memory{
				ID: m.ID, Category: m.Category, Content: m.Content,
				Tags: m.Tags, Trust: m.Trust, AccessCount: m.AccessCount,
			})
		}
	}
	for _, g := range byFolder {
		if len(g.Memories) == 0 {
			continue
		}
		// Most used first within a folder: what the agents actually lean on.
		sort.SliceStable(g.Memories, func(i, j int) bool {
			if g.Memories[i].AccessCount != g.Memories[j].AccessCount {
				return g.Memories[i].AccessCount > g.Memories[j].AccessCount
			}
			return g.Memories[i].ID < g.Memories[j].ID
		})
		g.Total = len(g.Memories)
		out.Total += g.Total
		out.Groups = append(out.Groups, *g)
	}
	sort.SliceStable(out.Groups, func(i, j int) bool {
		if out.Groups[i].Total != out.Groups[j].Total {
			return out.Groups[i].Total > out.Groups[j].Total
		}
		return out.Groups[i].Label < out.Groups[j].Label
	})
	return out, nil
}

// folderForMemoryFiles names the directory behind each project memory file.
// Exact first: every folder a session has worked in (and its parents) is
// hashed the way jcode names stores. Files still unnamed fall back to the
// memory event log, which says which directory wrote most of their memories.
func (r Root) folderForMemoryFiles(files []string) map[string]string {
	out := map[string]string{}
	dirs := r.sessionDirs()
	byHash := map[string]string{}
	for _, dir := range dirs {
		for d := filepath.Clean(dir); d != "." && d != ""; d = filepath.Dir(d) {
			if _, seen := byHash[rustPathHash(d)]; seen {
				break
			}
			byHash[rustPathHash(d)] = d
			if d == "/" {
				break
			}
		}
	}
	for _, extra := range r.extraMemoryFolders() {
		byHash[rustPathHash(extra)] = extra
	}
	unnamed := []string{}
	for _, path := range files {
		if dir, ok := byHash[strings.TrimSuffix(filepath.Base(path), ".json")]; ok {
			out[path] = dir
		} else {
			unnamed = append(unnamed, path)
		}
	}
	files = unnamed
	logs, _ := filepath.Glob(filepath.Join(r.Dir, "logs", "memory-events-*.jsonl"))
	if len(dirs) == 0 || len(logs) == 0 || len(files) == 0 {
		return out
	}
	owner := map[string]string{}
	for _, path := range logs {
		collectMemoryOwners(path, dirs, owner)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file rawMemoryFile
		if json.Unmarshal(data, &file) != nil {
			continue
		}
		votes := map[string]int{}
		for id := range file.Memories {
			if dir := owner[id]; dir != "" {
				votes[dir]++
			}
		}
		winner, top := "", 0
		for dir, n := range votes {
			if n > top || (n == top && dir < winner) {
				winner, top = dir, n
			}
		}
		if winner != "" {
			out[path] = winner
		}
	}
	return out
}

/**
 * extraMemoryFolders is where else a store's folder might be: jcode's recent
 * sessions table only remembers the last few dozen folders, but stores outlive
 * that. The home directory's folders three levels down (skipping hidden ones,
 * Library and node_modules) cover where projects normally live, at the cost of
 * a few thousand ReadDir calls. Hashing is cheap next to that.
 */
func (r Root) extraMemoryFolders() []string {
	home := r.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return nil
	}
	out := []string{home, "/tmp", "/private/tmp"}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth == 0 || len(out) > 20000 {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || name == "Library" || name == "node_modules" {
				continue
			}
			child := filepath.Join(dir, name)
			out = append(out, child)
			walk(child, depth-1)
		}
	}
	walk(home, 4)
	return out
}

package api

/**
 * The Library's lists, grouped by folder and paginated (ROADMAP N3).
 *
 * Both lists run to hundreds of rows (112 skills, ~2,000 memories on the
 * machine this was built on), so the server groups them and returns one page
 * per group. A group is a folder: for skills the directory they are installed
 * in (each plugin, your own, jcode's), for memories the project folder the
 * store belongs to. The client asks for more of one group at a time.
 */

import (
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

const libraryPageSize = 20

// pageParams reads ?group=&offset=&limit= for "more of one group".
func pageParams(r *http.Request) (group string, offset, limit int) {
	q := r.URL.Query()
	group = q.Get("group")
	offset, _ = strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	limit, _ = strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = libraryPageSize
	}
	return group, offset, limit
}

func pageOf[T any](items []T, offset, limit int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}

type skillGroup struct {
	Folder string           `json:"folder"`
	Label  string           `json:"label"`
	Source string           `json:"source"`
	Total  int              `json:"total"`
	Items  []insights.Skill `json:"items"`
}

/**
 * skillFolder is the directory a skill is installed in, one level above the
 * skill's own folder: `.../superpowers/6.3.0/skills` for a plugin, `~/.claude/
 * skills` for your own. The label names it readably: the plugin's name, or
 * where your own skills live.
 */
func skillFolder(path string) (folder, label string) {
	folder = filepath.Dir(filepath.Dir(path))
	parts := strings.Split(filepath.ToSlash(folder), "/")
	for i, p := range parts {
		// ~/.claude/plugins/cache/<marketplace>/<plugin>/<version>/skills
		if p == "cache" && i+2 < len(parts) {
			return folder, parts[i+2]
		}
	}
	home := ""
	if len(parts) > 2 {
		home = strings.Join(parts[:3], "/")
	}
	short := strings.TrimPrefix(filepath.ToSlash(folder), home)
	return folder, "~" + short
}

/**
 * handleLibrarySkills lists skills grouped by folder. Without ?group it
 * returns every group with its first page; with ?group it returns just that
 * group's page at ?offset. ?q filters by name or description.
 */
func (s *Server) handleLibrarySkills(w http.ResponseWriter, r *http.Request) {
	want, offset, limit := pageParams(r)
	needle := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	byFolder := map[string]*skillGroup{}
	var order []string
	for _, skill := range s.insightsRoot().Skills("") {
		if needle != "" && !strings.Contains(strings.ToLower(skill.Name+" "+skill.Description), needle) {
			continue
		}
		folder, label := skillFolder(skill.Path)
		g := byFolder[folder]
		if g == nil {
			g = &skillGroup{Folder: folder, Label: label, Source: skill.Source}
			byFolder[folder] = g
			order = append(order, folder)
		}
		g.Items = append(g.Items, skill)
	}
	groups := make([]skillGroup, 0, len(order))
	total := 0
	for _, folder := range order {
		g := byFolder[folder]
		sort.SliceStable(g.Items, func(i, j int) bool { return g.Items[i].Name < g.Items[j].Name })
		g.Total = len(g.Items)
		total += g.Total
		if want != "" && folder != want {
			continue
		}
		if want != "" {
			g.Items = pageOf(g.Items, offset, limit)
		} else {
			g.Items = pageOf(g.Items, 0, limit)
		}
		groups = append(groups, *g)
	}
	// Yours first, then projects, then plugins by size: the ones you wrote are
	// the ones you come looking for.
	rank := map[string]int{"user": 0, "project": 1, "plugin": 2}
	sort.SliceStable(groups, func(i, j int) bool {
		if rank[groups[i].Source] != rank[groups[j].Source] {
			return rank[groups[i].Source] < rank[groups[j].Source]
		}
		return groups[i].Total > groups[j].Total
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": total, "pageSize": limit})
}

/**
 * handleLibraryMemories lists memories grouped by project folder, paginated
 * the same way as skills.
 */
func (s *Server) handleLibraryMemories(w http.ResponseWriter, r *http.Request) {
	want, offset, limit := pageParams(r)
	all, err := s.insightsRoot().AllMemories(r.URL.Query().Get("q"))
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"groups": []any{}, "total": 0, "pageSize": limit})
		return
	}
	groups := make([]insights.MemoryGroup, 0, len(all.Groups))
	for _, g := range all.Groups {
		key := g.Folder
		if key == "" {
			key = g.Label
		}
		if want != "" && key != want {
			continue
		}
		if want != "" {
			g.Memories = pageOf(g.Memories, offset, limit)
		} else {
			g.Memories = pageOf(g.Memories, 0, limit)
		}
		groups = append(groups, g)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": all.Total, "pageSize": limit})
}

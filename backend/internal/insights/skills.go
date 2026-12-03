// Skill discovery.
//
// Skills are markdown playbooks an agent can be asked to follow. jcode reads
// them from disk and the protocol does not list them, so the Manager reads the
// same directories rather than pretending the harness offers them. This is the
// same arrangement as todos and memory: local, read-only, best effort.
//
// The point is to let someone pick a skill by name instead of remembering that
// `/daily-standup` exists and typing it exactly.

package insights

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Skill is one discovered skill.
type Skill struct {
	// Name is the invocation name, which is the slash command without the
	// slash: the directory name, unless the frontmatter overrides it.
	Name string `json:"name"`
	// Description is the frontmatter description, trimmed to something a
	// dropdown can show. Empty when the skill does not declare one.
	Description string `json:"description,omitempty"`
	// Source says where it came from: "user", "project", or "plugin". Shown so
	// two skills with the same name are still tellable apart.
	Source string `json:"source"`
	// Path is the SKILL.md itself, for anyone who wants to go read it.
	Path string `json:"path"`
}

// maxDescription keeps one verbose frontmatter block from dominating the list.
// Skill descriptions are written for a model's benefit and run to paragraphs;
// a picker needs the first clause.
const maxDescription = 240

/**
 * Skills discovers the skills available to a session.
 *
 * workingDir may be empty, in which case only user-level and plugin skills are
 * found. Results are deduplicated by name with the nearest source winning, in
 * the same order jcode itself resolves them: a project skill shadows a user
 * skill, which shadows one from a plugin.
 *
 * Errors are deliberately not returned. A missing or unreadable directory means
 * that source contributes nothing, which is the honest outcome for an optional
 * local convenience, and it must never turn into a failed session view.
 */
func (r Root) Skills(workingDir string) []Skill {
	type source struct {
		dir  string
		kind string
	}

	var sources []source
	home := r.home()

	// Plugins first: they are the furthest away, so anything nearer shadows them.
	for _, dir := range pluginSkillDirs(home) {
		sources = append(sources, source{dir: dir, kind: "plugin"})
	}

	if r.Dir != "" {
		sources = append(sources, source{dir: filepath.Join(r.Dir, "skills"), kind: "user"})
	}
	// jcode reads Claude's skills too, so a user who has them there is not told
	// they have none.
	if home != "" {
		sources = append(sources, source{dir: filepath.Join(home, ".claude", "skills"), kind: "user"})
	}

	if workingDir != "" {
		sources = append(sources,
			source{dir: filepath.Join(workingDir, ".claude", "skills"), kind: "project"},
			source{dir: filepath.Join(workingDir, ".jcode", "skills"), kind: "project"},
		)
	}

	found := make(map[string]Skill)
	for _, s := range sources {
		for _, skill := range readSkillDir(s.dir, s.kind) {
			// Later sources are nearer, so they overwrite on purpose.
			found[skill.Name] = skill
		}
	}

	skills := make([]Skill, 0, len(found))
	for _, skill := range found {
		skills = append(skills, skill)
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return skills
}

/**
 * Installed plugin skill directories.
 *
 * Plugins are cached as `~/.claude/plugins/cache/<marketplace>/<plugin>/<version>/skills`.
 * Several versions of one plugin can be on disk at once, and listing a stale
 * version's skills would offer something that is no longer installed, so only
 * the newest directory per plugin is read. "Newest" is by modification time,
 * because version strings here are not reliably ordered.
 */
func pluginSkillDirs(home string) []string {
	if home == "" {
		return nil
	}
	cache := filepath.Join(home, ".claude", "plugins", "cache")

	type candidate struct {
		dir     string
		modTime int64
	}
	newest := make(map[string]candidate)

	markets, err := os.ReadDir(cache)
	if err != nil {
		return nil
	}
	for _, market := range markets {
		if !market.IsDir() {
			continue
		}
		plugins, err := os.ReadDir(filepath.Join(cache, market.Name()))
		if err != nil {
			continue
		}
		for _, plugin := range plugins {
			if !plugin.IsDir() {
				continue
			}
			versions, err := os.ReadDir(filepath.Join(cache, market.Name(), plugin.Name()))
			if err != nil {
				continue
			}
			for _, version := range versions {
				if !version.IsDir() {
					continue
				}
				dir := filepath.Join(cache, market.Name(), plugin.Name(), version.Name(), "skills")
				info, err := os.Stat(dir)
				if err != nil || !info.IsDir() {
					continue
				}
				key := market.Name() + "/" + plugin.Name()
				if current, ok := newest[key]; !ok || info.ModTime().UnixNano() > current.modTime {
					newest[key] = candidate{dir: dir, modTime: info.ModTime().UnixNano()}
				}
			}
		}
	}

	dirs := make([]string, 0, len(newest))
	for _, c := range newest {
		dirs = append(dirs, c.dir)
	}
	// Stable order, so the shadowing rule between two plugins is not random.
	sort.Strings(dirs)
	return dirs
}

/**
 * home is the directory Claude-side skills are looked up under.
 *
 * A Root built by DefaultRoot carries it. One built by hand in a test does not,
 * and falls back to the OS only when it also has no Dir of its own: a test that
 * has set Dir is describing a self-contained world, and reaching past it into
 * the developer's real home would make the result depend on which plugins
 * happen to be installed on the machine running the suite.
 */
func (r Root) home() string {
	if r.Home != "" {
		return r.Home
	}
	if r.Dir != "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// readSkillDir reads `<dir>/<name>/SKILL.md` for every subdirectory.
func readSkillDir(dir, kind string) []Skill {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var skills []Skill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name(), "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name, description := parseSkillFrontmatter(string(data))
		if name == "" {
			name = entry.Name()
		}
		skills = append(skills, Skill{
			Name:        name,
			Description: description,
			Source:      kind,
			Path:        path,
		})
	}
	return skills
}

/**
 * Pull `name` and `description` out of a SKILL.md YAML frontmatter block.
 *
 * Hand-rolled rather than a YAML dependency, because only two scalar keys are
 * wanted and the failure mode has to be "no description" rather than an error.
 * Folded blocks (`description: >`) are the common form here and are joined into
 * a single line.
 */
func parseSkillFrontmatter(content string) (name, description string) {
	content = strings.TrimPrefix(content, "\ufeff")
	if !strings.HasPrefix(content, "---") {
		return "", ""
	}
	// Everything between the opening and closing fence.
	rest := content[3:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", ""
	}
	block := rest[:end]

	var folded []string
	inFolded := false

	for _, raw := range strings.Split(block, "\n") {
		line := strings.TrimRight(raw, "\r")
		if inFolded {
			// A folded block continues while lines stay indented.
			if strings.TrimSpace(line) != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
				folded = append(folded, strings.TrimSpace(line))
				continue
			}
			inFolded = false
		}

		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "name:"):
			name = unquote(strings.TrimSpace(strings.TrimPrefix(trimmed, "name:")))
		case strings.HasPrefix(trimmed, "description:"):
			value := strings.TrimSpace(strings.TrimPrefix(trimmed, "description:"))
			if value == ">" || value == "|" || value == ">-" || value == "|-" {
				inFolded = true
				continue
			}
			description = unquote(value)
		}
	}

	if len(folded) > 0 {
		description = strings.Join(folded, " ")
	}
	return name, truncate(description, maxDescription)
}

func unquote(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// truncate cuts at a word boundary, so a shortened description does not end
// mid-word with an ellipsis stuck to half a token.
func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	cut := value[:limit]
	if space := strings.LastIndex(cut, " "); space > limit/2 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, " .,;:") + "…"
}

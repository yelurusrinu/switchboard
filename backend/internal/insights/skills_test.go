package insights

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSkill creates `<dir>/<name>/SKILL.md` with the given frontmatter body.
func writeSkill(t *testing.T, dir, name, content string) {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsReadsUserAndProjectDirectories(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	writeSkill(t, filepath.Join(home, "skills"), "daily-standup", `---
name: daily-standup
description: Generate a standup summary.
---

# Body
`)
	writeSkill(t, filepath.Join(project, ".claude", "skills"), "deploy", `---
name: deploy
description: Ship the service.
---
`)

	root := Root{Dir: home}
	skills := root.Skills(project)

	byName := map[string]Skill{}
	for _, skill := range skills {
		byName[skill.Name] = skill
	}

	standup, ok := byName["daily-standup"]
	if !ok {
		t.Fatalf("user skill missing from %v", skills)
	}
	if standup.Source != "user" {
		t.Errorf("source = %q, want user", standup.Source)
	}
	if standup.Description != "Generate a standup summary." {
		t.Errorf("description = %q", standup.Description)
	}

	deploy, ok := byName["deploy"]
	if !ok {
		t.Fatalf("project skill missing from %v", skills)
	}
	if deploy.Source != "project" {
		t.Errorf("source = %q, want project", deploy.Source)
	}
}

// A project skill and a user skill of the same name are the same command, and
// the nearer one is the one jcode runs, so the list must not offer both.
func TestSkillsProjectShadowsUser(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	writeSkill(t, filepath.Join(home, "skills"), "release", "---\nname: release\ndescription: user copy\n---\n")
	writeSkill(t, filepath.Join(project, ".jcode", "skills"), "release", "---\nname: release\ndescription: project copy\n---\n")

	skills := Root{Dir: home}.Skills(project)

	count := 0
	for _, skill := range skills {
		if skill.Name == "release" {
			count++
			if skill.Description != "project copy" {
				t.Errorf("description = %q, want the project copy", skill.Description)
			}
		}
	}
	if count != 1 {
		t.Errorf("release appears %d times, want 1", count)
	}
}

// The name comes from the directory when the frontmatter omits it, because the
// directory is what the slash command is actually named after.
func TestSkillsFallsBackToDirectoryName(t *testing.T) {
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, "skills"), "no-name", "---\ndescription: has no name key\n---\n")

	skills := Root{Dir: home}.Skills("")
	found := false
	for _, skill := range skills {
		if skill.Name == "no-name" {
			found = true
		}
	}
	if !found {
		t.Errorf("directory-named skill missing from %v", skills)
	}
}

// A missing directory is not an error: it contributes nothing.
func TestSkillsToleratesMissingDirectories(t *testing.T) {
	if skills := (Root{Dir: filepath.Join(t.TempDir(), "absent")}).Skills("/nowhere-at-all"); len(skills) != 0 {
		t.Errorf("expected no skills, got %v", skills)
	}
}

func TestParseSkillFrontmatter(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantName,
		wantDescription string
	}{
		{
			name:            "plain scalars",
			content:         "---\nname: alpha\ndescription: does a thing\n---\nbody",
			wantName:        "alpha",
			wantDescription: "does a thing",
		},
		{
			name:            "quoted",
			content:         "---\nname: \"beta\"\ndescription: 'quoted text'\n---\n",
			wantName:        "beta",
			wantDescription: "quoted text",
		},
		{
			// The form every real skill on this machine uses.
			name:            "folded block",
			content:         "---\nname: gamma\ndescription: >\n  first line\n  second line\n---\n",
			wantName:        "gamma",
			wantDescription: "first line second line",
		},
		{
			name:    "no frontmatter",
			content: "# Just a heading\n",
		},
		{
			name:    "unterminated frontmatter",
			content: "---\nname: delta\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			name, description := parseSkillFrontmatter(tc.content)
			if name != tc.wantName {
				t.Errorf("name = %q, want %q", name, tc.wantName)
			}
			if description != tc.wantDescription {
				t.Errorf("description = %q, want %q", description, tc.wantDescription)
			}
		})
	}
}

// Skill descriptions are written for a model and run to paragraphs; a picker
// row cannot show one, so it is cut at a word boundary.
func TestParseSkillFrontmatterTruncatesLongDescriptions(t *testing.T) {
	long := ""
	for len(long) < 600 {
		long += "words that go on and on "
	}
	_, description := parseSkillFrontmatter("---\nname: verbose\ndescription: " + long + "\n---\n")

	// The ellipsis is a three-byte rune, so the bound is on the text it
	// replaces rather than on the final string.
	if len([]rune(description)) > maxDescription+1 {
		t.Errorf("description is %d characters, want at most %d", len([]rune(description)), maxDescription+1)
	}
	if !strings.HasSuffix(description, "…") {
		t.Errorf("truncated description should end with an ellipsis, got %q", description)
	}
}

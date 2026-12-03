// Package dispatchhome answers every "where does Dispatch keep this?" in one place (docs/ADR/015-dispatch-home.md).
//
// Before it, six files each chose a folder on their own: the database under Application Support, knowledge under a
// different folder there, the pet in ~/.jcode, agents in ~/workspaces or /tmp. This package owns the layout. Nothing
// else in the app builds a path under the home by hand.
package dispatchhome

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Layout version, written to home.json so a later release can tell what it is looking at.
const LayoutVersion = 1

// Home is a root folder and the layout under it. The zero value is not usable: use Resolve.
type Home struct{ Root string }

// Resolve finds the home: DISPATCH_HOME if set, else ~/.dispatch on every platform (on Windows C:\\Users\\you\\.dispatch),
// so the folder the screen names is the folder used. It does not create anything.
func Resolve() (Home, error) {
	if explicit := strings.TrimSpace(os.Getenv("DISPATCH_HOME")); explicit != "" {
		return fromPath(explicit)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return Home{}, errors.New("no home directory, and DISPATCH_HOME is not set")
	}
	return Home{Root: filepath.Join(home, ".dispatch")}, nil
}

func fromPath(p string) (Home, error) {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		return Home{}, fmt.Errorf("the Dispatch home must be an absolute path, got %q", p)
	}
	p = filepath.Clean(p)
	if p == string(filepath.Separator) {
		return Home{}, errors.New("the Dispatch home cannot be the root of the disk")
	}
	return Home{Root: p}, nil
}

// Subfolders of the home. Constants, so a typo is a compile error and a grep finds every user.
const (
	DirLocalTrust = "local-trust"
	DirWorkspaces = "workspaces"
	// DirDefaultAgent is the one folder every default agent works in: workspaces/default-agent.
	DirDefaultAgent = "default-agent"
	DirPet          = "pet"
	DirArtifacts    = "artifacts"
	DirKnowledge    = "knowledge"
	DirMemory       = "memory"
	DirInbox        = "inbox"
	DirData         = "data"
	DirLogs         = "logs"
	DirCache        = "cache"
)

func (h Home) path(parts ...string) string {
	return filepath.Join(append([]string{h.Root}, parts...)...)
}

func (h Home) LocalTrust() string { return h.path(DirLocalTrust) }

// DefaultAgent is the folder every agent works in when no folder was named: ~/.dispatch/workspaces/default-agent.
func (h Home) DefaultAgent() string  { return h.path(DirWorkspaces, DirDefaultAgent) }
func (h Home) Pet() string           { return h.path(DirPet) }
func (h Home) PetFiles() string      { return h.path(DirPet, "files") }
func (h Home) PetMemoryFile() string { return h.path(DirPet, "MEMORY.md") }
func (h Home) Artifacts() string     { return h.path(DirArtifacts) }
func (h Home) Knowledge() string     { return h.path(DirKnowledge) }
func (h Home) Memory() string        { return h.path(DirMemory) }
func (h Home) Data() string          { return h.path(DirData) }
func (h Home) Logs() string          { return h.path(DirLogs) }
func (h Home) Cache() string         { return h.path(DirCache) }
func (h Home) Inbox() string         { return h.path(DirInbox) }

// Ensure creates the folders (0700: this is one person's memory) and the two small files that say what the folder
// is. It never removes or overwrites anything, so it is safe to call at every start.
func (h Home) Ensure() error {
	for _, d := range []string{
		h.Root, h.LocalTrust(), h.DefaultAgent(), h.Pet(), h.PetFiles(), h.path(DirPet, "briefings"), h.path(DirPet, "sent"),
		h.Artifacts(), h.path(DirArtifacts, "docs"), h.path(DirArtifacts, "reports"), h.path(DirArtifacts, "exports"),
		h.Knowledge(), h.Memory(), h.path(DirMemory, "projects"), h.Inbox(), h.Data(), h.Logs(), h.Cache(),
	} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	if err := writeIfMissing(h.path("README.md"), readme, 0o600); err != nil {
		return err
	}
	return writeIfMissing(h.path("home.json"), fmt.Sprintf("{\n  \"layout\": %d,\n  \"created\": %q\n}\n", LayoutVersion, time.Now().UTC().Format(time.RFC3339)), 0o600)
}

func writeIfMissing(path, content string, mode os.FileMode) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, []byte(content), mode)
}

const readme = `# Dispatch home

Everything Dispatch itself remembers and makes lives under this folder, so you can back it up, move it, look in it or
delete it as one thing.

  workspaces/default-agent/   where every agent runs when you did not name a folder
  local-trust/   older throwaway task folders (no longer added to)
  pet/           the pet's memory (MEMORY.md is a readable copy; the app is the source) and what you attached to it
  artifacts/     documents, reports and exports that agents and you produced
  knowledge/     documents the meeting copilot answers from
  memory/        readable copies of what Dispatch knows about your projects and people
  data/          the database
  logs/ cache/   safe to delete

Files marked "generated" are rewritten by the app. Change them in the app, not here.
Things other tools own (jcode's sessions and memory, your repositories, the Keychain) are not in this folder.
`

// ---------------------------------------------------------------------------------------------------------------
// Where an agent runs.
// ---------------------------------------------------------------------------------------------------------------

// RefusedForAgent says why an agent must not be started in dir ("" when it may). This is what makes "choose any
// folder" safe: you can look anywhere, but an agent is never started at the root of the disk, in a system folder,
// in your whole home folder, or among the secrets by accident.
func RefusedForAgent(dir string) string {
	d := filepath.Clean(strings.TrimSpace(dir))
	if d == "" || d == "." {
		return "no folder"
	}
	if resolved, err := filepath.EvalSymlinks(d); err == nil {
		d = resolved
	}
	if d == string(filepath.Separator) || (runtime.GOOS == "windows" && d == filepath.VolumeName(d)+`\`) {
		return "that is the root of the disk"
	}
	if runtime.GOOS == "windows" {
		if why := refusedWindowsFolder(d); why != "" {
			return why
		}
	}
	for _, sys := range systemFolders {
		if d == sys || strings.HasPrefix(d, sys+string(filepath.Separator)) {
			return "that is a system folder"
		}
	}
	// The top-level folders themselves (not what is inside them: a project under /opt or /var/folders is fine).
	for _, bare := range bareTopLevel {
		if d == bare {
			return "that is a system folder"
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if h, err := filepath.EvalSymlinks(home); err == nil {
			home = h
		}
		if d == home {
			return "that is your whole home folder"
		}
		if d == filepath.Dir(home) {
			return "that is the folder of all users"
		}
		// The temp folder is always fine, wherever the system keeps it (here it can be ~/.jcode/scratch): a scratch
		// folder is the one thing under a settings folder that is meant to be worked in.
		if tmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil && (d == tmp || strings.HasPrefix(d, tmp+string(filepath.Separator))) {
			return ""
		}
		for _, secret := range []string{".ssh", ".gnupg", ".aws", ".jcode", ".config", "Library", "AppData"} {
			s := filepath.Join(home, secret)
			if d == s || strings.HasPrefix(d, s+string(filepath.Separator)) {
				return "that folder holds settings or secrets, not work"
			}
		}
	}
	return ""
}

// systemFolders are where an agent is never started. Temp folders (/tmp, /var/folders) are not listed: a scratch
// folder is a normal place to work; the system itself is not.
var systemFolders = []string{
	"/System", "/usr", "/bin", "/sbin", "/etc", "/dev", "/proc", "/sys", "/boot", "/Library", "/Applications",
	"/private/etc", "/private/var/db", "/opt/homebrew/Cellar",
}

// bareTopLevel are folders that are refused only as themselves. Symlinks are resolved first, so /var and /tmp
// arrive here as /private/var and /private/tmp.
var bareTopLevel = []string{
	"/private", "/private/var", "/var", "/opt", "/mnt", "/media", "/srv", "/home", "/root",
	"/Users", "/Volumes", "/cores", "/lost+found",
}

// DefaultAgentFolder is where an agent that Dispatch starts by itself runs when nothing better was named:
// the person's chosen default location if it is acceptable, else the one shared default-agent folder
// (~/.dispatch/workspaces/default-agent). Every default agent uses that same folder, so there is one place to look.
//
// preferred is the Preferences value ("" when unset). name is kept for callers and is no longer used for a folder name.
// A refused preferred folder is not an error: it falls back, and why is returned so the caller can log it.
func (h Home) DefaultAgentFolder(preferred, name string, now time.Time) (dir string, fellBackBecause string, err error) {
	if p := strings.TrimSpace(preferred); p != "" {
		if why := RefusedForAgent(p); why != "" {
			fellBackBecause = fmt.Sprintf("the default agent location %q was not used: %s", p, why)
		} else if st, statErr := os.Stat(p); statErr != nil || !st.IsDir() {
			fellBackBecause = fmt.Sprintf("the default agent location %q does not exist", p)
		} else {
			return filepath.Clean(p), "", nil
		}
	}
	if err := h.Ensure(); err != nil {
		return "", fellBackBecause, err
	}
	return h.DefaultAgent(), fellBackBecause, nil
}

var slugBad = regexp.MustCompile(`[^a-z0-9]+`)

// Slug makes a short, safe folder name from free text: lower case, letters and digits, never empty, never a path.
func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugBad.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		return "task"
	}
	return s
}

// NewTaskFolder creates local-trust/<yyyy-mm>/<slug>-<n>/ and returns it. The number makes it unique without
// randomness, so two tasks with the same label never share a folder (a second agent must not see the first's files).
func (h Home) NewTaskFolder(name string, now time.Time) (string, error) {
	month := h.path(DirLocalTrust, now.Format("2006-01"))
	if err := os.MkdirAll(month, 0o700); err != nil {
		return "", err
	}
	base := Slug(name)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(month, fmt.Sprintf("%s-%d", base, i))
		// Mkdir, not MkdirAll: it fails if the folder exists, which is the uniqueness check.
		if err := os.Mkdir(candidate, 0o700); err == nil {
			return candidate, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("could not find a free task folder name")
}

// refusedWindowsFolder is the Windows counterpart of systemFolders: the system
// folders, the program folders and the folder of all users. Compared without
// regard to case, as the file system does.
func refusedWindowsFolder(d string) string {
	lower := strings.ToLower(d)
	var system []string
	for _, k := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData"} {
		if v := os.Getenv(k); v != "" {
			system = append(system, strings.ToLower(filepath.Clean(v)))
		}
	}
	for _, sys := range system {
		if lower == sys || strings.HasPrefix(lower, sys+`\`) {
			return "that is a system folder"
		}
	}
	// "/tmp" is what the new-session box holds when no folder was chosen (the Mac's scratch folder). On Windows it
	// resolves to \tmp or C:\tmp, which is not there, so it is "no folder" rather than a path to try.
	if lower == `\tmp` || (len(lower) == 6 && lower[1] == ':' && lower[2:] == `\tmp`) {
		if _, err := os.Stat(d); err != nil {
			return "that is the placeholder, not a folder"
		}
	}
	if vol := strings.ToLower(filepath.VolumeName(d)); vol != "" {
		// The top-level folders themselves, not what is inside them.
		for _, bare := range []string{`\users`, `\windows`, `\program files`, `\program files (x86)`, `\programdata`} {
			if lower == vol+bare {
				return "that is a system folder"
			}
		}
	}
	return ""
}

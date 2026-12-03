//go:build windows

// Package winpath makes tools installed after this process started findable on Windows.
package winpath

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/jcodeinstall"
	"golang.org/x/sys/windows/registry"
)

// Refresh makes the tools the Manager drives findable on Windows.
//
// An app started from Explorer or an installer carries the PATH from when the
// person signed in, so a jcode installed afterwards (it goes to
// %LOCALAPPDATA%\jcode\bin and edits the user PATH) is invisible to it, and
// every exec.LookPath("jcode") fails with "not installed". So the saved user
// and machine PATH are read afresh and the usual install folders are added.
// The Mac app does the same for its own server (childEnvironment).
func Refresh() {
	var parts []string
	seen := map[string]bool{}
	// The jcode this app downloaded itself goes first (below): it is the one the harness bridge was built for.
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			return
		}
		seen[strings.ToLower(p)] = true
		parts = append(parts, p)
	}
	if d := jcodeinstall.Dir(); d != "" {
		add(d)
	}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(p)
	}
	if v, ok := registryPath(registry.CURRENT_USER, `Environment`); ok {
		for _, p := range filepath.SplitList(v) {
			add(p)
		}
	}
	if v, ok := registryPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`); ok {
		for _, p := range filepath.SplitList(v) {
			add(p)
		}
	}
	local := os.Getenv("LOCALAPPDATA")
	profile := os.Getenv("USERPROFILE")
	if local != "" {
		add(filepath.Join(local, "jcode", "bin"))
		// Where Codex's own installer puts its visible launcher.
		add(filepath.Join(local, "Programs", "OpenAI", "Codex", "bin"))
	}
	if profile != "" {
		add(filepath.Join(profile, ".local", "bin"))
		add(filepath.Join(profile, ".jcode", "bin"))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		add(filepath.Join(appData, "npm"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		add(filepath.Join(pf, "GitHub CLI"))
	}
	_ = os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
}

func registryPath(root registry.Key, sub string) (string, bool) {
	k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("Path")
	if err != nil {
		return "", false
	}
	if typ == registry.EXPAND_SZ {
		if exp, err := registry.ExpandString(v); err == nil {
			v = exp
		}
	}
	return v, true
}

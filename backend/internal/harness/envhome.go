package harness

import "strings"

// withHome makes sure HOME is set in env, using the profile folder when it is
// not. Windows does not define HOME, and jcode's standalone API bridge finds
// the saved sessions (<HOME>/.jcode/sessions) from it, so without it the bridge
// listed no sessions at all and everything from before the last start looked
// gone. jcode itself resolves the same folder from the Windows profile, so
// this points the bridge at the folder the sessions are really in.
func withHome(env []string, profile string) []string {
	if profile == "" {
		return env
	}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == "HOME" && v != "" {
			return env
		}
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && k == "HOME" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "HOME="+profile)
}

package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

/*
 * Which models this CLI will accept.
 *
 * The Manager used to answer with an empty list for every Codex session, on
 * the belief that "the CLI validates the name on use and offers no way to
 * enumerate". Half of that is true: there is no `codex models` subcommand. The
 * conclusion drawn from it was not, and the cost was a model picker with
 * nothing in it, so a Codex session could never have its model changed from
 * the UI at all.
 *
 * The CLI keeps its own catalogue at ~/.codex/models_cache.json, refreshed
 * from the service, with a slug and a display name per model. That file is
 * what the CLI itself picks from, so reading it cannot offer a name the CLI
 * would then reject -- which is exactly the failure a hand-written list here
 * would eventually produce.
 *
 * The current model comes from config.toml, which is where `codex` records the
 * one it will use when no `--model` is given.
 */

// Model is one choice the CLI will accept.
type Model struct {
	// Slug is what `--model` takes. The display name is for a person.
	Slug        string `json:"slug"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
}

/*
 * codexHome is where the CLI keeps its state.
 *
 * A variable so a test can point it somewhere harmless, and CODEX_HOME first
 * because that is how the CLI itself is redirected.
 */
var codexHome = func() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

type modelsCache struct {
	Models []struct {
		Slug        string `json:"slug"`
		DisplayName string `json:"display_name"`
		Description string `json:"description"`
	} `json:"models"`
}

/*
 * Models lists what this machine's CLI will accept.
 *
 * An empty list rather than an error when the cache is missing or unreadable:
 * a machine that has never run the CLI has no cache yet, and a picker showing
 * nothing is a better answer than a session that refuses to open because its
 * model list could not be read.
 */
func Models() []Model {
	home := codexHome()
	if home == "" {
		return []Model{}
	}

	data, err := os.ReadFile(filepath.Join(home, "models_cache.json"))
	if err != nil {
		return []Model{}
	}

	var cache modelsCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return []Model{}
	}

	out := make([]Model, 0, len(cache.Models))
	for _, entry := range cache.Models {
		if strings.TrimSpace(entry.Slug) == "" {
			continue
		}
		/*
		 * Internal models are not choices.
		 *
		 * The catalogue carries entries the CLI uses for its own machinery --
		 * `codex-auto-review` is the approval-review model -- and offering
		 * them as though they were a coding model would be presenting a switch
		 * that does something other than it says.
		 */
		if isInternalModel(entry.Slug) {
			continue
		}
		out = append(out, Model{
			Slug:        entry.Slug,
			DisplayName: entry.DisplayName,
			Description: entry.Description,
		})
	}
	return out
}

// isInternalModel reports a slug the CLI uses for itself rather than for work.
func isInternalModel(slug string) bool {
	return strings.HasPrefix(slug, "codex-")
}

/*
 * ConfiguredModel is the model the CLI uses when none is given.
 *
 * Read from config.toml with a narrow parser rather than a TOML library: the
 * one line that matters is `model = "..."` at the top level, and pulling in a
 * dependency to read one key would be a larger commitment than the feature.
 * Anything unrecognised yields an empty string, which the caller reports as
 * "unknown" rather than guessing.
 */
func ConfiguredModel() string {
	home := codexHome()
	if home == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return ""
	}

	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		/*
		 * Stop at the first table header.
		 *
		 * `model = "..."` inside [plugins."x"] or a provider table is that
		 * section's setting, not the CLI's default, and taking the last match
		 * in the file would quietly report a plugin's model as the session's.
		 */
		if strings.HasPrefix(trimmed, "[") {
			break
		}
		if !strings.HasPrefix(trimmed, "model") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "model"))
		if !strings.HasPrefix(rest, "=") {
			// `model_reasoning_effort` and friends start with "model" too.
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(rest, "="))
		value = strings.Trim(value, `"'`)
		if value != "" {
			return value
		}
	}
	return ""
}

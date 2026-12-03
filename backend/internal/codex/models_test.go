package codex

import (
	"os"
	"path/filepath"
	"testing"
)

/*
 * Which models the CLI will accept.
 *
 * Read from the CLI's own catalogue rather than hard-coded, which is the point
 * of these tests: a list written here would be correct until the day it was
 * not, and the failure would land on the user as a turn that dies on a model
 * name the CLI has never heard of.
 *
 * The fixture is the shape of a real models_cache.json, taken from one the
 * installed CLI wrote.
 */

func writeCodexHome(t *testing.T, cache, config string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if cache != "" {
		if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(cache), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

const realisticCache = `{
  "fetched_at": "2026-09-07T04:22:42.239819Z",
  "client_version": "0.146.0",
  "models": [
    {"slug": "gpt-5.6-sol", "display_name": "GPT-5.6-Sol", "description": "Reliable agentic workhorse."},
    {"slug": "gpt-5.5", "display_name": "GPT-5.5", "description": "Proven previous generation."},
    {"slug": "codex-auto-review", "display_name": "Codex Auto Review", "description": "Approval review model."}
  ]
}`

func TestModelsReadsTheCLIsOwnCatalogue(t *testing.T) {
	writeCodexHome(t, realisticCache, "")

	models := Models()
	if len(models) != 2 {
		t.Fatalf("got %d models: %+v", len(models), models)
	}
	if models[0].Slug != "gpt-5.6-sol" || models[0].DisplayName != "GPT-5.6-Sol" {
		t.Fatalf("first model = %+v", models[0])
	}
	// The description is carried too: a picker that only shows slugs makes the
	// reader guess which of six near-identical names to choose.
	if models[0].Description == "" {
		t.Fatal("the description was dropped")
	}
}

/*
 * The catalogue carries entries the CLI uses for its own machinery.
 *
 * `codex-auto-review` is the approval-review model. Offering it as a coding
 * model would be presenting a switch that does something other than it says.
 */
func TestModelsHidesTheCLIsInternalModels(t *testing.T) {
	writeCodexHome(t, realisticCache, "")

	for _, model := range Models() {
		if model.Slug == "codex-auto-review" {
			t.Fatal("an internal model was offered as a choice")
		}
	}
}

/*
 * A machine that has never run the CLI has no cache.
 *
 * An empty list, not an error: a picker showing nothing is a better answer
 * than a session that refuses to open because its model list could not be read.
 */
func TestModelsOnAMachineWithNoCache(t *testing.T) {
	writeCodexHome(t, "", "")

	models := Models()
	if models == nil {
		t.Fatal("models must be an empty slice, never nil: the UI maps over it")
	}
	if len(models) != 0 {
		t.Fatalf("models = %+v", models)
	}
}

// A cache the CLI writes in a shape this code has not seen is the same answer.
func TestModelsOnAnUnreadableCache(t *testing.T) {
	writeCodexHome(t, `{not json`, "")
	if models := Models(); len(models) != 0 {
		t.Fatalf("models = %+v", models)
	}

	writeCodexHome(t, `{"models": [{"display_name": "No slug at all"}]}`, "")
	if models := Models(); len(models) != 0 {
		t.Fatal("a model with no slug was offered; --model would have nothing to take")
	}
}

func TestConfiguredModelReadsTheDefault(t *testing.T) {
	writeCodexHome(t, realisticCache, "model = \"gpt-5.6-luna\"\nmodel_reasoning_effort = \"medium\"\n")

	if got := ConfiguredModel(); got != "gpt-5.6-luna" {
		t.Fatalf("ConfiguredModel = %q, want gpt-5.6-luna", got)
	}
}

/*
 * `model_reasoning_effort` also starts with "model".
 *
 * A prefix match alone would read its value as the model name, and the picker
 * would report the session as running on "medium".
 */
func TestConfiguredModelIgnoresKeysThatMerelyStartWithModel(t *testing.T) {
	writeCodexHome(t, realisticCache, "model_reasoning_effort = \"medium\"\nmodel_verbosity = \"high\"\n")

	if got := ConfiguredModel(); got != "" {
		t.Fatalf("ConfiguredModel = %q, want empty when no model key is set", got)
	}
}

/*
 * A `model` key inside a table belongs to that table.
 *
 * Real config files carry [plugins."x"] and provider sections, and taking the
 * last match in the file would report a plugin's model as the session's.
 */
func TestConfiguredModelStopsAtTheFirstTable(t *testing.T) {
	writeCodexHome(t, realisticCache, `model = "gpt-5.6-luna"

[plugins."github@openai-curated"]
enabled = true
model = "something-elses-model"

[model_providers.openai]
model = "another-one"
`)

	if got := ConfiguredModel(); got != "gpt-5.6-luna" {
		t.Fatalf("ConfiguredModel = %q, want the top-level value", got)
	}

	/*
	 * And when there is NO top-level model, a table's one is still not it.
	 *
	 * This is the case the table guard actually decides. With a top-level key
	 * present the loop returns before reaching any table, so removing the
	 * guard changed nothing and the mutation survived -- the earlier version
	 * of this test was passing for the wrong reason.
	 */
	writeCodexHome(t, realisticCache, `notify = ["x"]

[plugins."github@openai-curated"]
enabled = true
model = "a-plugins-model"
`)
	if got := ConfiguredModel(); got != "" {
		t.Fatalf("ConfiguredModel = %q, want empty: that model belongs to a plugin", got)
	}
}

// No config file is not an error either.
func TestConfiguredModelWithNoConfig(t *testing.T) {
	writeCodexHome(t, realisticCache, "")
	if got := ConfiguredModel(); got != "" {
		t.Fatalf("ConfiguredModel = %q, want empty", got)
	}
}

// Whitespace and single quotes are both things a person writes in TOML.
func TestConfiguredModelToleratesFormatting(t *testing.T) {
	for _, config := range []string{
		"  model   =   \"gpt-5.5\"  \n",
		"model='gpt-5.5'\n",
	} {
		writeCodexHome(t, realisticCache, config)
		if got := ConfiguredModel(); got != "gpt-5.5" {
			t.Fatalf("ConfiguredModel for %q = %q", config, got)
		}
	}
}

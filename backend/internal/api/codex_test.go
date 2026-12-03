package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

/*
 * The Codex model picker.
 *
 * A real CODEX_HOME is planted rather than mocked, because the bug this covers
 * was a belief about what the CLI keeps on disk, and only its own files settle
 * that.
 */
/*
 * The model picker had nothing in it.
 *
 * The endpoint answered with an empty list for every Codex session, so a
 * session's model could not be changed from the UI at all. The list comes from
 * the CLI's own catalogue now, which is what stops it offering a name the CLI
 * would reject.
 */
func TestCodexModelsListsTheCLIsCatalogue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(`{"models":[
		{"slug":"gpt-5.6-sol","display_name":"GPT-5.6-Sol"},
		{"slug":"codex-auto-review","display_name":"Codex Auto Review"}
	]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model = \"gpt-5.6-luna\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	server, handler := newTestServer(t)
	token := adminToken(t, server)

	/*
	 * Adopted rather than created through the API.
	 *
	 * Creating one runs the CLI, which refuses because CODEX_HOME has been
	 * pointed at a scratch directory holding no credentials -- so the first
	 * version of this test skipped every run and proved nothing. Adoption is
	 * the same path the server uses to restore sessions after a restart.
	 */
	sessionID := "test-codex-session"
	server.codex().Adopt(sessionID, t.TempDir(), "", time.Now())

	res := do(handler, "GET", "/api/v1/sessions/"+sessionID+"/models", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	var body struct {
		Models  []string `json:"models"`
		Current string   `json:"current"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if len(body.Models) != 1 || body.Models[0] != "gpt-5.6-sol" {
		t.Fatalf("models = %v, want the catalogue without the internal one", body.Models)
	}
	// With nothing set on the session, the CLI's own default is what the next
	// turn will use, so that is what the picker must show.
	if body.Current != "gpt-5.6-luna" {
		t.Fatalf("current = %q, want the configured default", body.Current)
	}

	// And a model set on the session wins over the config file.
	if got := do(handler, "POST", "/api/v1/sessions/"+sessionID+"/model", token,
		`{"model":"gpt-5.6-sol"}`); got.Code != http.StatusOK {
		t.Fatalf("set model = %d %s", got.Code, got.Body.String())
	}
	after := do(handler, "GET", "/api/v1/sessions/"+sessionID+"/models", token, "")
	if err := json.Unmarshal(after.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Current != "gpt-5.6-sol" {
		t.Fatalf("current = %q, want the model set on the session", body.Current)
	}
}

/*
 * The header names its picker button after the session's model.
 *
 * The snapshot carried no model at all, so the button read "Choose model" for
 * every Codex session however many times one had been set. The models endpoint
 * being right was not enough: the header does not read it.
 */
func TestCodexSnapshotReportsTheModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"),
		[]byte("model = \"gpt-5.6-luna\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	server, handler := newTestServer(t)
	token := adminToken(t, server)
	sessionID := "snapshot-model-session"
	server.codex().Adopt(sessionID, t.TempDir(), "", time.Now())

	read := func() string {
		res := do(handler, "GET", "/api/v1/sessions/"+sessionID, token, "")
		if res.Code != http.StatusOK {
			t.Fatalf("status = %d %s", res.Code, res.Body.String())
		}
		var body struct {
			Snapshot struct {
				Model    string `json:"model"`
				Provider string `json:"provider"`
			} `json:"snapshot"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Snapshot.Provider != "Codex" {
			t.Fatalf("provider = %q, want Codex", body.Snapshot.Provider)
		}
		return body.Snapshot.Model
	}

	// Nothing set: the CLI's default is what the next turn uses.
	if got := read(); got != "gpt-5.6-luna" {
		t.Fatalf("model = %q, want the configured default", got)
	}

	// Set on the session: that wins.
	if res := do(handler, "POST", "/api/v1/sessions/"+sessionID+"/model", token,
		`{"model":"gpt-5.5"}`); res.Code != http.StatusOK {
		t.Fatalf("set model = %d %s", res.Code, res.Body.String())
	}
	if got := read(); got != "gpt-5.5" {
		t.Fatalf("model = %q, want the one set on the session", got)
	}
}

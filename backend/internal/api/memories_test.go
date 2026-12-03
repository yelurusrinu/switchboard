package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/insights"
)

/*
 * The memory endpoints.
 *
 * These write into a file jcode owns, so what matters most is not the happy
 * path but the blast radius: the wrong file must not be touched, unknown
 * fields must survive, and a failure must not leave a store that cannot be
 * parsed.
 */

func memoryFixture(t *testing.T, dir string) {
	t.Helper()
	writeFixture(t, filepath.Join(dir, "memory", "projects", "p.json"),
		`{"graph_version":2,"memories":{`+
			`"m1":{"id":"m1","category":"fact","content":"Wrong thing","active":true,`+
			`"embedding":[0.5,0.5],"search_text":"wrong thing","access_count":3},`+
			`"m2":{"id":"m2","category":"fact","content":"Right thing","active":true}`+
			`},"metadata":{"retrieval_count":9}}`)
}

func memoryStore(t *testing.T, dir string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "memory", "projects", "p.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("the store no longer parses: %v", err)
	}
	return out
}

func TestUpdateMemoryEndpointRewritesTheText(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	res := do(handler, "PATCH", "/api/v1/memories/m1", token, `{"content":"Corrected thing"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	// The row is returned so the panel can redraw without refetching.
	if !strings.Contains(res.Body.String(), "Corrected thing") {
		t.Fatalf("body = %s", res.Body.String())
	}

	memories := memoryStore(t, dir)["memories"].(map[string]any)
	if memories["m1"].(map[string]any)["content"] != "Corrected thing" {
		t.Fatalf("stored = %v", memories["m1"])
	}
	// And only that one.
	if memories["m2"].(map[string]any)["content"] != "Right thing" {
		t.Fatal("editing one memory changed another")
	}
}

/*
 * Delete removes the memory from the store.
 *
 * Not marked inactive: jcode's own CLI ignores that flag, so the Manager would
 * hide it while the agent kept using it.
 */
func TestDeleteMemoryEndpointRemovesIt(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	res := do(handler, "DELETE", "/api/v1/memories/m1", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}

	memories := memoryStore(t, dir)["memories"].(map[string]any)
	if _, present := memories["m1"]; present {
		t.Fatal("the memory is still in the store; jcode would go on using it")
	}
	if _, present := memories["m2"]; !present {
		t.Fatal("deleting one memory removed another")
	}
}

// An empty memory is not a deleted one: it would still be retrieved, and would
// say nothing when it was.
func TestUpdateMemoryEndpointRefusesEmptyContent(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	res := do(handler, "PATCH", "/api/v1/memories/m1", token, `{"content":"   "}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body %s", res.Code, res.Body.String())
	}
	// The message points at the action that was actually meant.
	if !strings.Contains(strings.ToLower(res.Body.String()), "delete it instead") {
		t.Fatalf("body = %s", res.Body.String())
	}
	if memoryStore(t, dir)["memories"].(map[string]any)["m1"].(map[string]any)["content"] != "Wrong thing" {
		t.Fatal("a rejected edit still changed the store")
	}
}

/*
 * A memory another session already deleted is a 404, not a 500.
 *
 * The panel's job in that case is to reload, and a server error would send it
 * looking for a fault on this machine instead.
 */
func TestMemoryEndpointsReportAnUnknownID(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	res := do(handler, "PATCH", "/api/v1/memories/nope", token, `{"content":"x"}`)
	if res.Code != http.StatusNotFound {
		t.Fatalf("update status = %d, want 404", res.Code)
	}
	res = do(handler, "DELETE", "/api/v1/memories/nope", token, "")
	if res.Code != http.StatusNotFound {
		t.Fatalf("delete status = %d, want 404", res.Code)
	}
}

// Writing to another user's memory store is not a read.
func TestMemoryEndpointsRequireAToken(t *testing.T) {
	_, handler := newTestServer(t)

	if res := do(handler, "PATCH", "/api/v1/memories/m1", "", `{"content":"x"}`); res.Code != http.StatusUnauthorized {
		t.Fatalf("update status = %d, want 401", res.Code)
	}
	if res := do(handler, "DELETE", "/api/v1/memories/m1", "", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("delete status = %d, want 401", res.Code)
	}
}

/*
 * The Manager knows only some of the store's fields, and must not drop the
 * rest. jcode keeps embeddings, clusters and reinforcement history in the same
 * file, and a struct-shaped save would silently discard every one of them.
 */
func TestUpdateMemoryEndpointKeepsFieldsItDoesNotUnderstand(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	if res := do(handler, "PATCH", "/api/v1/memories/m1", token, `{"content":"New"}`); res.Code != http.StatusOK {
		t.Fatalf("status = %d", res.Code)
	}

	saved := memoryStore(t, dir)
	if saved["metadata"].(map[string]any)["retrieval_count"].(float64) != 9 {
		t.Fatal("sibling metadata was dropped")
	}
	stored := saved["memories"].(map[string]any)["m1"].(map[string]any)
	if stored["access_count"].(float64) != 3 {
		t.Fatal("access_count was dropped")
	}
	// The stale vector is the one thing that must go: left alone, semantic
	// search keeps matching the words the edit removed.
	if len(stored["embedding"].([]any)) != 0 {
		t.Fatal("the stale embedding survived the edit")
	}
}

/*
 * The review list, and the route that could have shadowed it.
 *
 * "review" is a literal segment where {id} also matches, so the two patterns
 * overlap. Go's router prefers the more specific pattern, but that is a
 * property of the runtime rather than of this code, and a future rename of
 * either route could silently turn a review request into a lookup for a
 * memory called "review".
 */
func TestReviewRouteIsNotShadowedByTheIDRoute(t *testing.T) {
	server, handler := newTestServer(t)
	token := adminToken(t, server)
	dir := t.TempDir()
	root := insights.Root{Dir: dir}
	server.InsightsRoot = &root
	memoryFixture(t, dir)

	res := do(handler, "GET", "/api/v1/memories/review", token, "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", res.Code, res.Body.String())
	}
	// A review payload, not a memory: `items` and `total` rather than content.
	var body insights.ReviewList
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Items == nil {
		t.Fatal("items must be a list, never null: the UI maps over it")
	}
	if body.Total != 2 {
		t.Fatalf("total = %d, want the two fixture memories", body.Total)
	}
}

// Reading the store is still a read that needs a token.
func TestReviewRequiresAToken(t *testing.T) {
	_, handler := newTestServer(t)
	if res := do(handler, "GET", "/api/v1/memories/review", "", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.Code)
	}
}

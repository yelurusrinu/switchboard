package api

import (
	"net/http"
	"testing"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * Operator is read-only, checked against the routes rather than the role table.
 *
 * The role table says an operator has no SEND_MESSAGE. That is necessary and
 * not sufficient: what actually decides is which permission each route is
 * gated on, and a route that writes while asking for a read permission is a
 * hole the role table cannot see.
 *
 * This is exactly how force-push was found. It delivers a queued message to an
 * agent, and it was gated on INTERRUPT. Harmless while every account holding
 * INTERRUPT could already send; a genuine hole the moment Operator became
 * read-only and kept INTERRUPT so that whoever is watching a runaway agent can
 * still stop it.
 *
 * So this test walks the mutating routes an operator can reach and asserts a
 * refusal. A new route that writes and is gated on a read permission fails
 * here rather than shipping.
 */
func TestOperatorCannotReachAnythingThatWrites(t *testing.T) {
	server, handler := newTestServer(t)

	_, token, err := server.Store.CreateUser(t.Context(), "an-operator", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}

	// Every route that causes an agent to act or a file to change. Listed by
	// hand because "does this write" is a judgement about what the handler
	// does, which no amount of route parsing can answer.
	writes := []struct {
		method string
		path   string
		body   string
	}{
		{"POST", "/api/v1/sessions", `{"workingDir":"/tmp"}`},
		{"POST", "/api/v1/sessions/s1/message", `{"content":"do a thing"}`},
		{"POST", "/api/v1/sessions/s1/steer", `{"content":"do a thing"}`},
		{"POST", "/api/v1/sessions/s1/queue/m1/force", ""},
		{"DELETE", "/api/v1/sessions/s1/queue/m1", ""},
		{"PATCH", "/api/v1/sessions/s1/queue/m1", `{"content":"x"}`},
		{"POST", "/api/v1/sessions/s1/compact", ""},
		{"POST", "/api/v1/sessions/s1/clear", ""},
		{"PATCH", "/api/v1/sessions/s1/metadata", `{"displayName":"x"}`},
		{"POST", "/api/v1/sessions/s1/archive", ""},
		{"PUT", "/api/v1/reply-style", `{"expressive":true}`},
		{"POST", "/api/v1/projects", `{"path":"/tmp","name":"x"}`},
		{"POST", "/api/v1/groups", `{"name":"x"}`},
	}

	for _, w := range writes {
		res := do(handler, w.method, w.path, token, w.body)
		if res.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403: an operator is read-only, and this route writes",
				w.method, w.path, res.Code)
		}
	}
}

/**
 * And the two things an operator must still be able to do.
 *
 * A read-only role that cannot read is useless, and one that cannot stop a
 * runaway agent is worse than useless: the person watching a session go wrong
 * is exactly the person who should be able to halt it.
 *
 * Asserted as "not 403" rather than "200", because these run without a jcode
 * bridge: the honest answer from a session route here is a 409 saying the
 * session is not open. What matters is that the refusal is not about
 * permission.
 */
func TestOperatorCanStillReadAndInterrupt(t *testing.T) {
	server, handler := newTestServer(t)

	_, token, err := server.Store.CreateUser(t.Context(), "an-operator", store.RoleOperator)
	if err != nil {
		t.Fatal(err)
	}

	allowed := []struct {
		method string
		path   string
	}{
		{"GET", "/api/v1/sessions"},
		{"GET", "/api/v1/me"},
		{"GET", "/api/v1/projects"},
		{"GET", "/api/v1/groups"},
		{"POST", "/api/v1/sessions/s1/interrupt"},
	}

	for _, a := range allowed {
		res := do(handler, a.method, a.path, token, "")
		if res.Code == http.StatusForbidden {
			t.Errorf("%s %s = 403, but an operator should be allowed this",
				a.method, a.path)
		}
	}
}

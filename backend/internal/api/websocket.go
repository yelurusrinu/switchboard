package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/events"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// clientMessage is a command from the browser over the socket.
type clientMessage struct {
	Type     string   `json:"type"`
	Sessions []string `json:"sessions,omitempty"`
}

// batch is what the browser actually receives: a group of envelopes plus a
// dropped counter.
//
// High-frequency text deltas are coalesced into one frame per tick so a fast
// agent cannot force one render per token, while ordering inside a batch is
// preserved.
type batch struct {
	Type    string             `json:"type"`
	Events  []*events.Envelope `json:"events"`
	Dropped uint64             `json:"dropped,omitempty"`
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	/**
	 * Authenticate before upgrading: an unauthenticated socket must never be
	 * able to subscribe to session content.
	 *
	 * Local trust is honoured here as it is on every HTTP route. This handler
	 * does its own auth rather than going through the middleware, so when
	 * local trust was added it was not taught about, and the desktop app's
	 * socket was rejected while its HTTP calls succeeded. The visible symptom
	 * is a transcript that never streams: the turn runs, the events are
	 * published, and nothing is listening.
	 *
	 * The address is already known to be loopback by the time this can be
	 * true; see LoopbackOnly in main.go.
	 */
	var user *store.User
	if s.LocalTrust {
		user = localUser()
	} else {
		token := bearerToken(r)
		if token == "" {
			s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "Authentication is required.", nil)
			return
		}
		found, err := s.Store.UserByToken(r.Context(), token)
		if err != nil {
			if errors.Is(err, store.ErrUserNotFound) {
				s.fail(w, r, http.StatusUnauthorized, sessions.CodePermissionDenied, "The token is not valid.", nil)
				return
			}
			s.fail(w, r, http.StatusInternalServerError, sessions.CodeDatabaseError, "Could not verify the token.", err)
			return
		}
		if !store.Can(found.Role, store.PermReadSession) {
			s.fail(w, r, http.StatusForbidden, sessions.CodePermissionDenied, "Your role does not allow this.", nil)
			return
		}
		user = found
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Explicit origins only. The default already rejects cross-origin, and
		// this keeps the allowlist in one place.
		OriginPatterns:  originPatterns(s.AllowedOrigins),
		CompressionMode: websocket.CompressionContextTakeover,
	})
	if err != nil {
		s.Log.Warn("websocket upgrade failed", "error", err)
		return
	}
	// Tool output can be large, so the read limit only bounds client commands,
	// which are tiny.
	conn.SetReadLimit(64 * 1024)

	s.wsClients.Add(1)
	defer s.wsClients.Add(-1)

	ctx := r.Context()
	sub := s.Bus.Subscribe(2048)
	defer sub.Close()

	// Read pump: subscription changes and pings.
	go func() {
		for {
			var msg clientMessage
			if err := wsjson.Read(ctx, conn, &msg); err != nil {
				_ = conn.Close(websocket.StatusNormalClosure, "")
				return
			}
			switch msg.Type {
			case "subscribe_all":
				sub.SubscribeAll()
			case "subscribe_sessions":
				/**
				 * Only sessions this account may see.
				 *
				 * The socket is the one route that does not carry a session id
				 * in its path, so `requireSessionAccess` cannot cover it and
				 * it has to ask the same question itself. Without this the
				 * boundary would hold for every HTTP route and leak the whole
				 * transcript here: a client can ask to subscribe to any id,
				 * and the event stream is the content.
				 *
				 * Ids the caller may not see are dropped silently rather than
				 * refused, for the same reason the HTTP routes answer 404: a
				 * rejection naming an id confirms it exists.
				 */
				sub.SubscribeSessions(s.visibleSubset(ctx, user, msg.Sessions))
			case "ping":
			}
		}
	}()

	if err := wsjson.Write(ctx, conn, map[string]any{
		"type":         "ready",
		"user":         user.Name,
		"role":         user.Role,
		"capabilities": s.Sessions.Capabilities(),
	}); err != nil {
		return
	}

	// Batching tick: responsive enough to feel live, coarse enough that a burst
	// cannot melt the browser.
	const tick = 40 * time.Millisecond
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	pending := make([]*events.Envelope, 0, 64)
	lastDropped := uint64(0)

	flush := func() bool {
		if len(pending) == 0 {
			return true
		}
		dropped := sub.Dropped()
		payload := batch{Type: "events", Events: pending}
		if dropped > lastDropped {
			// Report the gap rather than hiding it: the UI refetches history
			// instead of rendering a transcript with missing deltas.
			payload.Dropped = dropped - lastDropped
			lastDropped = dropped
		}
		writeCtx, cancel := contextWithTimeout(ctx, 10*time.Second)
		err := wsjson.Write(writeCtx, conn, payload)
		cancel()
		pending = pending[:0]
		if err != nil {
			s.Log.Debug("websocket write failed", "error", err)
			return false
		}
		return true
	}

	for {
		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return

		case env, ok := <-sub.Events():
			if !ok {
				_ = conn.Close(websocket.StatusGoingAway, "bus closed")
				return
			}
			pending = append(pending, env)
			// Flush immediately on a burst so latency does not grow with load.
			if len(pending) >= 256 && !flush() {
				return
			}

		case <-ticker.C:
			if !flush() {
				return
			}

		case <-keepalive.C:
			pingCtx, cancel := contextWithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// originPatterns maps configured origins to host patterns for the upgrade check.
//
// The app origins are appended for the same reason they are allowed for CORS:
// the packaged apps are genuinely cross-origin and the event stream is the
// entire point of the product, so an app that could sign in but never receive an
// event would be worse than one that failed outright.
//
// `tauri://localhost` keeps its scheme. The websocket library only compares
// scheme when the pattern contains one, and the custom scheme is exactly what
// distinguishes our app from a page served over http from a host that happens to
// be called localhost.
func originPatterns(origins []string) []string {
	out := make([]string, 0, len(origins)+len(AppOrigins))
	for _, origin := range origins {
		host := origin
		if idx := strings.Index(host, "://"); idx >= 0 {
			host = host[idx+3:]
		}
		if host != "" {
			out = append(out, host)
		}
	}
	out = append(out, AppOrigins...)
	return out
}

// contextWithTimeout bounds a single socket write so one stalled browser cannot
// hold a goroutine forever.
func contextWithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, d)
}


/**
 * visibleSubset keeps only the session ids this user may see.
 *
 * Asked per id rather than fetching the whole visible set, because a
 * subscription names a handful of sessions while the set could be hundreds.
 * The super administrator short-circuits, which is the common case on a
 * single-operator install.
 */
func (s *Server) visibleSubset(ctx context.Context, user *store.User, ids []string) []string {
	if len(ids) == 0 {
		return ids
	}
	if store.Can(user.Role, store.PermViewAllSessions) {
		return ids
	}
	allowed := make([]string, 0, len(ids))
	for _, id := range ids {
		ok, err := s.Store.CanSeeSession(ctx, user, "local", id)
		if err != nil {
			// A database error must not widen access. Dropping the id costs a
			// transcript that does not stream; keeping it would stream someone
			// else's.
			s.Log.Warn("could not check session access for a subscription",
				"session", id, "error", err)
			continue
		}
		if ok {
			allowed = append(allowed, id)
		}
	}
	return allowed
}

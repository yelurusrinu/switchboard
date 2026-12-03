package harness

import (
	"context"
	"errors"
	"fmt"
)

// Typed accessors over Do. Each asserts the reply's event kind so a wrong field
// name cannot slip through at a call site.

func (c *Client) expect(ctx context.Context, req Request, want string) (*Frame, error) {
	f, err := c.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	if f.Ev != want {
		return nil, &Error{Code: ErrInternal, Message: "expected " + want + " reply, got " + f.Ev}
	}
	return f, nil
}

// ListSessions returns the sessions the server has persisted.
func (c *Client) ListSessions(ctx context.Context, includeArchived bool) ([]SessionInfo, error) {
	f, err := c.expect(ctx, Request{"req": "list_sessions", "include_archived": includeArchived}, EvSessions)
	if err != nil {
		return nil, err
	}
	return f.Sessions, nil
}

// CreateSession creates a session. workingDir may be empty for the server default.
func (c *Client) CreateSession(ctx context.Context, workingDir string) (*SessionInfo, error) {
	req := Request{"req": "create_session"}
	if workingDir != "" {
		req["working_dir"] = workingDir
	}
	f, err := c.expect(ctx, req, EvAttached)
	if err != nil {
		return nil, err
	}
	return f.Session, nil
}

// AttachSession attaches this connection to a session. The bridge allows one
// attached session per connection.
func (c *Client) AttachSession(ctx context.Context, sessionID string) (*SessionInfo, error) {
	return c.AttachSessionWithTakeover(ctx, sessionID, false)
}

// AttachSessionWithTakeover attaches this connection to a session. When
// allowTakeover is true, newer jcode servers may detach the current owner and
// hand the session to this client. Older servers either ignore the field or
// refuse with the same session-in-use error, which callers surface explicitly.
func (c *Client) AttachSessionWithTakeover(ctx context.Context, sessionID string, allowTakeover bool) (*SessionInfo, error) {
	req := Request{"req": "attach_session", "session_id": sessionID}
	if allowTakeover {
		req["allow_session_takeover"] = true
	}
	f, err := c.expect(ctx, req, EvAttached)
	if err != nil {
		return nil, err
	}
	return f.Session, nil
}

// DetachSession releases this connection's attachment.
func (c *Client) DetachSession(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "detach_session", "session_id": sessionID}, EvOK)
	return err
}

// GetHistory returns the persisted transcript of a session.
func (c *Client) GetHistory(ctx context.Context, sessionID string) ([]HistoryMessage, error) {
	f, err := c.expect(ctx, Request{"req": "get_history", "session_id": sessionID}, EvHistory)
	if err != nil {
		return nil, err
	}
	/**
	 * Refuse a transcript that belongs to someone else.
	 *
	 * History is session-scoped through the connection's attachment, and
	 * `attach_session` *replaces* that attachment rather than adding to one. A
	 * connection reused for a second session therefore answers for whichever
	 * session attached last, under whatever id the caller asked about.
	 *
	 * Observed: one pooled connection subscribed session_sabertooth_… and then
	 * session_tiger_… seven seconds later. Hours afterwards the Manager asked it
	 * for sabertooth's history and rendered tiger's 43 messages, byte-identical
	 * down to the final assistant turn, while sabertooth's own file held 12,642.
	 * The user saw a URL open somebody else's conversation.
	 *
	 * The frame carries the id it is really for, so this is checkable rather
	 * than a matter of trust. An empty id means an older bridge that does not
	 * report one, and is allowed through: refusing there would break history on
	 * every such build for a mismatch that cannot be proven.
	 */
	if f.SessionID != "" && f.SessionID != sessionID {
		return nil, fmt.Errorf(
			"%w: asked for %s, the bridge answered for %s",
			ErrSessionMismatch, sessionID, f.SessionID)
	}
	return f.Messages, nil
}

// ErrSessionMismatch means a reply carried a different session id than the
// request asked for. Rendering it would show one session another's data, so it
// is refused rather than passed on.
var ErrSessionMismatch = errors.New("the bridge answered for a different session")

// PeekSession returns the tail of a transcript without attaching.
func (c *Client) PeekSession(ctx context.Context, sessionID string, limit int) ([]HistoryMessage, error) {
	req := Request{"req": "peek_session", "session_id": sessionID}
	if limit > 0 {
		req["limit"] = limit
	}
	f, err := c.expect(ctx, req, EvHistory)
	if err != nil {
		return nil, err
	}
	// Same reasoning as GetHistory: a peeked transcript is still a transcript,
	// and it feeds the list's previews, so a crossed reply would show one
	// session's words under another's name.
	if f.SessionID != "" && f.SessionID != sessionID {
		return nil, fmt.Errorf(
			"%w: peeked %s, the bridge answered for %s",
			ErrSessionMismatch, sessionID, f.SessionID)
	}
	return f.Messages, nil
}

// SendMessage writes a user message. The harness does not reply at the request
// level: it acknowledges with a message_accepted event, so this only writes the
// frame and the caller watches the event stream.
func (c *Client) SendMessage(sessionID, content string, noReply bool) error {
	req := Request{"req": "send_message", "session_id": sessionID, "content": content}
	if noReply {
		req["no_reply"] = true
	}
	return c.Notify(req)
}

/**
 * AppendContext persists a user message as context without starting a turn,
 * and waits for jcode to confirm it (send_message with no_reply, answered by
 * ok once the message is saved). Used to seed an imported conversation.
 */
func (c *Client) AppendContext(ctx context.Context, sessionID, content string) error {
	_, err := c.expect(ctx, Request{"req": "send_message", "session_id": sessionID, "content": content, "no_reply": true}, EvOK)
	return err
}

// Cancel interrupts the current turn. It does not delete the session.
func (c *Client) Cancel(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "cancel", "session_id": sessionID}, EvOK)
	return err
}

// SoftInterrupt queues a steering message for the running turn.
func (c *Client) SoftInterrupt(ctx context.Context, sessionID, content string, urgent bool) error {
	req := Request{"req": "soft_interrupt", "session_id": sessionID, "content": content}
	if urgent {
		req["urgent"] = true
	}
	_, err := c.expect(ctx, req, EvOK)
	return err
}

// Compact asks jcode to summarise the transcript so far, freeing context while
// keeping the thread. It is asynchronous: the reply only acknowledges that the
// request was accepted, and the summary arrives later as a `compacted` event.
//
// A session with nothing worth compacting is refused with `invalid_request`,
// which is a real answer rather than a fault: see HARNESS_API_MAPPING.md.
func (c *Client) Compact(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "compact", "session_id": sessionID}, EvCompacted)
	return err
}

/**
 * ForkSession copies a session into a new one with the same transcript, so a
 * different direction can be tried without losing the original (ROADMAP S1).
 *
 * jcode forks the whole session as last persisted (its "split"): there is no
 * fork-from-message, and it works mid-turn from the saved snapshot.
 */
func (c *Client) ForkSession(ctx context.Context, sessionID string) (*SessionInfo, error) {
	f, err := c.expect(ctx, Request{"req": "fork_session", "session_id": sessionID}, EvSessionForked)
	if err != nil {
		return nil, err
	}
	if f.Session == nil || f.Session.SessionID == "" {
		return nil, fmt.Errorf("jcode forked the session but did not name the copy")
	}
	return f.Session, nil
}

// Clear discards the session's transcript, leaving the session itself in place.
// Destructive and not undoable, so the UI must ask first.
func (c *Client) Clear(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "clear", "session_id": sessionID}, EvOK)
	return err
}

// ArchiveSession reversibly hides a session. No transcript is deleted.
func (c *Client) ArchiveSession(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "archive_session", "session_id": sessionID}, EvOK)
	return err
}

// RestoreSession undoes ArchiveSession.
func (c *Client) RestoreSession(ctx context.Context, sessionID string) error {
	_, err := c.expect(ctx, Request{"req": "restore_session", "session_id": sessionID}, EvOK)
	return err
}

// RenameSession sets a session title. Empty title restores the generated one.
//
// The reply is `ok`, not `session_renamed`, despite the SDK's types suggesting
// otherwise: verified with cmd/verify-mapping against a live bridge. A
// `session_renamed` event is emitted separately on the stream, which is where
// watchers pick up the new display title.
func (c *Client) RenameSession(ctx context.Context, sessionID, title string) error {
	req := Request{"req": "rename_session", "session_id": sessionID}
	if title != "" {
		req["title"] = title
	}
	_, err := c.expect(ctx, req, EvOK)
	return err
}

// ListModels returns the models a session can switch to.
func (c *Client) ListModels(ctx context.Context, sessionID string) (models []string, current string, err error) {
	f, err := c.expect(ctx, Request{"req": "list_models", "session_id": sessionID}, EvModels)
	if err != nil {
		return nil, "", err
	}
	return f.Models, f.Current, nil
}

// SetModel switches the session's model.
func (c *Client) SetModel(ctx context.Context, sessionID, model string) error {
	_, err := c.expect(ctx, Request{"req": "set_model", "session_id": sessionID, "model": model}, EvOK)
	return err
}

// RuntimeInfo is the session's provider/model identity and route catalog.
type RuntimeInfo struct {
	SessionID string
	Provider  string
	Model     string
	Routes    []ModelRouteInfo
}

// GetRuntimeInfo returns runtime identity plus a live health check.
func (c *Client) GetRuntimeInfo(ctx context.Context, sessionID string) (*RuntimeInfo, error) {
	f, err := c.expect(ctx, Request{"req": "get_runtime_info", "session_id": sessionID}, EvRuntimeInfo)
	if err != nil {
		return nil, err
	}
	return &RuntimeInfo{SessionID: f.SessionID, Provider: f.Provider, Model: f.Model, Routes: f.Routes}, nil
}

// RespondToPermission answers a permission_request event.
func (c *Client) RespondToPermission(ctx context.Context, sessionID, requestID, decision string) error {
	_, err := c.expect(ctx, Request{
		"req": "permission_response", "session_id": sessionID,
		"request_id": requestID, "decision": decision,
	}, EvOK)
	return err
}

// SetAPIKey stores a provider credential. jcode persists it; the Manager never
// does, which is why nothing here writes the key anywhere.
//
// Returns whether the provider is configured afterwards, as the bridge reports
// it, rather than assuming the write took.
func (c *Client) SetAPIKey(ctx context.Context, provider, apiKey string) (bool, error) {
	f, err := c.expect(ctx, Request{"req": "set_api_key", "provider": provider, "api_key": apiKey}, EvCredentialUpdated)
	if err != nil {
		return false, err
	}
	return f.Configured, nil
}

// ClearAPIKey removes a provider credential from jcode.
func (c *Client) ClearAPIKey(ctx context.Context, provider string) (bool, error) {
	f, err := c.expect(ctx, Request{"req": "clear_api_key", "provider": provider}, EvCredentialUpdated)
	if err != nil {
		return false, err
	}
	return f.Configured, nil
}

// Ping is a liveness check.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.expect(ctx, Request{"req": "ping"}, EvPong)
	return err
}

/*
 * SearchText finds text in a session's working directory.
 *
 * The session must be attached first: the bridge answers an unattached
 * session with "not attached to session `...`; call attach_session" rather
 * than searching, which is worth knowing because the error names the session
 * and reads like the session is missing.
 *
 * The parameter is "query". Sending "pattern" gets "query must not be empty",
 * an error that describes neither the cause nor the fix.
 *
 * `subdir` scopes the search to a subdirectory, and is optional: empty means
 * the whole working directory. Verified against the running bridge with a
 * query that exists only under backend/, which returns 20 matches unscoped
 * and 0 when scoped to web/src.
 */
func (c *Client) SearchText(ctx context.Context, sessionID, query, subdir string, limit int) ([]TextMatch, error) {
	req := Request{"req": "search_text", "session_id": sessionID, "query": query}
	if limit > 0 {
		req["limit"] = limit
	}
	if subdir != "" {
		req["path"] = subdir
	}
	f, err := c.expect(ctx, req, EvTextMatches)
	if err != nil {
		return nil, err
	}
	// Never nil: an empty result is a normal answer and should encode as [].
	if f.Matches == nil {
		return []TextMatch{}, nil
	}
	return f.Matches, nil
}

// FileContent is a file as the bridge returned it.
type FileContent struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

/*
 * ReadFile reads one file from a session's working directory.
 *
 * The request is "read_file", not "read_text": the latter does not exist, and
 * neither do list_dir or list_files. The bridge advertises a "session_files"
 * capability, which is the name of the capability rather than of any request;
 * the requests it covers are read_file, find_files, search_text and
 * file_status, of which this package uses the first two.
 *
 * Traversal is the bridge's own rule: a path containing ".." is refused there
 * with "path may not contain `..`". Confirmed by attempting it rather than
 * assumed, and not re-implemented here, so there is one rule rather than two
 * that can disagree.
 *
 * maxBytes caps a single read, and 0 leaves the cap to the bridge. The reply
 * sets Truncated when it applies, which is the only reason a viewer can say
 * a file was cut short rather than silently showing part of it as the whole.
 */
func (c *Client) ReadFile(ctx context.Context, sessionID, path string, maxBytes int) (*FileContent, error) {
	req := Request{"req": "read_file", "session_id": sessionID, "path": path}
	if maxBytes > 0 {
		req["max_bytes"] = maxBytes
	}
	f, err := c.expect(ctx, req, EvFileContent)
	if err != nil {
		return nil, err
	}
	return &FileContent{
		Path:      f.Path,
		Content:   f.Content,
		Size:      f.Size,
		Truncated: f.Truncated,
	}, nil
}

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/inbox"
	"github.com/bhargava/equal-work-manager/backend/internal/sessions"
)

/**
 * The outbox: every email waits a few seconds before it goes (Inbox v2, B7,
 * "Undo send"), on the server, so closing the window does not cancel the
 * undo and the undo cannot race the send.
 *
 * Held in memory only: a message is in it for seconds, and one lost to a
 * restart is reported to the person as not sent (they still have the text
 * in the composer's draft). Nothing about it is written to disk.
 */

// undoWindow is how long a send waits for Undo.
var undoWindow = 10 * time.Second

type outboxEntry struct {
	ID     string    `json:"id"`
	Label  string    `json:"label"`
	SendAt time.Time `json:"sendAt"`
	Status string    `json:"status"` // waiting, sent, cancelled, failed
	Error  string    `json:"error,omitempty"`
	send   func(ctx context.Context) error
	timer  *time.Timer
}

type outbox struct {
	mu      sync.Mutex
	entries map[string]*outboxEntry
}

func (s *Server) outboxQueue() *outbox {
	s.outboxOnce.Do(func() { s.outbox = &outbox{entries: map[string]*outboxEntry{}} })
	return s.outbox
}

// queueSend holds a send for the undo window, then runs it.
func (s *Server) queueSend(label string, send func(ctx context.Context) error) *outboxEntry {
	q := s.outboxQueue()
	id, _ := randomURLSafe(12)
	e := &outboxEntry{ID: "out_" + id, Label: label, SendAt: time.Now().Add(undoWindow), Status: "waiting", send: send}
	q.mu.Lock()
	// Old finished entries go.
	for k, v := range q.entries {
		if v.Status != "waiting" && time.Since(v.SendAt) > 10*time.Minute {
			delete(q.entries, k)
		}
	}
	q.entries[e.ID] = e
	e.timer = time.AfterFunc(undoWindow, func() {
		q.mu.Lock()
		if e.Status != "waiting" {
			q.mu.Unlock()
			return
		}
		e.Status = "sending"
		q.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := e.send(ctx)
		q.mu.Lock()
		if err != nil {
			e.Status, e.Error = "failed", err.Error()
		} else {
			e.Status = "sent"
		}
		q.mu.Unlock()
		if s.Bus != nil {
			s.Bus.Emit("outbox.done", "", map[string]string{"id": e.ID, "status": e.Status, "error": e.Error})
		}
	})
	q.mu.Unlock()
	return e
}

// GET /api/v1/outbox/{id}
func (s *Server) handleOutboxGet(w http.ResponseWriter, r *http.Request) {
	q := s.outboxQueue()
	q.mu.Lock()
	e, ok := q.entries[r.PathValue("id")]
	var view outboxEntry
	if ok {
		view = *e
	}
	q.mu.Unlock()
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such send.", nil)
		return
	}
	s.writeJSON(w, http.StatusOK, view)
}

// DELETE /api/v1/outbox/{id}: undo, while it is still waiting.
func (s *Server) handleOutboxUndo(w http.ResponseWriter, r *http.Request) {
	q := s.outboxQueue()
	q.mu.Lock()
	e, ok := q.entries[r.PathValue("id")]
	cancelled := ok && e.Status == "waiting"
	if cancelled {
		e.Status = "cancelled"
		e.timer.Stop()
	}
	q.mu.Unlock()
	if !ok {
		s.fail(w, r, http.StatusNotFound, sessions.CodeInvalidInput, "No such send.", nil)
		return
	}
	if !cancelled {
		s.fail(w, r, http.StatusConflict, sessions.CodeOperationRejected, "Too late: it has already gone.", errors.New(e.Status))
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

// POST /api/v1/inbox/compose {"from","to","cc","bcc","subject","text","html","files"}:
// a new email, held for undo, then sent from that account.
func (s *Server) handleInboxComposeNew(w http.ResponseWriter, r *http.Request) {
	if !s.inboxReady(w, r) {
		return
	}
	var body struct {
		composedMail
		From    string   `json:"from"`
		To      []string `json:"to"`
		Cc      []string `json:"cc"`
		Bcc     []string `json:"bcc"`
		Subject string   `json:"subject"`
		// Now: no undo window (an approved tool call already had its yes).
		Now bool `json:"now"`
	}
	if !s.decodeLimited(w, r, &body, composedLimit) {
		return
	}
	if len(body.To)+len(body.Cc)+len(body.Bcc) > 100 || len(body.Subject) > 1000 || len(body.Text) > 100000 {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, "Too long, or too many recipients.", nil)
		return
	}
	mb, err := body.body()
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	mb.Text = strings.TrimSpace(body.Text)
	m := inbox.NewMail{To: body.To, Cc: body.Cc, Bcc: body.Bcc, Subject: body.Subject, Body: mb}
	if err := m.Check(); err != nil {
		s.fail(w, r, http.StatusBadRequest, sessions.CodeInvalidInput, err.Error(), err)
		return
	}
	from := body.From
	owner := petOwner(userFrom(r.Context()))
	if body.Now {
		if err := s.Inbox.SendNewMail(r.Context(), from, m); err != nil {
			s.fail(w, r, http.StatusBadGateway, sessions.CodeOperationRejected, err.Error(), err)
			return
		}
		s.learnGreeting(r.Context(), owner, append(append([]string{}, body.To...), body.Cc...), mb.Text, time.Now())
		s.writeJSON(w, http.StatusOK, map[string]any{"sent": true})
		return
	}
	e := s.queueSend("To "+strings.Join(body.To, ", "), func(ctx context.Context) error {
		err := s.Inbox.SendNewMail(ctx, from, m)
		// Only once it has really gone out: it can still be undone before that.
		if err == nil {
			s.learnGreeting(ctx, owner, append(append([]string{}, body.To...), body.Cc...), mb.Text, time.Now())
		}
		return err
	})
	s.writeJSON(w, http.StatusAccepted, map[string]any{"outbox": e.ID, "sendAt": e.SendAt, "undoSeconds": int(undoWindow.Seconds())})
}

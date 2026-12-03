package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// MCPClient is something allowed to call the app's tools (internal/mcp).
type MCPClient struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	MaxRisk    string `json:"maxRisk"`
	Builtin    bool   `json:"builtin"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	RevokedAt  string `json:"revokedAt,omitempty"`
}

// MCPApproval is a send held for the person's yes.
type MCPApproval struct {
	ID        string `json:"id"`
	ClientID  string `json:"clientId"`
	Client    string `json:"client,omitempty"`
	Tool      string `json:"tool"`
	Args      string `json:"-"`
	Summary   string `json:"summary"`
	Status    string `json:"status"` // pending, approved, declined, failed, done
	Result    string `json:"result,omitempty"`
	CreatedAt string `json:"createdAt"`
	DecidedAt string `json:"decidedAt,omitempty"`
}

// MCPActivity is one tool call, without its arguments.
type MCPActivity struct {
	Client  string `json:"client"`
	Tool    string `json:"tool"`
	Risk    string `json:"risk"`
	Outcome string `json:"outcome"`
	Ms      int64  `json:"ms"`
	At      string `json:"at"`
}

func nowRFC() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// AddMCPClient registers a client and returns its token (shown once).
func (s *Store) AddMCPClient(ctx context.Context, name, maxRisk string, builtin bool) (MCPClient, string, error) {
	token, err := NewToken()
	if err != nil {
		return MCPClient{}, "", err
	}
	token = "dmcp_" + token
	c := MCPClient{ID: newID("mcpc"), Name: name, MaxRisk: maxRisk, Builtin: builtin, CreatedAt: nowRFC()}
	_, err = s.db.ExecContext(ctx, `INSERT INTO mcp_clients (id, name, token_hash, max_risk, builtin, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, hashToken(token), c.MaxRisk, boolInt(builtin), c.CreatedAt)
	return c, token, err
}

// RotateMCPClientToken gives a client a new token (the old one stops).
func (s *Store) RotateMCPClientToken(ctx context.Context, id string) (string, error) {
	token, err := NewToken()
	if err != nil {
		return "", err
	}
	token = "dmcp_" + token
	res, err := s.db.ExecContext(ctx, `UPDATE mcp_clients SET token_hash = ?, revoked_at = '' WHERE id = ?`, hashToken(token), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", sql.ErrNoRows
	}
	return token, nil
}

// MCPClientByToken finds the live client a token belongs to.
func (s *Store) MCPClientByToken(ctx context.Context, token string) (MCPClient, error) {
	var c MCPClient
	var builtin int
	err := s.db.QueryRowContext(ctx, `SELECT id, name, max_risk, builtin, created_at, last_used_at, revoked_at FROM mcp_clients WHERE token_hash = ? AND revoked_at = ''`,
		hashToken(token)).Scan(&c.ID, &c.Name, &c.MaxRisk, &builtin, &c.CreatedAt, &c.LastUsedAt, &c.RevokedAt)
	c.Builtin = builtin == 1
	return c, err
}

// MCPClientByName finds a client by name (for the built-in ones).
func (s *Store) MCPClientByName(ctx context.Context, name string) (MCPClient, error) {
	var c MCPClient
	var builtin int
	err := s.db.QueryRowContext(ctx, `SELECT id, name, max_risk, builtin, created_at, last_used_at, revoked_at FROM mcp_clients WHERE name = ? ORDER BY created_at LIMIT 1`,
		name).Scan(&c.ID, &c.Name, &c.MaxRisk, &builtin, &c.CreatedAt, &c.LastUsedAt, &c.RevokedAt)
	c.Builtin = builtin == 1
	return c, err
}

// MCPClients lists every client, live and revoked.
func (s *Store) MCPClients(ctx context.Context) ([]MCPClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, max_risk, builtin, created_at, last_used_at, revoked_at FROM mcp_clients ORDER BY builtin DESC, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPClient
	for rows.Next() {
		var c MCPClient
		var builtin int
		if err := rows.Scan(&c.ID, &c.Name, &c.MaxRisk, &builtin, &c.CreatedAt, &c.LastUsedAt, &c.RevokedAt); err != nil {
			return nil, err
		}
		c.Builtin = builtin == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetMCPClientRisk changes how far a client may go.
func (s *Store) SetMCPClientRisk(ctx context.Context, id, maxRisk string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mcp_clients SET max_risk = ? WHERE id = ?`, maxRisk, id)
	return err
}

// RevokeMCPClient stops a client's token working.
func (s *Store) RevokeMCPClient(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mcp_clients SET revoked_at = ? WHERE id = ? AND revoked_at = ''`, nowRFC(), id)
	return err
}

// TouchMCPClient records that a client was just used.
func (s *Store) TouchMCPClient(ctx context.Context, id string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE mcp_clients SET last_used_at = ? WHERE id = ?`, nowRFC(), id)
}

// AddMCPApproval holds a send for the person's yes.
func (s *Store) AddMCPApproval(ctx context.Context, clientID, tool, args, summary string) (MCPApproval, error) {
	a := MCPApproval{ID: newID("appr"), ClientID: clientID, Tool: tool, Args: args, Summary: summary, Status: "pending", CreatedAt: nowRFC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO mcp_approvals (id, client_id, tool, args, summary, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ClientID, a.Tool, seal(a.Args), seal(a.Summary), a.Status, a.CreatedAt)
	return a, err
}

// MCPApproval reads one held send.
func (s *Store) MCPApproval(ctx context.Context, id string) (MCPApproval, error) {
	var a MCPApproval
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.client_id, COALESCE(c.name, ''), a.tool, a.args, a.summary, a.status, a.result, a.created_at, a.decided_at
		FROM mcp_approvals a LEFT JOIN mcp_clients c ON c.id = a.client_id WHERE a.id = ?`, id).
		Scan(&a.ID, &a.ClientID, &a.Client, &a.Tool, &a.Args, &a.Summary, &a.Status, &a.Result, &a.CreatedAt, &a.DecidedAt)
	a.Args, a.Summary, a.Result = open(a.Args), open(a.Summary), open(a.Result)
	return a, err
}

// MCPApprovals lists held sends: pending ones, and the last decided few.
func (s *Store) MCPApprovals(ctx context.Context, limit int) ([]MCPApproval, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.client_id, COALESCE(c.name, ''), a.tool, a.summary, a.status, a.result, a.created_at, a.decided_at
		FROM mcp_approvals a LEFT JOIN mcp_clients c ON c.id = a.client_id
		ORDER BY a.status = 'pending' DESC, a.created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPApproval
	for rows.Next() {
		var a MCPApproval
		if err := rows.Scan(&a.ID, &a.ClientID, &a.Client, &a.Tool, &a.Summary, &a.Status, &a.Result, &a.CreatedAt, &a.DecidedAt); err != nil {
			return nil, err
		}
		a.Summary, a.Result = open(a.Summary), open(a.Result)
		out = append(out, a)
	}
	return out, rows.Err()
}

// ErrNotPending is a decision on something already decided.
var ErrNotPending = errors.New("already decided")

// ClaimMCPApproval moves a pending approval to approved or declined, once.
func (s *Store) ClaimMCPApproval(ctx context.Context, id, status string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE mcp_approvals SET status = ?, decided_at = ? WHERE id = ? AND status = 'pending'`, status, nowRFC(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotPending
	}
	return nil
}

// FinishMCPApproval records how a held send ended, and drops its arguments
// (the message text) now that it is decided.
func (s *Store) FinishMCPApproval(ctx context.Context, id, status, result string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mcp_approvals SET status = ?, result = ?, args = '' WHERE id = ?`, status, seal(result), id)
	return err
}

// AddMCPActivity records one call (never its arguments).
func (s *Store) AddMCPActivity(ctx context.Context, clientID, tool, risk, outcome string, ms int64) {
	_, _ = s.db.ExecContext(ctx, `INSERT INTO mcp_activity (client_id, tool, risk, outcome, ms, at) VALUES (?, ?, ?, ?, ?, ?)`,
		clientID, tool, risk, outcome, ms, nowRFC())
}

// MCPActivityLog lists recent calls, newest first.
func (s *Store) MCPActivityLog(ctx context.Context, limit int) ([]MCPActivity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT COALESCE(c.name, a.client_id), a.tool, a.risk, a.outcome, a.ms, a.at
		FROM mcp_activity a LEFT JOIN mcp_clients c ON c.id = a.client_id ORDER BY a.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPActivity
	for rows.Next() {
		var a MCPActivity
		if err := rows.Scan(&a.Client, &a.Tool, &a.Risk, &a.Outcome, &a.Ms, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

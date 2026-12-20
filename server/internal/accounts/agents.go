package accounts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Account kinds. The kind is fixed when the account is created.
const (
	KindHuman = "human"
	KindAgent = "agent"
)

// AgentTokenPrefix starts every agent token, so a leaked one is easy to
// recognise and a session token is never mistaken for one.
const AgentTokenPrefix = "opa_"

// Limits of agents.
const (
	MaxAgentDescription = 280
	MaxAgentTokenName   = 64
	MaxTokensPerAgent   = 10
	tokenTouchEvery     = time.Minute
)

// Errors of agents.
var (
	ErrAgent          = errors.New("not possible for an agent account")
	ErrNotAgent       = errors.New("not an agent account")
	ErrBadOwner       = errors.New("owner must be an enabled human account")
	ErrBadDescription = errors.New("description must be at most 280 characters")
	ErrBadTokenName   = errors.New("token name must be 1 to 64 characters")
	ErrTooManyTokens  = errors.New("too many tokens for this agent")
)

// refuseAgent returns ErrAgent when userID is an agent (things only humans
// may have: a password, admin rights).
func (s *Service) refuseAgent(ctx context.Context, userID string) error {
	var kind string
	err := s.db.QueryRowContext(ctx, `SELECT kind FROM users WHERE id = ?`, userID).Scan(&kind)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case kind == KindAgent:
		return ErrAgent
	}
	return nil
}

// NewAgent holds the fields for CreateAgent.
type NewAgent struct {
	Username    string
	DisplayName string
	OwnerID     string
	Description string
}

// CreateAgent creates an agent account owned by a human. Agents have no
// password, no passkeys and no admin rights: they only play through agent
// tokens.
func (s *Service) CreateAgent(ctx context.Context, n NewAgent) (*User, error) {
	desc := strings.TrimSpace(n.Description)
	if utf8.RuneCountInString(desc) > MaxAgentDescription || !utf8.ValidString(desc) {
		return nil, ErrBadDescription
	}
	owner, err := s.UserByID(ctx, n.OwnerID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrBadOwner
	}
	if err != nil {
		return nil, err
	}
	if owner.IsAgent() || owner.Disabled() {
		return nil, ErrBadOwner
	}
	u, err := s.prepareUser(NewUser{Username: n.Username, DisplayName: n.DisplayName})
	if err != nil {
		return nil, err
	}
	u.Kind, u.OwnerID, u.Description = KindAgent, owner.ID, desc
	if err := s.insertUser(ctx, s.db, u); err != nil {
		return nil, err
	}
	return u, nil
}

// ListAgents returns the agents of one owner, or of every owner when
// ownerID is empty, ordered by username.
func (s *Service) ListAgents(ctx context.Context, ownerID string) ([]User, error) {
	q := `SELECT ` + userCols + ` FROM users WHERE kind = 'agent'`
	args := []any{}
	if ownerID != "" {
		q += ` AND owner_id = ?`
		args = append(args, ownerID)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY username_key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// AgentOf returns agent id when ownerID owns it (any owner when ownerID is
// empty). Anything else is ErrNotFound, so owners cannot probe other agents.
func (s *Service) AgentOf(ctx context.Context, id, ownerID string) (*User, error) {
	u, err := s.UserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !u.IsAgent() || (ownerID != "" && u.OwnerID != ownerID) {
		return nil, ErrNotFound
	}
	return u, nil
}

// AgentToken is one API token of an agent. The token itself is shown once.
type AgentToken struct {
	ID         string     `json:"id"`
	AgentID    string     `json:"agent_id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// CreateAgentToken issues a new token for an agent and returns it (shown
// once) with its record.
func (s *Service) CreateAgentToken(ctx context.Context, agentID, name string) (string, *AgentToken, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxAgentTokenName || !utf8.ValidString(name) {
		return "", nil, ErrBadTokenName
	}
	if _, err := s.AgentOf(ctx, agentID, ""); err != nil {
		return "", nil, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_tokens WHERE user_id = ?`, agentID).Scan(&count); err != nil {
		return "", nil, err
	}
	if count >= MaxTokensPerAgent {
		return "", nil, ErrTooManyTokens
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := AgentTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	now := s.now().UTC().Truncate(time.Millisecond)
	t := &AgentToken{ID: NewID(), AgentID: agentID, Name: name, CreatedAt: now}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO agent_tokens (id, user_id, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, agentID, name, hashToken(token), now.UnixMilli()); err != nil {
		return "", nil, fmt.Errorf("accounts: create agent token: %w", err)
	}
	return token, t, nil
}

// ListAgentTokens returns an agent's tokens, newest first.
func (s *Service) ListAgentTokens(ctx context.Context, agentID string) ([]AgentToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at, last_used_at FROM agent_tokens
		WHERE user_id = ? ORDER BY created_at DESC, id`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentToken{}
	for rows.Next() {
		t := AgentToken{AgentID: agentID}
		var created int64
		var used sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &created, &used); err != nil {
			return nil, err
		}
		t.CreatedAt = time.UnixMilli(created).UTC()
		if used.Valid {
			u := time.UnixMilli(used.Int64).UTC()
			t.LastUsedAt = &u
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAgentToken deletes one token of an agent; it stops working at once.
func (s *Service) RevokeAgentToken(ctx context.Context, agentID, tokenID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM agent_tokens WHERE id = ? AND user_id = ?`, tokenID, agentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AgentTokenUser resolves an agent token to its agent. Unknown tokens,
// disabled agents and agents whose owner is disabled or gone all return
// ErrNotFound. Session tokens never resolve here, and agent tokens never
// resolve as sessions: the two live in separate tables.
func (s *Service) AgentTokenUser(ctx context.Context, token string) (*AgentToken, *User, error) {
	if !strings.HasPrefix(token, AgentTokenPrefix) || len(token) > 128 {
		return nil, nil, ErrNotFound
	}
	var t AgentToken
	var created int64
	var used sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT id, user_id, name, created_at, last_used_at FROM agent_tokens WHERE token_hash = ?`,
		hashToken(token)).Scan(&t.ID, &t.AgentID, &t.Name, &created, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	u, err := s.UserByID(ctx, t.AgentID)
	if err != nil {
		return nil, nil, err
	}
	if !u.IsAgent() || u.Disabled() {
		return nil, nil, ErrNotFound
	}
	owner, err := s.UserByID(ctx, u.OwnerID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if owner.Disabled() {
		return nil, nil, ErrNotFound
	}
	now := s.now()
	if !used.Valid || now.UnixMilli()-used.Int64 >= tokenTouchEvery.Milliseconds() {
		used = sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
		if _, err := s.db.ExecContext(ctx, `UPDATE agent_tokens SET last_used_at = ? WHERE id = ?`, used.Int64, t.ID); err != nil {
			return nil, nil, err
		}
	}
	t.CreatedAt = time.UnixMilli(created).UTC()
	lu := time.UnixMilli(used.Int64).UTC()
	t.LastUsedAt = &lu
	return &t, u, nil
}

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/oxisoft/oxipoker/server/internal/accounts"
)

// Agent API limits.
const (
	agentRate      = 10               // requests per second per token, sustained
	agentBurst     = 20               // requests in a burst
	agentChatBurst = 5                // chat lines ...
	agentChatEvery = 10 * time.Second // ... per window
	// MaxAgentWait is the longest wait long-poll.
	MaxAgentWait     = 25 * time.Second
	defaultAgentWait = 20 * time.Second
)

type agentKey struct{}

type agentAuth struct {
	user  *accounts.User
	token *accounts.AgentToken
}

func currentAgent(r *http.Request) *accounts.User {
	a, _ := r.Context().Value(agentKey{}).(*agentAuth)
	if a == nil {
		return nil
	}
	return a.user
}

// agentLimiter is a token bucket per agent token, plus a chat window per agent.
type agentLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	chat    map[string][]time.Time
	now     func() time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newAgentLimiter() *agentLimiter {
	return &agentLimiter{buckets: map[string]*bucket{}, chat: map[string][]time.Time{}, now: time.Now}
}

func (l *agentLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) > 10000 {
			clear(l.buckets)
		}
		b = &bucket{tokens: agentBurst, at: now}
		l.buckets[key] = b
	}
	b.tokens = min(agentBurst, b.tokens+now.Sub(b.at).Seconds()*agentRate)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *agentLimiter) allowChat(user string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.chat[user][:0]
	for _, at := range l.chat[user] {
		if now.Sub(at) < agentChatEvery {
			recent = append(recent, at)
		}
	}
	if len(recent) >= agentChatBurst {
		l.chat[user] = recent
		return false
	}
	l.chat[user] = append(recent, now)
	return true
}

// agentsOn reports the server setting; errors count as off.
func (g *gameAPI) agentsOn(ctx context.Context) bool {
	s, err := g.settings(ctx)
	return err == nil && s.Agents
}

// agentAdminRoutes are for signed-in humans: admins manage agents, owners see
// and revoke their agents' tokens.
func (g *gameAPI) agentAdminRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/admin/agents", g.adminListAgents)
		r.Post("/admin/agents", g.adminCreateAgent)
		r.Get("/admin/agents/{id}/tokens", g.listAgentTokens)
		r.Post("/admin/agents/{id}/tokens", g.createAgentToken)
		r.Delete("/admin/agents/{id}/tokens/{tid}", g.revokeAgentToken)
	})
	r.Get("/me/agents", g.ownAgents)
	r.Get("/me/agents/{id}/tokens", g.listAgentTokens)
	r.Delete("/me/agents/{id}/tokens/{tid}", g.revokeAgentToken)
}

// agentRoutes are the API for agent tokens only, mounted at /api/v1/agent.
func (g *gameAPI) agentRoutes(r chi.Router) {
	r.Use(g.agentAuthenticate)
	r.Mount("/", g.agentMux)
}

// agentHandlers serves the agent API behind agentAuthenticate; the MCP tools
// call the same handlers.
func (g *gameAPI) agentHandlers() chi.Router {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { writeError(w, http.StatusNotFound, "not_found") })
	r.With(middleware.Timeout(MaxAgentWait+5*time.Second)).Get("/tables/{id}/wait", g.agentWait)
	r.Group(func(r chi.Router) {
		r.Use(middleware.Timeout(30 * time.Second))
		r.Get("/me", g.agentMe)
		r.Get("/tables", g.agentTables)
		r.Get("/tables/{id}", g.agentTable)
		r.Post("/tables/{id}/sit", g.agentSit)
		r.Post("/tables/{id}/leave", g.agentLeave)
		r.Post("/tables/{id}/back", g.agentBack)
		r.Post("/tables/{id}/act", g.agentAct)
		r.Get("/tables/{id}/chat", g.agentChat)
		r.Post("/tables/{id}/chat", g.agentSay)
	})
	return r
}

// agentAuthenticate accepts agent tokens only. With agents off for the
// server every request gets 403, before the token is even looked at.
func (g *gameAPI) agentAuthenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !g.agentsOn(r.Context()) {
			writeError(w, http.StatusForbidden, "agents_off")
			return
		}
		tok, u, err := g.acc.AgentTokenUser(r.Context(), bearer(r))
		switch {
		case errors.Is(err, accounts.ErrNotFound):
			writeError(w, http.StatusUnauthorized, "unauthenticated")
			return
		case err != nil:
			writeError(w, http.StatusInternalServerError, "internal")
			return
		}
		if !g.agentLimit.allow(tok.ID) {
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "rate_limited")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agentKey{}, &agentAuth{user: u, token: tok})))
	})
}

func (g *gameAPI) agentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, accounts.ErrBadOwner), errors.Is(err, accounts.ErrBadDescription),
		errors.Is(err, accounts.ErrBadTokenName), errors.Is(err, accounts.ErrBadUsername),
		errors.Is(err, accounts.ErrBadDisplayName):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request", "detail": err.Error()})
	case errors.Is(err, accounts.ErrUsernameTaken):
		writeError(w, http.StatusConflict, "username_taken")
	case errors.Is(err, accounts.ErrTooManyTokens):
		writeError(w, http.StatusConflict, "too_many_tokens")
	default:
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

func (g *gameAPI) adminListAgents(w http.ResponseWriter, r *http.Request) {
	as, err := g.acc.ListAgents(r.Context(), "")
	if err != nil {
		g.agentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": as, "enabled": g.agentsOn(r.Context())})
}

func (g *gameAPI) adminCreateAgent(w http.ResponseWriter, r *http.Request) {
	if !g.agentsOn(r.Context()) {
		writeError(w, http.StatusForbidden, "agents_off")
		return
	}
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Owner       string `json:"owner"` // user id of a human
		Description string `json:"description"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	u, err := g.acc.CreateAgent(r.Context(), accounts.NewAgent{Username: req.Username, DisplayName: req.DisplayName,
		OwnerID: req.Owner, Description: req.Description})
	if err != nil {
		g.agentError(w, err)
		return
	}
	g.audit(r, currentUser(r), "agent.create", u.ID, map[string]any{"username": u.Username, "owner": u.OwnerID})
	writeJSON(w, http.StatusCreated, u)
}

// agentFor returns the agent of the URL for the caller: any agent for an
// admin route, only own agents on /me routes.
func (g *gameAPI) agentFor(r *http.Request) (*accounts.User, error) {
	owner := currentUser(r).ID
	if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
		owner = ""
	}
	return g.acc.AgentOf(r.Context(), chi.URLParam(r, "id"), owner)
}

func (g *gameAPI) ownAgents(w http.ResponseWriter, r *http.Request) {
	as, err := g.acc.ListAgents(r.Context(), currentUser(r).ID)
	if err != nil {
		g.agentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": as})
}

func (g *gameAPI) listAgentTokens(w http.ResponseWriter, r *http.Request) {
	ag, err := g.agentFor(r)
	if err != nil {
		g.agentError(w, err)
		return
	}
	ts, err := g.acc.ListAgentTokens(r.Context(), ag.ID)
	if err != nil {
		g.agentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": ts})
}

func (g *gameAPI) createAgentToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	ag, err := g.agentFor(r)
	if err != nil {
		g.agentError(w, err)
		return
	}
	token, t, err := g.acc.CreateAgentToken(r.Context(), ag.ID, req.Name)
	if err != nil {
		g.agentError(w, err)
		return
	}
	g.audit(r, currentUser(r), "agent.token_create", ag.ID, map[string]any{"token": t.ID, "name": t.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "record": t})
}

func (g *gameAPI) revokeAgentToken(w http.ResponseWriter, r *http.Request) {
	ag, err := g.agentFor(r)
	if err != nil {
		g.agentError(w, err)
		return
	}
	tid := chi.URLParam(r, "tid")
	if err := g.acc.RevokeAgentToken(r.Context(), ag.ID, tid); err != nil {
		g.agentError(w, err)
		return
	}
	g.audit(r, currentUser(r), "agent.token_revoke", ag.ID, map[string]any{"token": tid})
	w.WriteHeader(http.StatusNoContent)
}

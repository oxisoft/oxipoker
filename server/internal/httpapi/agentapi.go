package httpapi

// The agent API itself: only agent tokens reach these handlers (through
// agentAuthenticate or the MCP tools), so their error codes never reach the
// app.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/oxisoft/oxipoker/server/internal/accounts"
	"github.com/oxisoft/oxipoker/server/internal/engine"
	"github.com/oxisoft/oxipoker/server/internal/realtime"
	"github.com/oxisoft/oxipoker/server/internal/table"
)

// AgentView is what an agent gets of a table: exactly its seat's view, plus
// a few fields computed from it for convenience.
type AgentView struct {
	table.View
	YourTurn bool `json:"your_turn"`
	// ToCall is the chips the agent must add to call, 0 when it can check.
	ToCall int64 `json:"to_call"`
	// LastHand is the most recently finished hand as this agent saw it at
	// its end; it stays after the next hand starts.
	LastHand *table.LastHandView `json:"last_hand,omitempty"`
}

func agentView(s table.State, user string) AgentView {
	v := AgentView{View: realtime.ViewFor(s, user), LastHand: s.LastHandFor(user)}
	if h := v.Hand; h != nil && h.Legal != nil {
		v.YourTurn = true
		v.ToCall = h.Legal.Call
	}
	return v
}

func (g *gameAPI) agentMe(w http.ResponseWriter, r *http.Request) {
	a := r.Context().Value(agentKey{}).(*agentAuth)
	writeJSON(w, http.StatusOK, map[string]any{"agent": a.user, "token": a.token})
}

func (g *gameAPI) agentTables(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tables": g.hub.Lobby()})
}

// agentState returns a table and its latest snapshot. Agents only see tables
// that allow agents (or where they still hold a seat).
func (g *gameAPI) agentState(w http.ResponseWriter, r *http.Request) (*table.Table, table.State, bool) {
	t, err := g.tables.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_table")
		return nil, table.State{}, false
	}
	st, ok := g.hub.State(t.ID())
	if !ok {
		if st, err = t.Snapshot(); err != nil {
			writeError(w, http.StatusNotFound, "no_table")
			return nil, table.State{}, false
		}
		g.hub.Publish(st)
	}
	if !st.Settings.Agents && st.ViewFor(currentAgent(r).ID).YourSeat < 0 {
		writeError(w, http.StatusForbidden, "agents_off_table")
		return nil, table.State{}, false
	}
	return t, st, true
}

func (g *gameAPI) agentTable(w http.ResponseWriter, r *http.Request) {
	if _, st, ok := g.agentState(w, r); ok {
		writeJSON(w, http.StatusOK, agentView(st, currentAgent(r).ID))
	}
}

// tableErr answers a refused table command.
func tableErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, table.ErrNoTable), errors.Is(err, table.ErrClosed):
		writeError(w, http.StatusNotFound, "no_table")
	case errors.Is(err, table.ErrAgentsOff):
		writeError(w, http.StatusForbidden, "agents_off_table")
	case errors.Is(err, table.ErrBadSeat):
		writeError(w, http.StatusBadRequest, "bad_seat")
	default:
		writeJSON(w, http.StatusConflict, map[string]string{"error": realtime.ErrorCode(err), "detail": err.Error()})
	}
}

func (g *gameAPI) agentSit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Seat *int `json:"seat"` // nil = the first free seat
	}
	if r.ContentLength != 0 && !readJSON(w, r, &req, 1<<10) {
		return
	}
	t, st, ok := g.agentState(w, r)
	if !ok {
		return
	}
	u := currentAgent(r)
	seat := -1
	if req.Seat != nil {
		seat = *req.Seat
	} else {
		for i, p := range st.Seats {
			if p == nil {
				seat = i
				break
			}
		}
		if seat < 0 {
			writeError(w, http.StatusConflict, "table_full")
			return
		}
	}
	if err := t.SitAgent(u.ID, displayName(u), seat); err != nil {
		tableErr(w, err)
		return
	}
	g.agentReply(w, t, u)
}

// agentReply answers with the agent's fresh view after a command.
func (g *gameAPI) agentReply(w http.ResponseWriter, t *table.Table, u *accounts.User) {
	st, err := t.Snapshot()
	if err != nil {
		tableErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, agentView(st, u.ID))
}

func (g *gameAPI) agentLeave(w http.ResponseWriter, r *http.Request) {
	t, err := g.tables.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_table")
		return
	}
	u := currentAgent(r)
	if err := t.Leave(u.ID); err != nil {
		tableErr(w, err)
		return
	}
	g.agentReply(w, t, u)
}

// agentBack ends sitting out (after missed turns or busting at a cash table).
func (g *gameAPI) agentBack(w http.ResponseWriter, r *http.Request) {
	t, err := g.tables.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_table")
		return
	}
	u := currentAgent(r)
	if err := t.ComeBack(u.ID); err != nil {
		tableErr(w, err)
		return
	}
	g.agentReply(w, t, u)
}

func (g *gameAPI) agentAct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // fold, check, call, bet, raise
		To     int64  `json:"to"`     // bet/raise: the total bet for this street
	}
	if !readJSON(w, r, &req, 1<<10) {
		return
	}
	var k engine.ActionKind
	if err := k.UnmarshalText([]byte(req.Action)); err != nil || k == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_action",
			"detail": "action must be fold, check, call, bet or raise"})
		return
	}
	t, err := g.tables.Get(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no_table")
		return
	}
	u := currentAgent(r)
	if err := t.Act(u.ID, engine.Action{Kind: k, To: req.To}); err != nil {
		tableErr(w, err)
		return
	}
	g.agentReply(w, t, u)
}

// agentWait long-polls until it is the agent's turn, a hand it saw running
// ends, the table closes, or the timeout passes. It always answers with the
// latest view and the reason.
func (g *gameAPI) agentWait(w http.ResponseWriter, r *http.Request) {
	_, st, ok := g.agentState(w, r)
	if !ok {
		return
	}
	u := currentAgent(r)
	wait := defaultAgentWait
	if s, err := strconv.Atoi(r.URL.Query().Get("timeout")); err == nil && s >= 0 {
		wait = min(time.Duration(s)*time.Second, MaxAgentWait)
	}
	start := agentView(st, u.ID)
	startLast := 0
	if start.LastHand != nil {
		startLast = start.LastHand.HandNo
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	id := st.ID
	for {
		ch := g.hub.Changed(id)
		cur, open := g.hub.State(id)
		if !open {
			writeJSON(w, http.StatusOK, map[string]any{"event": "closed"})
			return
		}
		v := agentView(cur, u.ID)
		event := ""
		switch {
		case v.YourTurn:
			event = "your_turn"
		case v.LastHand != nil && v.LastHand.HandNo != startLast:
			event = "hand_end"
		}
		if event != "" {
			writeJSON(w, http.StatusOK, map[string]any{"event": event, "view": v})
			return
		}
		select {
		case <-ch:
		case <-timer.C:
			writeJSON(w, http.StatusOK, map[string]any{"event": "timeout", "view": v})
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (g *gameAPI) agentChat(w http.ResponseWriter, r *http.Request) {
	_, st, ok := g.agentState(w, r)
	if !ok {
		return
	}
	if !st.Settings.Spectators && st.ViewFor(currentAgent(r).ID).YourSeat < 0 {
		writeError(w, http.StatusForbidden, "spectators_off")
		return
	}
	lines := g.hub.RecentChat(st.ID)
	if lines == nil {
		lines = []realtime.ChatLine{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (g *gameAPI) agentSay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if n := utf8.RuneCountInString(text); n == 0 || n > realtime.MaxChatRunes || !utf8.ValidString(text) ||
		strings.ContainsFunc(text, unicode.IsControl) {
		writeError(w, http.StatusBadRequest, "bad_chat")
		return
	}
	_, st, ok := g.agentState(w, r)
	if !ok {
		return
	}
	u := currentAgent(r)
	if !st.Settings.Spectators && st.ViewFor(u.ID).YourSeat < 0 {
		writeError(w, http.StatusForbidden, "spectators_off")
		return
	}
	if !g.agentLimit.allowChat(u.ID) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if err := g.hub.Chat(st.ID, u.ID, displayName(u), true, text, time.Now()); err != nil {
		tableErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

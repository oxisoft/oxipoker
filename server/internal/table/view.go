package table

import (
	"time"

	"github.com/oxisoft/oxipoker/server/internal/engine"
)

// View is what one viewer may see of a table. It is built on the server for
// each viewer: the viewer's own hole cards, the cards shown at showdown, and
// nothing else hidden.
type View struct {
	ID       string      `json:"id"`
	Version  uint64      `json:"version"`
	Settings Settings    `json:"settings"`
	Host     string      `json:"host"`
	YourSeat int         `json:"your_seat"` // -1 for spectators
	Seats    []*SeatView `json:"seats"`     // index = seat number, nil = empty
	HandNo   int         `json:"hand_no"`
	Hand     *HandView   `json:"hand,omitempty"`
	Closed   bool        `json:"closed,omitempty"`
	Sng      *Sng        `json:"sng,omitempty"` // level, clock and places of a sit-and-go
}

// SeatView is one occupied seat.
type SeatView struct {
	User       string        `json:"user"`
	Name       string        `json:"name"`
	Stack      int64         `json:"stack"`
	SittingOut bool          `json:"sitting_out,omitempty"`
	Agent      bool          `json:"agent,omitempty"` // an AI agent: labelled for every viewer
	InHand     bool          `json:"in_hand,omitempty"`
	Folded     bool          `json:"folded,omitempty"`
	AllIn      bool          `json:"all_in,omitempty"`
	Bet        int64         `json:"bet,omitempty"`
	HasCards   bool          `json:"has_cards,omitempty"` // face down for others
	Cards      []engine.Card `json:"cards,omitempty"`     // own cards, or shown at showdown
}

// HandView is the running (or just finished) hand.
type HandView struct {
	Street     string             `json:"street"`
	Board      []engine.Card      `json:"board"`
	Pots       []engine.Pot       `json:"pots"`
	Button     int                `json:"button"`
	SB         int                `json:"sb"`
	BB         int                `json:"bb"`
	ToAct      int                `json:"to_act"` // -1 = nobody
	Deadline   time.Time          `json:"deadline,omitzero"`
	CurrentBet int64              `json:"current_bet"`
	Legal      *engine.Legal      `json:"legal,omitempty"` // only for the player to act
	Events     []engine.Event     `json:"events"`
	Results    []engine.PotResult `json:"results,omitempty"`
	Done       bool               `json:"done,omitempty"`
}

// ViewFor builds the view of user (a spectator when not seated).
func (s State) ViewFor(user string) View {
	v := View{ID: s.ID, Version: s.Version, Settings: s.Settings, Host: s.Host, YourSeat: -1,
		Seats: make([]*SeatView, len(s.Seats)), HandNo: s.HandNo, Closed: s.Closed, Sng: s.Sng.clone()}
	for i, p := range s.Seats {
		if p == nil {
			continue
		}
		if p.User == user {
			v.YourSeat = i
		}
		v.Seats[i] = &SeatView{User: p.User, Name: p.Name, Stack: p.Stack, SittingOut: p.SittingOut, Agent: p.Agent}
	}
	h := s.Hand
	if h == nil || s.Pos == nil {
		return v
	}
	shown := map[int][]engine.Card{}
	var events []engine.Event
	for _, e := range h.Events() {
		switch e.Kind {
		case engine.EvHole:
			if e.Seat != v.YourSeat {
				continue // another player's cards: never sent
			}
		case engine.EvShow:
			shown[e.Seat] = e.Cards
		}
		events = append(events, e)
	}
	for _, p := range h.Players() {
		sv := v.Seats[p.Seat]
		if sv == nil || sv.User != s.userOf(p.Seat) {
			continue // seat changed hands after its player left
		}
		sv.InHand, sv.Folded, sv.AllIn, sv.Bet = true, p.Folded, p.AllIn, p.Bet
		sv.Stack = p.Stack
		sv.HasCards = !p.Folded
		switch {
		case p.Seat == v.YourSeat:
			sv.Cards = p.Hole
		case shown[p.Seat] != nil:
			sv.Cards = shown[p.Seat]
		}
	}
	hv := &HandView{Street: h.Street().String(), Board: h.Board(), Pots: h.Pots(), Button: s.Pos.Button,
		SB: s.Pos.SB, BB: s.Pos.BB, ToAct: h.ToAct(), Deadline: s.Deadline, CurrentBet: h.CurrentBet(),
		Events: events, Results: h.Results(), Done: h.Done()}
	if s.Pos.SBDead {
		hv.SB = -1
	}
	if l, ok := h.Legal(); ok && l.Seat == v.YourSeat && v.YourSeat >= 0 {
		hv.Legal = &l
	}
	v.Hand = hv
	return v
}

// LastHandView is a viewer's view of the most recently finished hand: what
// the viewer saw at its end, nothing more.
type LastHandView struct {
	HandNo   int                `json:"hand_no"`
	YourSeat int                `json:"your_seat"` // -1 when the viewer was not dealt in
	Board    []engine.Card      `json:"board"`
	Button   int                `json:"button"`
	SB       int                `json:"sb"`
	BB       int                `json:"bb"`
	Players  []LastHandPlayer   `json:"players"`
	Events   []engine.Event     `json:"events"`
	Results  []engine.PotResult `json:"results"`
}

// LastHandPlayer is one player dealt into the last hand.
type LastHandPlayer struct {
	Seat   int           `json:"seat"`
	User   string        `json:"user"`
	Stack  int64         `json:"stack"` // after the hand
	Folded bool          `json:"folded,omitempty"`
	Cards  []engine.Card `json:"cards,omitempty"` // own cards, or shown at showdown
}

// LastHandFor builds user's view of the last finished hand, nil when none.
func (s State) LastHandFor(user string) *LastHandView {
	l := s.Last
	if l == nil || l.Hand == nil {
		return nil
	}
	v := &LastHandView{HandNo: l.No, YourSeat: -1, Board: l.Hand.Board(), Button: l.Pos.Button,
		SB: l.Pos.SB, BB: l.Pos.BB, Players: []LastHandPlayer{}, Events: []engine.Event{}, Results: l.Hand.Results()}
	if l.Pos.SBDead {
		v.SB = -1
	}
	for seat, u := range l.Users {
		if u == user {
			v.YourSeat = seat
		}
	}
	shown := map[int][]engine.Card{}
	for _, e := range l.Hand.Events() {
		switch e.Kind {
		case engine.EvHole:
			if e.Seat != v.YourSeat || v.YourSeat < 0 {
				continue // another player's cards: never sent
			}
		case engine.EvShow:
			shown[e.Seat] = e.Cards
		}
		v.Events = append(v.Events, e)
	}
	for _, p := range l.Hand.Players() {
		lp := LastHandPlayer{Seat: p.Seat, User: l.Users[p.Seat], Stack: p.Stack, Folded: p.Folded}
		switch {
		case p.Seat == v.YourSeat:
			lp.Cards = p.Hole
		case shown[p.Seat] != nil:
			lp.Cards = shown[p.Seat]
		}
		v.Players = append(v.Players, lp)
	}
	if v.Results == nil {
		v.Results = []engine.PotResult{}
	}
	return v
}

// userOf is the user dealt into seat in the current hand.
func (s State) userOf(seat int) string {
	if s.HandUsers == nil {
		return ""
	}
	return s.HandUsers[seat]
}

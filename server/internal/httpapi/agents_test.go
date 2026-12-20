package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/oxisoft/oxipoker/server/internal/accounts"
)

// agentRaw does one agent API request and returns status and raw body.
func agentRaw(t *testing.T, ts *testServer, method, path, token string, body any) (int, []byte) {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	rq, _ := http.NewRequest(method, ts.URL+path, rd)
	if token != "" {
		rq.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, b
}

func userID(t *testing.T, ts *testServer, name string) string {
	t.Helper()
	u, err := ts.acc.UserByUsername(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// newAgentWithToken creates an agent owned by owner and returns its id and token.
func newAgentWithToken(t *testing.T, ts *testServer, admin, username, owner string) (string, string) {
	t.Helper()
	res, out := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents", token: admin,
		body: map[string]string{"username": username, "owner": userID(t, ts, owner), "description": "test bot"}})
	if res.StatusCode != 201 || out["kind"] != "agent" {
		t.Fatalf("create agent %s: %d %v", username, res.StatusCode, out)
	}
	id := out["id"].(string)
	res, out = ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents/" + id + "/tokens", token: admin,
		body: map[string]string{"name": "main"}})
	if res.StatusCode != 201 || !strings.HasPrefix(out["token"].(string), accounts.AgentTokenPrefix) {
		t.Fatalf("create token: %d %v", res.StatusCode, out)
	}
	return id, out["token"].(string)
}

func TestAgentsOffByDefault(t *testing.T) {
	ts := newGameServer(t)
	alex := signinAs(t, ts, "alex", "long enough pw")
	if res, out := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents", token: alex,
		body: map[string]string{"username": "robo", "owner": userID(t, ts, "bob")}}); res.StatusCode != 403 || out["error"] != "agents_off" {
		t.Fatalf("create with agents off: %d %v", res.StatusCode, out)
	}
	if code, body := agentRaw(t, ts, "GET", "/api/v1/agent/me", "opa_whatever", nil); code != 403 || !strings.Contains(string(body), "agents_off") {
		t.Fatalf("agent API with agents off: %d %s", code, body)
	}
	body := tableBody("T")
	body["agents"] = true
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: body}); res.StatusCode != 400 {
		t.Fatalf("table allowing agents on a server without agents: %d", res.StatusCode)
	}
	// Health tells the app whether to offer "Allow AI agents" at all.
	if _, out := ts.do(t, nil, req{method: "GET", path: "/api/v1/health"}); out["agents"] != false {
		t.Fatalf("health with agents off: %v", out)
	}
	ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/settings", token: alex, body: map[string]any{"agents": true}})
	if _, out := ts.do(t, nil, req{method: "GET", path: "/api/v1/health"}); out["agents"] != true {
		t.Fatalf("health with agents on: %v", out)
	}
}

func TestAgentTokenScope(t *testing.T) {
	ts := newGameServer(t)
	alex := signinAs(t, ts, "alex", "long enough pw")
	bob := signinAs(t, ts, "bob", "bob long password")
	if res, out := ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/settings", token: alex,
		body: map[string]any{"agents": true}}); res.StatusCode != 200 || out["agents"] != true {
		t.Fatalf("agents on: %d %v", res.StatusCode, out)
	}
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents", token: bob,
		body: map[string]string{"username": "robo", "owner": userID(t, ts, "bob")}}); res.StatusCode != 403 {
		t.Fatalf("non-admin created an agent: %d", res.StatusCode)
	}
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents", token: alex,
		body: map[string]string{"username": "robo2", "owner": "nobody"}}); res.StatusCode != 400 {
		t.Fatalf("agent without a real owner: %d", res.StatusCode)
	}
	id, tok := newAgentWithToken(t, ts, alex, "robo", "bob")
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/agents", token: alex,
		body: map[string]string{"username": "robo3", "owner": id}}); res.StatusCode != 400 {
		t.Fatalf("agent owned by an agent: %d", res.StatusCode)
	}

	// The agent token works on the agent API only.
	if code, body := agentRaw(t, ts, "GET", "/api/v1/agent/me", tok, nil); code != 200 || !strings.Contains(string(body), `"kind":"agent"`) {
		t.Fatalf("agent me: %d %s", code, body)
	}
	for _, p := range []struct{ method, path string }{
		{"GET", "/api/v1/me"}, {"GET", "/api/v1/tables"}, {"POST", "/api/v1/tables"}, {"GET", "/api/v1/me/sessions"},
		{"GET", "/api/v1/admin/users"}, {"GET", "/api/v1/admin/agents"}, {"GET", "/api/v1/me/agents"},
		{"PATCH", "/api/v1/me"}, {"POST", "/api/v1/me/password"}, {"POST", "/api/v1/admin/invitations"},
		{"GET", "/api/v1/me/hands"}, {"GET", "/api/v1/ws"},
	} {
		if res, _ := ts.do(t, nil, req{method: p.method, path: p.path, token: tok, body: map[string]any{}}); res.StatusCode != 401 {
			t.Errorf("agent token on %s %s: %d, want 401", p.method, p.path, res.StatusCode)
		}
	}
	// A session token is no agent token.
	if code, _ := agentRaw(t, ts, "GET", "/api/v1/agent/me", bob, nil); code != 401 {
		t.Fatalf("session token on the agent API: %d", code)
	}
	// Agents never get a password or admin rights.
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/admin/users/" + id + "/reset-password", token: alex}); res.StatusCode != 409 {
		t.Fatalf("password reset of an agent: %d", res.StatusCode)
	}
	if res, _ := ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/users/" + id, token: alex,
		body: map[string]any{"is_admin": true}}); res.StatusCode != 409 {
		t.Fatalf("agent made admin: %d", res.StatusCode)
	}

	// The owner sees the agent and its tokens; another user does not.
	if res, out := ts.do(t, nil, req{method: "GET", path: "/api/v1/me/agents", token: bob}); res.StatusCode != 200 ||
		len(out["agents"].([]any)) != 1 {
		t.Fatalf("owner list: %d %v", res.StatusCode, out)
	}
	if res, _ := ts.do(t, nil, req{method: "GET", path: "/api/v1/me/agents/" + id + "/tokens", token: alex}); res.StatusCode != 404 {
		t.Fatalf("non-owner read tokens: %d", res.StatusCode)
	}
	res, out := ts.do(t, nil, req{method: "GET", path: "/api/v1/me/agents/" + id + "/tokens", token: bob})
	toks := out["tokens"].([]any)
	if res.StatusCode != 200 || len(toks) != 1 || toks[0].(map[string]any)["last_used_at"] == nil {
		t.Fatalf("owner tokens: %d %v", res.StatusCode, out)
	}

	// Disabling the owner disables the agent.
	bobID := userID(t, ts, "bob")
	if err := ts.acc.SetDisabled(context.Background(), bobID, true); err != nil {
		t.Fatal(err)
	}
	if code, _ := agentRaw(t, ts, "GET", "/api/v1/agent/me", tok, nil); code != 401 {
		t.Fatalf("agent of a disabled owner: %d", code)
	}
	if err := ts.acc.SetDisabled(context.Background(), bobID, false); err != nil {
		t.Fatal(err)
	}
	bob = signinAs(t, ts, "bob", "bob long password")
	// The owner revokes the token: it stops at once.
	tid := toks[0].(map[string]any)["id"].(string)
	if res, _ := ts.do(t, nil, req{method: "DELETE", path: "/api/v1/me/agents/" + id + "/tokens/" + tid, token: bob}); res.StatusCode != 204 {
		t.Fatalf("owner revoke: %d", res.StatusCode)
	}
	if code, _ := agentRaw(t, ts, "GET", "/api/v1/agent/me", tok, nil); code != 401 {
		t.Fatalf("revoked token: %d", code)
	}
}

// TestAgentsPlayHeadsUp seats two agents at a table that allows agents and
// plays hands through sit, wait and act, checking that neither agent ever
// sees the other's hole cards before a showdown.
func TestAgentsPlayHeadsUp(t *testing.T) {
	ts := newGameServer(t)
	alex := signinAs(t, ts, "alex", "long enough pw")
	ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/settings", token: alex, body: map[string]any{"agents": true}})
	_, tokA := newAgentWithToken(t, ts, alex, "robo-a", "alex")
	_, tokB := newAgentWithToken(t, ts, alex, "robo-b", "bob")

	res, out := ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: tableBody("No agents")})
	closed := out["id"].(string)
	if code, body := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+closed+"/sit", tokA, nil); code != 403 || !strings.Contains(string(body), "agents_off_table") {
		t.Fatalf("sit at a table without agents: %d %s", code, body)
	}
	noAgents := tableBody("Bank without agents")
	noAgents["agent_time"] = 30
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: noAgents}); res.StatusCode != 400 {
		t.Fatalf("agent time without agents: %d", res.StatusCode)
	}
	body := tableBody("Agents")
	body["seats"], body["agents"], body["agent_time"] = 2, true, 301
	if res, _ := ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: body}); res.StatusCode != 400 {
		t.Fatalf("agent time above the cap: %d", res.StatusCode)
	}
	body["agent_time"] = 30
	res, out = ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: body})
	if res.StatusCode != 201 || out["settings"].(map[string]any)["agents"] != true || out["settings"].(map[string]any)["agent_time"] != float64(30) {
		t.Fatalf("create agent table: %d %v", res.StatusCode, out)
	}
	id := out["id"].(string)
	for _, tok := range []string{tokA, tokB} {
		if code, body := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/sit", tok, nil); code != 200 || !strings.Contains(string(body), `"agent":true`) {
			t.Fatalf("agent sit: %d %s", code, body)
		}
	}
	if code, _ := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/sit", tokA, nil); code != 409 {
		t.Fatalf("second sit: %d", code)
	}
	if code, _ := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/act", tokA, map[string]any{"action": "shove"}); code != 400 {
		t.Fatalf("bad action: %d", code)
	}

	type agentResp struct {
		Event string `json:"event"`
		View  struct {
			YourSeat int   `json:"your_seat"`
			HandNo   int   `json:"hand_no"`
			ToCall   int64 `json:"to_call"`
			Seats    []*struct {
				Cards []string `json:"cards"`
				Agent bool     `json:"agent"`
			} `json:"seats"`
			Hand *struct {
				Done  bool `json:"done"`
				Legal *struct {
					Check bool  `json:"check"`
					Call  int64 `json:"call"`
				} `json:"legal"`
			} `json:"hand"`
		} `json:"view"`
	}
	raws := map[string][][]byte{}
	holes := map[string]map[int][]string{tokA: {}, tokB: {}}
	ended := 0
	deadline := time.Now().Add(20 * time.Second)
	for ended < 2 && time.Now().Before(deadline) {
		for _, tok := range []string{tokA, tokB} {
			code, raw := agentRaw(t, ts, "GET", "/api/v1/agent/tables/"+id+"/wait?timeout=1", tok, nil)
			if code != 200 {
				t.Fatalf("wait: %d %s", code, raw)
			}
			raws[tok] = append(raws[tok], raw)
			if testing.Verbose() {
				t.Logf("%s", raw[:min(len(raw), 300)])
			}
			var r agentResp
			if err := json.Unmarshal(raw, &r); err != nil {
				t.Fatal(err)
			}
			for _, s := range r.View.Seats {
				if s == nil || !s.Agent {
					t.Fatalf("seat without the agent label: %s", raw)
				}
			}
			if r.View.YourSeat >= 0 && r.View.Seats[r.View.YourSeat].Cards != nil {
				holes[tok][r.View.HandNo] = r.View.Seats[r.View.YourSeat].Cards
			}
			switch r.Event {
			case "your_turn":
				act := map[string]any{"action": "call"}
				if r.View.Hand.Legal.Check {
					act = map[string]any{"action": "check"}
				}
				if tok == tokB && r.View.HandNo == 1 {
					act = map[string]any{"action": "fold"} // no showdown in hand 1
				}
				code, raw := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/act", tok, act)
				if code != 200 {
					t.Fatalf("act %v: %d %s", act, code, raw)
				}
				raws[tok] = append(raws[tok], raw)
			}
			if r.View.Hand != nil && r.View.Hand.Done && r.View.HandNo > ended {
				ended = r.View.HandNo
			}
		}
	}
	if ended < 1 {
		t.Fatalf("no hand finished")
	}
	// Hand 1 ended by a fold: no agent ever saw the other's cards of it.
	for tok, other := range map[string]string{tokA: tokB, tokB: tokA} {
		for _, card := range holes[other][1] {
			for _, raw := range raws[tok] {
				if containsCard(raw, card) && !strings.Contains(string(raw), `"hand_no":2`) {
					t.Fatalf("agent saw a hidden card %s: %s", card, raw)
				}
			}
		}
	}
	if len(holes[tokA][1]) != 2 || len(holes[tokB][1]) != 2 {
		t.Fatalf("hole cards not seen by their owners: %v", holes)
	}
	// The kept last hand: hand 1 (a fold) with the agent's own cards only.
	for tok, other := range map[string]string{tokA: tokB, tokB: tokA} {
		code, raw := agentRaw(t, ts, "GET", "/api/v1/agent/tables/"+id, tok, nil)
		var v struct {
			LastHand *struct {
				HandNo  int `json:"hand_no"`
				Players []struct {
					Cards []string `json:"cards"`
				} `json:"players"`
				Results []any `json:"results"`
			} `json:"last_hand"`
		}
		if code != 200 || json.Unmarshal(raw, &v) != nil || v.LastHand == nil || v.LastHand.HandNo < 1 || len(v.LastHand.Results) == 0 {
			t.Fatalf("last_hand: %d %s", code, raw)
		}
		if v.LastHand.HandNo == 1 {
			lh, _ := json.Marshal(v.LastHand)
			for _, card := range holes[other][1] {
				if containsCard(lh, card) {
					t.Fatalf("last_hand leaks %s: %s", card, lh)
				}
			}
		}
	}

	// Chat: the agent's line carries the label.
	if code, _ := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/chat", tokA, map[string]string{"text": "gg"}); code != 204 {
		t.Fatalf("agent chat: %d", code)
	}
	if code, raw := agentRaw(t, ts, "GET", "/api/v1/agent/tables/"+id+"/chat", tokB, nil); code != 200 ||
		!strings.Contains(string(raw), `"agent":true`) || !strings.Contains(string(raw), `"gg"`) {
		t.Fatalf("agent chat read: %d %s", code, raw)
	}
	// Sitting back in: fine for a seated agent, refused where it has no seat.
	if code, raw := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/back", tokA, nil); code != 200 || strings.Contains(string(raw), `"sitting_out":true`) {
		t.Fatalf("back: %d %s", code, raw)
	}
	if code, raw := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+closed+"/back", tokA, nil); code != 409 || !strings.Contains(string(raw), "not_seated") {
		t.Fatalf("back without a seat: %d %s", code, raw)
	}
	if code, _ := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/leave", tokA, nil); code != 200 {
		t.Fatalf("leave: %d", code)
	}
}

func TestAgentLimiter(t *testing.T) {
	l := newAgentLimiter()
	now := time.Unix(1000, 0)
	l.now = func() time.Time { return now }
	for i := range agentBurst {
		if !l.allow("t") {
			t.Fatalf("request %d refused inside the burst", i)
		}
	}
	if l.allow("t") {
		t.Fatal("burst not limited")
	}
	now = now.Add(time.Second)
	for range agentRate {
		if !l.allow("t") {
			t.Fatal("refill not applied")
		}
	}
	for range agentChatBurst {
		if !l.allowChat("u") {
			t.Fatal("chat refused inside the burst")
		}
	}
	if l.allowChat("u") {
		t.Fatal("chat not limited")
	}
}

// TestAgentTokenOnEveryRoute walks every route of the router: outside the
// agent API and MCP, an agent token must never get more than no token at all
// (a refusal may differ: 401 for the token, 403 bad_origin for a cookieless write).
func TestAgentTokenOnEveryRoute(t *testing.T) {
	ts := newGameServer(t)
	alex := signinAs(t, ts, "alex", "long enough pw")
	ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/settings", token: alex, body: map[string]any{"agents": true}})
	_, tok := newAgentWithToken(t, ts, alex, "walker", "alex")
	routes, ok := ts.Config.Handler.(chi.Routes)
	if !ok {
		t.Fatal("router is not a chi router")
	}
	param := regexp.MustCompile(`\{[^}]*\}|\*`)
	n := 0
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/v1/agent/") || strings.HasPrefix(route, "/mcp") {
			return nil
		}
		path := param.ReplaceAllString(route, "x")
		withTok, b1 := agentRaw(t, ts, method, path, tok, map[string]any{})
		anon, b2 := agentRaw(t, ts, method, path, "", map[string]any{})
		n++
		if withTok == http.StatusTooManyRequests || anon == http.StatusTooManyRequests {
			return nil
		}
		refused := func(c int) bool { return c == http.StatusUnauthorized || c == http.StatusForbidden }
		if refused(anon) && refused(withTok) {
			return nil
		}
		if withTok != anon {
			t.Errorf("%s %s: agent token %d %s, no token %d %s", method, route, withTok, b1, anon, b2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 50 {
		t.Fatalf("walked only %d routes", n)
	}
}

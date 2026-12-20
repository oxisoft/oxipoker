package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type mcpResp struct {
	status int
	raw    []byte
	Result map[string]any `json:"result"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func mcpCall(t *testing.T, ts *testServer, token, version, method string, params map[string]any) mcpResp {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	rq, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(string(b)))
	rq.Header.Set("Authorization", "Bearer "+token)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Accept", "application/json, text/event-stream")
	if version != "" {
		rq.Header.Set("MCP-Protocol-Version", version)
		rq.Header.Set("Mcp-Method", method)
		if n, ok := params["name"].(string); ok {
			rq.Header.Set("Mcp-Name", n)
		}
	}
	res, err := http.DefaultClient.Do(rq)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := mcpResp{status: res.StatusCode, raw: raw}
	_ = json.Unmarshal(raw, &out)
	return out
}

func toolText(t *testing.T, r mcpResp) string {
	t.Helper()
	if r.status != 200 || r.Result == nil {
		t.Fatalf("tool call: %d %s", r.status, r.raw)
	}
	return r.Result["content"].([]any)[0].(map[string]any)["text"].(string)
}

func TestMCP(t *testing.T) {
	ts := newGameServer(t)
	alex := signinAs(t, ts, "alex", "long enough pw")
	bob := signinAs(t, ts, "bob", "bob long password")
	if r := mcpCall(t, ts, "opa_x", mcpVersion, "tools/list", nil); r.status != 403 {
		t.Fatalf("MCP with agents off: %d", r.status)
	}
	ts.do(t, nil, req{method: "PATCH", path: "/api/v1/admin/settings", token: alex, body: map[string]any{"agents": true}})
	_, tokA := newAgentWithToken(t, ts, alex, "robo-a", "alex")
	_, tokB := newAgentWithToken(t, ts, alex, "robo-b", "bob")
	if r := mcpCall(t, ts, bob, mcpVersion, "tools/list", nil); r.status != 401 {
		t.Fatalf("session token on MCP: %d", r.status)
	}

	// Legacy clients start with initialize.
	r := mcpCall(t, ts, tokA, "", "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if r.status != 200 || r.Result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize: %d %s", r.status, r.raw)
	}
	if r := mcpCall(t, ts, tokA, "1999-01-01", "tools/list", nil); r.status != 400 || r.Error == nil || r.Error.Code != mcpBadVersion {
		t.Fatalf("bad version: %d %s", r.status, r.raw)
	}
	if r := mcpCall(t, ts, tokA, mcpVersion, "tools/list", map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/protocolVersion": "2025-11-25"}}); r.status != 400 || r.Error.Code != mcpHeaderMismatch {
		t.Fatalf("header mismatch: %d %s", r.status, r.raw)
	}
	if r := mcpCall(t, ts, tokA, mcpVersion, "resources/list", nil); r.status != 404 || r.Error.Code != rpcMethodNotFound {
		t.Fatalf("unknown method: %d %s", r.status, r.raw)
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "server/discover", nil)
	if r.status != 200 || r.Result["resultType"] != "complete" {
		t.Fatalf("discover: %d %s", r.status, r.raw)
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "tools/list", nil)
	if r.status != 200 || len(r.Result["tools"].([]any)) != len(mcpTools) {
		t.Fatalf("tools/list: %d %s", r.status, r.raw)
	}

	body := tableBody("Agents")
	body["seats"], body["agents"] = 2, true
	_, out := ts.do(t, nil, req{method: "POST", path: "/api/v1/tables", token: alex, body: body})
	id := out["id"].(string)
	if txt := toolText(t, mcpCall(t, ts, tokA, mcpVersion, "tools/call", map[string]any{"name": "list_tables",
		"arguments": map[string]any{}})); !strings.Contains(txt, id) {
		t.Fatalf("list_tables: %s", txt)
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "tools/call", map[string]any{"name": "sit_down", "arguments": map[string]any{"table_id": id}})
	if r.Result["isError"] != false || !strings.Contains(toolText(t, r), `"agent":true`) {
		t.Fatalf("sit_down: %s", r.raw)
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "tools/call", map[string]any{"name": "sit_down", "arguments": map[string]any{"table_id": id}})
	if r.Result["isError"] != true {
		t.Fatalf("second sit_down not an error: %s", r.raw)
	}
	if code, _ := agentRaw(t, ts, "POST", "/api/v1/agent/tables/"+id+"/sit", tokB, nil); code != 200 {
		t.Fatalf("agent B sit: %d", code)
	}
	// Wait for the first hand, then compare the views: A's MCP view never
	// holds B's hole cards while the hand runs.
	var bCards []string
	deadline := time.Now().Add(10 * time.Second)
	for bCards == nil && time.Now().Before(deadline) {
		_, raw := agentRaw(t, ts, "GET", "/api/v1/agent/tables/"+id, tokB, nil)
		var v struct {
			YourSeat int `json:"your_seat"`
			Seats    []*struct {
				Cards []string `json:"cards"`
			} `json:"seats"`
		}
		_ = json.Unmarshal(raw, &v)
		if v.YourSeat >= 0 && v.Seats[v.YourSeat].Cards != nil {
			bCards = v.Seats[v.YourSeat].Cards
		} else {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if bCards == nil {
		t.Fatal("no hand started")
	}
	for _, tool := range []map[string]any{
		{"name": "get_table", "arguments": map[string]any{"table_id": id}},
		{"name": "wait_for_turn", "arguments": map[string]any{"table_id": id, "timeout_seconds": 1}},
	} {
		txt := toolText(t, mcpCall(t, ts, tokA, mcpVersion, "tools/call", tool))
		for _, c := range bCards {
			if containsCard([]byte(txt), c) {
				t.Fatalf("%s leaked the other agent's card %s: %s", tool["name"], c, txt)
			}
		}
		if !strings.Contains(txt, `"cards":["`) {
			t.Fatalf("%s: own cards missing: %s", tool["name"], txt)
		}
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "tools/call", map[string]any{"name": "act", "arguments": map[string]any{"table_id": id, "action": "raise", "to": 1}})
	if r.Result["isError"] != true {
		t.Fatalf("illegal raise accepted: %s", r.raw)
	}
	r = mcpCall(t, ts, tokA, mcpVersion, "tools/call", map[string]any{"name": "send_chat", "arguments": map[string]any{"table_id": id, "text": "hi"}})
	if r.Result["isError"] != false {
		t.Fatalf("send_chat: %s", r.raw)
	}
}

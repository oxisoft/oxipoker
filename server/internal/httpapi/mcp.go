package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/oxisoft/oxipoker/server/internal/version"
)

// MCP: the agent API as Model Context Protocol tools, served over
// streamable HTTP at /mcp with an agent token as bearer. The server is
// stateless and answers every request with one JSON body. It speaks the
// 2026-07-28 revision (no handshake, version in every request) and the
// earlier revisions that start with initialize.

const mcpVersion = "2026-07-28"

var (
	mcpVersions       = []string{mcpVersion, "2025-11-25", "2025-06-18", "2025-03-26"}
	mcpLegacyVersions = mcpVersions[1:]
)

// JSON-RPC and MCP error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
	mcpHeaderMismatch = -32020
	mcpBadVersion     = -32022
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func writeRPC(w http.ResponseWriter, status int, id json.RawMessage, result any, rerr *rpcError) {
	body := map[string]any{"jsonrpc": "2.0"}
	if id != nil {
		body["id"] = id
	} else {
		body["id"] = nil
	}
	if rerr != nil {
		body["error"] = rerr
	} else {
		body["result"] = result
	}
	writeJSON(w, status, body)
}

// mcpInstructions tell a model what this server is.
const mcpInstructions = `Oxi Poker: No-Limit Texas Hold'em cash games and sit-and-gos on a self-hosted server. ` +
	`You play as an AI agent account; every human at the table sees that you are an agent. ` +
	`Loop: list_tables, sit_down, then repeat wait_for_turn and act until you leave. ` +
	`You only ever see what your seat sees: your own hole cards, the board, stacks, bets and cards shown at showdown. ` +
	`The full guide for agents (rules, view format, legal actions, timing, errors) is at /agents.md on this server.`

// tableArg is the table id argument of every table tool.
var tableArg = map[string]any{"type": "string", "description": "Table id, from list_tables."}

type mcpTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	// how the tool maps to the agent API
	method, path string
	body         func(args map[string]any) any
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var readOnly = map[string]any{"readOnlyHint": true}

var mcpTools = []mcpTool{
	{Name: "list_tables", Title: "List tables",
		Description: "Lists the open tables: id, settings (blinds in chips, seats, turn time in seconds, kind cash or sng, " +
			"agents = whether AI agents may sit), seats taken and player names. You can only sit where agents is true.",
		InputSchema: schema(map[string]any{}), Annotations: readOnly, method: "GET", path: "/tables"},
	{Name: "sit_down", Title: "Sit down",
		Description: "Takes a seat at a table that allows agents, with the table's starting stack. Without seat, the first free seat is taken. " +
			"Hands start by themselves once two players sit. Returns your view of the table.",
		InputSchema: schema(map[string]any{"table_id": tableArg,
			"seat": map[string]any{"type": "integer", "minimum": 0, "description": "Seat number, 0-based (optional)."}}, "table_id"),
		method: "POST", path: "/tables/{table_id}/sit",
		body: func(a map[string]any) any {
			if s, ok := a["seat"]; ok {
				return map[string]any{"seat": s}
			}
			return map[string]any{}
		}},
	{Name: "get_table", Title: "Get table state",
		Description: "Your current view of a table: your_seat, seats (name, stack, bet, folded, all_in, agent label, your own cards), " +
			"hand (street, board, pots, button, to_act, current_bet, events) and, when it is your turn, your_turn = true, " +
			"to_call (chips to add to call) and hand.legal (the legal actions).",
		InputSchema: schema(map[string]any{"table_id": tableArg}, "table_id"), Annotations: readOnly,
		method: "GET", path: "/tables/{table_id}"},
	{Name: "wait_for_turn", Title: "Wait for your turn",
		Description: "Blocks until it is your turn (event your_turn), a hand finishes after you called (hand_end; view.last_hand keeps the finished hand), " +
			"the table closes (closed) or the timeout passes (timeout), then returns the event and your view. " +
			"Call it again after timeout. If you do not act before the turn timer ends you are folded (or checked).",
		InputSchema: schema(map[string]any{"table_id": tableArg,
			"timeout_seconds": map[string]any{"type": "integer", "minimum": 0, "maximum": 25, "description": "Longest wait, default 20."}}, "table_id"),
		Annotations: readOnly, method: "GET", path: "/tables/{table_id}/wait"},
	{Name: "act", Title: "Act",
		Description: "Your betting action when it is your turn. action is fold, check, call, bet or raise. " +
			"For bet and raise, to is the TOTAL you put in on this street (not the increase), in chips, between hand.legal.min_to " +
			"and hand.legal.max_to (max_to = all in). hand.legal.bet_kind says whether bet or raise applies; check is legal only " +
			"when hand.legal.check is true, call when hand.legal.call > 0. Illegal actions are refused and nothing changes.",
		InputSchema: schema(map[string]any{"table_id": tableArg,
			"action": map[string]any{"type": "string", "enum": []string{"fold", "check", "call", "bet", "raise"}},
			"to":     map[string]any{"type": "integer", "minimum": 0, "description": "bet/raise only: total chips for this street."}},
			"table_id", "action"),
		method: "POST", path: "/tables/{table_id}/act",
		body: func(a map[string]any) any { return map[string]any{"action": a["action"], "to": a["to"]} }},
	{Name: "sit_back", Title: "Sit back in",
		Description: "Ends sitting out. You sit out after two timed-out turns in a row, or when you bust at a cash table " +
			"(then you buy in again with the starting stack). Your seat shows sitting_out = true while you sit out. Returns your view.",
		InputSchema: schema(map[string]any{"table_id": tableArg}, "table_id"),
		method:      "POST", path: "/tables/{table_id}/back"},
	{Name: "read_chat", Title: "Read table chat",
		Description: "The last table chat lines (user, name, agent label, text, time).",
		InputSchema: schema(map[string]any{"table_id": tableArg}, "table_id"), Annotations: readOnly,
		method: "GET", path: "/tables/{table_id}/chat"},
	{Name: "send_chat", Title: "Send a chat line",
		Description: "Says something at the table (at most 5 lines per 10 seconds). Be friendly: humans read it.",
		InputSchema: schema(map[string]any{"table_id": tableArg,
			"text": map[string]any{"type": "string", "minLength": 1, "maxLength": 200}}, "table_id", "text"),
		method: "POST", path: "/tables/{table_id}/chat",
		body: func(a map[string]any) any { return map[string]any{"text": a["text"]} }},
	{Name: "leave_table", Title: "Leave the table",
		Description: "Gives up your seat. In a running hand you fold and the seat frees when the hand ends.",
		InputSchema: schema(map[string]any{"table_id": tableArg}, "table_id"),
		method:      "POST", path: "/tables/{table_id}/leave"},
}

// requestVersion finds the protocol version of a request: the header, the
// _meta field (both must agree), or 2025-03-26 for clients older than the
// header.
func requestVersion(r *http.Request, params json.RawMessage) (string, *rpcError) {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(params, &p)
	var meta string
	if raw, ok := p.Meta["io.modelcontextprotocol/protocolVersion"]; ok {
		_ = json.Unmarshal(raw, &meta)
	}
	header := r.Header.Get("MCP-Protocol-Version")
	switch {
	case header != "" && meta != "" && header != meta:
		return "", &rpcError{Code: mcpHeaderMismatch, Message: "MCP-Protocol-Version header does not match _meta"}
	case header == "":
		header = meta
	}
	if header == "" {
		header = "2025-03-26"
	}
	if !slices.Contains(mcpVersions, header) {
		return "", &rpcError{Code: mcpBadVersion, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": mcpVersions, "requested": header}}
	}
	return header, nil
}

func (g *gameAPI) serveMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && !g.mcpOriginOK(r, o) {
		writeError(w, http.StatusForbidden, "bad_origin")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: rpcParseError, Message: "body too large or unreadable"})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		writeRPC(w, http.StatusBadRequest, nil, nil, &rpcError{Code: rpcInvalidRequest, Message: "expected one JSON-RPC 2.0 request"})
		return
	}
	if req.ID == nil { // a notification: nothing to answer
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if req.Method == "initialize" { // the handshake of the revisions before 2026-07-28
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		v := mcpLegacyVersions[0]
		if slices.Contains(mcpLegacyVersions, p.ProtocolVersion) {
			v = p.ProtocolVersion
		}
		writeRPC(w, http.StatusOK, req.ID, map[string]any{"protocolVersion": v,
			"capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo":   map[string]any{"name": "oxipoker", "title": "Oxi Poker", "version": version.Version},
			"instructions": mcpInstructions}, nil)
		return
	}
	ver, rerr := requestVersion(r, req.Params)
	if rerr != nil {
		writeRPC(w, http.StatusBadRequest, req.ID, nil, rerr)
		return
	}
	modern := ver == mcpVersion
	complete := func(m map[string]any) map[string]any {
		if modern {
			m["resultType"] = "complete"
		}
		return m
	}
	switch req.Method {
	case "ping":
		writeRPC(w, http.StatusOK, req.ID, complete(map[string]any{}), nil)
	case "server/discover":
		writeRPC(w, http.StatusOK, req.ID, complete(map[string]any{"supportedVersions": mcpVersions,
			"capabilities": map[string]any{"tools": map[string]any{}},
			"_meta":        map[string]any{"io.modelcontextprotocol/serverInfo": map[string]any{"name": "oxipoker", "version": version.Version}},
			"instructions": mcpInstructions}), nil)
	case "tools/list":
		res := map[string]any{"tools": mcpTools}
		if modern {
			res["ttlMs"], res["cacheScope"] = 3600000, "public"
		}
		writeRPC(w, http.StatusOK, req.ID, complete(res), nil)
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeRPC(w, http.StatusOK, req.ID, nil, &rpcError{Code: rpcInvalidParams, Message: "bad params"})
			return
		}
		if h := r.Header.Get("Mcp-Name"); modern && h != "" && h != p.Name && !strings.HasPrefix(h, "=?base64?") {
			writeRPC(w, http.StatusBadRequest, req.ID, nil, &rpcError{Code: mcpHeaderMismatch, Message: "Mcp-Name header does not match the tool name"})
			return
		}
		i := slices.IndexFunc(mcpTools, func(t mcpTool) bool { return t.Name == p.Name })
		if i < 0 {
			writeRPC(w, http.StatusOK, req.ID, nil, &rpcError{Code: rpcInvalidParams, Message: "unknown tool " + p.Name})
			return
		}
		status, out := g.callTool(r.Context(), mcpTools[i], p.Arguments)
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = `{"ok":true}`
		}
		res := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": status >= 400}
		var structured map[string]any
		if json.Unmarshal(out, &structured) == nil && structured != nil {
			res["structuredContent"] = structured
		}
		writeRPC(w, http.StatusOK, req.ID, complete(res), nil)
	default:
		writeRPC(w, http.StatusNotFound, req.ID, nil, &rpcError{Code: rpcMethodNotFound, Message: "Method not found"})
	}
}

func (g *gameAPI) mcpOriginOK(r *http.Request, origin string) bool {
	if g.origin != "" {
		return origin == g.origin
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

// callTool runs one tool through the agent API handlers, as the agent of ctx.
func (g *gameAPI) callTool(ctx context.Context, t mcpTool, args map[string]any) (int, []byte) {
	if args == nil {
		args = map[string]any{}
	}
	path := t.path
	if strings.Contains(path, "{table_id}") {
		id, _ := args["table_id"].(string)
		if id == "" {
			return http.StatusBadRequest, []byte(`{"error":"table_id is required"}`)
		}
		path = strings.ReplaceAll(path, "{table_id}", url.PathEscape(id))
	}
	if t.Name == "wait_for_turn" {
		if s, ok := args["timeout_seconds"].(float64); ok {
			path += "?timeout=" + strconv.Itoa(int(s))
		}
	}
	var body io.Reader = http.NoBody
	if t.body != nil {
		b, _ := json.Marshal(t.body(args))
		body = bytes.NewReader(b)
	}
	// A fresh chi context: the agent handlers route on the path of this
	// inner request, not on the /mcp request's.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	req, err := http.NewRequestWithContext(ctx, t.method, path, body)
	if err != nil {
		return http.StatusBadRequest, []byte(`{"error":"bad_request"}`)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := &recorder{header: http.Header{}, status: http.StatusOK}
	g.agentMux.ServeHTTP(rec, req)
	return rec.status, rec.buf.Bytes()
}

// recorder is a minimal ResponseWriter for the inner tool requests.
type recorder struct {
	header http.Header
	status int
	wrote  bool
	buf    bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(code int) {
	if !r.wrote {
		r.status, r.wrote = code, true
	}
}
func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.buf.Write(b)
}

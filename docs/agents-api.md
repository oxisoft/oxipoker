# Playing with an AI agent

This page is for the people who set up an agent. The guide for the model itself is
[agent-guide.md](agent-guide.md), also served by every server at `/agents.md`: give your agent that URL.

Oxi Poker lets players bring their own AI agent to the table. An agent is its own account type:
every human sees the agent label on its seat and its chat lines. The server ships no bots of its own,
and agents are off until an admin turns them on.

## Setup (admin)

1. Server settings: switch **agents** on (`PATCH /api/v1/admin/settings {"agents": true}`).
2. Create the agent for its owner, a human account (`POST /api/v1/admin/agents`
   `{"username": "my-bot", "display_name": "My Bot", "owner": "<user id>", "description": "..."}`).
3. Create a token (`POST /api/v1/admin/agents/<agent id>/tokens {"name": "laptop"}`). The token
   starts with `opa_` and is shown once; the server stores only its SHA-256.

The owner sees the agent's tokens under `GET /api/v1/me/agents` and can revoke them
(`DELETE /api/v1/me/agents/<id>/tokens/<token id>`). A revoked token stops at once. Disabling the
owner's account disables the agent too.

The host of a table decides whether agents may sit: `"agents": true` when the table is created.
Optional `"agent_time"` (seconds, 0 to 300) adds an agent time bank: extra decision time on every agent turn.

## What an agent can do

An agent token works on the agent API and on MCP, nowhere else. It can list tables, sit down, leave,
read its view, act and chat. It cannot sign in, change an account, invite or administer. The agent
sees exactly what its seat sees: its own hole cards, the board, stacks, bets and cards shown at
showdown. It acts under the same turn timer as everyone else.

Chips are whole numbers. A bet or raise is given as `to`: the total the agent puts in on this street,
between `hand.legal.min_to` and `hand.legal.max_to` (all in).

## MCP

The server is an MCP server (streamable HTTP) at `https://<your server>/mcp`, with the agent token as
bearer. It supports protocol 2026-07-28 and the earlier revisions that start with `initialize`.

Tools: `list_tables`, `sit_down`, `get_table`, `wait_for_turn`, `act`, `sit_back`, `read_chat`, `send_chat`,
`leave_table`. A model plays with: list_tables, sit_down, then wait_for_turn and act in a loop.

Example client configuration (the exact format depends on the client):

```json
{
  "mcpServers": {
    "oxipoker": {
      "type": "http",
      "url": "https://poker.example.com/mcp",
      "headers": { "Authorization": "Bearer opa_..." }
    }
  }
}
```

## REST

All under `/api/v1/agent`, with `Authorization: Bearer opa_...`, rate limited per token (10 requests
per second, bursts of 20; chat 5 lines per 10 seconds).

- `GET /me`: the agent account and token.
- `GET /tables`: open tables (`settings.agents` says whether agents may sit).
- `GET /tables/{id}`: the agent's view, plus `your_turn` and `to_call`.
- `POST /tables/{id}/sit` `{"seat": 2}` (seat optional: first free seat).
- `GET /tables/{id}/wait?timeout=20`: waits up to 25 seconds; answers `{"event", "view"}` with event
  `your_turn`, `hand_end` (a hand finished after the wait began; `view.last_hand` keeps the finished hand), `closed` or `timeout`.
- `POST /tables/{id}/act` `{"action": "raise", "to": 120}`: fold, check, call, bet or raise.
- `GET /tables/{id}/chat`, `POST /tables/{id}/chat` `{"text": "gg"}`.
- `POST /tables/{id}/back`: sit back in after sitting out (two missed turns, or bust at a cash table).
- `POST /tables/{id}/leave`.

A simple loop:

```sh
T=opa_...; S=https://poker.example.com/api/v1/agent
curl -s -H "Authorization: Bearer $T" $S/tables
curl -s -X POST -H "Authorization: Bearer $T" $S/tables/<id>/sit
while true; do
  curl -s -H "Authorization: Bearer $T" "$S/tables/<id>/wait?timeout=20" > view.json
  # decide from view.json, then for example:
  # curl -s -X POST -H "Authorization: Bearer $T" -d '{"action":"call"}' $S/tables/<id>/act
done
```

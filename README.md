# 360player-mcp

Read-only MCP server (stdio, Go) for [360Player](https://app.360player.com), the club platform many
sports clubs use for teams, calendars and invitations. A parent account logs in with e-mail and password;
the tools answer questions such as "which matches is my child called up to", "when and where is the next
match" and "is the next practice cancelled".

360Player has no public API or personal access tokens. This server uses the internal REST API of the web
app (`https://app.360player.com/api/v1/...`), found by reading the web client. It may change without notice.

## Tools

| Tool | What it returns |
|---|---|
| `get_invitations` | Upcoming invitations (kallelser) grouped by state with a summary count: `to_answer` (kallad, inte svarat; *all* of them, like the app's counter), `attending` (tackat ja), `not_attending` (tackat nej), `canceled` (inställd). Each entry has person, `action` (what to do), event id, type, title, team, start/end, meet time, location, answer deadline, description. |
| `list_family` | The logged-in parent and the children they are guardian for, with birth year and clubs. |
| `list_events` | Events (match, practice, meeting, camp, uncategorized) in a range (default today +30 days) with type, status (`canceled` = inställd), start/end, meet time (samling), location, team, the family's invitations with `state` and `action` and team answer counts. Filters: `person`, `type`, `status`, `state`, `query`, `limit`. |
| `get_event` | One event in full: description, match info (home/away team, format, periods, surface), every player's and leader's answer, and comments (coaches explain cancellations there). |

Times are output in the configured zone with UTC offset. Time inputs accept `now`, `today`, `tomorrow`,
`-7d`, `+2w`, `2026-11-23`, `2026-11-23T15:00` or RFC 3339.

## Settings

| Env | Flag | Default |
|---|---|---|
| `360PLAYER_USERNAME` | `-username` | required |
| `360PLAYER_PASSWORD` | – (env only) | required |
| `360PLAYER_TIMEZONE` | `-timezone` | `Europe/Stockholm` |
| `360PLAYER_APP_URL` | `-app-url` | `https://app.360player.com` |
| – | `-cache-ttl` | `5m` (in-memory, per session) |

The names start with a digit, so bash can't `export` them; set them in the MCP client's `env:` map or
with `env(1)` (as `scripts/run-local.sh` does). `.env.sample` lists the keys.

`-check <tool> [-args '<json>']` logs in, runs the tool once, prints JSON and exits
(exit codes: 1 config, 4 login refused, 5 API error). `-version` prints the version.

## Build and run

```sh
scripts/build.sh                          # -> bin/360player-mcp (static)
scripts/run-local.sh -check get_invitations -args '{"person":"Kim"}'   # reads .env.local (or $PLAYER360_ENV_FILE)
```

MCP client config (stdio), e.g. Hermes:

```yaml
mcp_servers:
  player360:
    command: /path/to/360player-mcp
    env:
      360PLAYER_USERNAME: ...
      360PLAYER_PASSWORD: ...
```

## API (undocumented, as used)

Base `https://app.360player.com/api`. Every request sends `X-Client-Version` (the web app version from
`window['TS'].version` in `index.html`; without it the API answers `426 Upgrade Required`) and `X-Time-Zone`.

| Call | Use |
|---|---|
| `POST /v1/auth` `{"username","password"}` | Login → `{"account":{...},"token":"..."}`; token as `Authorization: Bearer`. No `exp` claim: re-login on 401. |
| `GET /v1/account-relations` | Relations of the account; `type: legalGuardian` → `targetAccount` = child with `users[]` (one per club: `id`, `organizationId`). |
| `GET /v1/organizations/{org}/events?from=<unix>&to=<unix>` | Events in the club concerning the caller and their children, with `type`, `status`, `meetBeforeMinutes`, `rsvpBefore`, `group`, `users[]` (only the family's entries: `status` pending/accepted/declined, `role`, `attendanceStatus`), `attendanceStats`. No paging seen. |
| `GET /v1/organizations/{org}/events/pending?account_ids=1,2` | Upcoming, not cancelled events where one of the accounts is invited and hasn't answered (no date range); `user_ids` also works. Its count matches the app's unanswered-invitations badge. |
| `GET /v1/organizations/{org}/events/{id}` | One event with all invited `users[]` and `game` (home/away team, fields). |
| `GET /v1/organizations/{org}/events/{id}/comments` | Comments, newest first. |

## Invitation states

360Player stores per invited person `status` = `pending` / `accepted` / `declined`, and per event `status` =
`published` / `canceled`. The server maps them to one `state` (checked against the app):

| state | meaning | rule |
|---|---|---|
| `to_answer` | kallad, inte svarat | event not cancelled, answer `pending` |
| `attending` | tackat ja | event not cancelled, answer `accepted` |
| `not_attending` | tackat nej | event not cancelled, answer `declined` |
| `canceled` | inställd | event `canceled` (any answer) |

Not being invited means the event isn't returned at all (the API only returns events the family is invited to).

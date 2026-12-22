# Mobile limits glance: design

Status: backend and frontend built (limits reader, `/api/v1/limits`,
`/api/v1/usage/series`, the `agentsmeter` page and its manifest). Fork-only
until it has run in daily use.

## Goal

From a phone, open one installed page and see, for every coding-agent account:

- how much of each plan limit (5-hour session, weekly, and the other windows the
  provider reports) is used, when it resets, and for weekly windows how many
  percentage points were used today;
- how many tokens and how much estimated cost today's sessions used, by hour,
  model, and agent, and the same by day over the last 7 or 30 days;
- how old each of those numbers is.

The page must work while the laptop that ran the sessions is asleep or off. An
always-on Mac runs the AgentsView daemon, reaches the laptop over SSH remote
sync, and is published to the tailnet with `tailscale serve`. The phone reads
that daemon over the tailnet.

## Non-goals

- Fetching limits from provider APIs inside AgentsView. Providers change their
  private usage endpoints and sign-in flows often; OpenUsage tracks those
  changes, and AgentsView reads its output instead.
- Push notifications and threshold alerts. They need a service worker.
- Serving limits from PostgreSQL or ClickHouse mirrors.

## Two kinds of data

|                         | Today's tokens and cost                        | Remaining plan limits                                              |
| ----------------------- | ---------------------------------------------- | ------------------------------------------------------------------ |
| Origin                  | Session transcripts on each machine            | The provider's account-level usage endpoint                        |
| Already in AgentsView   | Yes, through local sync and SSH remote sync    | Only per-session readings (`PlanUsageView`), not the current value |
| While the laptop is off | Shows everything synced before it went offline | Account-level, so the always-on Mac can read it                    |
| New work                | A phone-sized view and an hourly series        | A reader for the limits CLI, storage, an API, and the view         |

## Limits source

AgentsView runs a limits command and parses its JSON output. Two commands
produce the same shape:

| Command                       | Schema                | Notes                                  |
| ----------------------------- | --------------------- | -------------------------------------- |
| `openusage` (OpenUsage 0.8.x) | `openusage.limits.v2` | Default in public docs                 |
| `crossbar` (CrossBar)         | `crossbar.limits.v2`  | A superset of OpenUsage; same envelope |

Both CLIs print what their menu bar app last fetched and exit. Neither
refreshes, signs in, or reads credentials. OpenUsage 0.8 accepts `--force` only
for 0.7.x compatibility and ignores it. The 0.7.x local HTTP API on
`127.0.0.1:6736` and the `openusage.limits.v1` schema are gone in 0.8, so
AgentsView supports neither. The app refreshes most accounts every 5 minutes.

Exit codes, shared by both CLIs:

| Code  | Meaning                                               | AgentsView handling                                                    |
| ----- | ----------------------------------------------------- | ---------------------------------------------------------------------- |
| 0     | Printed                                               | Parse and store                                                        |
| 2     | Bad arguments or unknown provider                     | Configuration error: record it, stop retrying until the config changes |
| 4     | Nothing fetched yet (the empty envelope still prints) | Record "no data yet", not a failure                                    |
| other | Unexpected                                            | Failure with the scheduler's backoff                                   |

Envelope (both schemas):

```json
{
  "schema": "openusage.limits.v2",
  "generatedAt": "2026-07-13T01:40:00.000Z",
  "providers": {
    "codex@1a2b3c4d": {
      "displayName": "ChatGPT · Work",
      "plan": "Pro 200",
      "fetchedAt": "2026-07-13T01:39:30.000Z",
      "expiresAt": "2026-07-13T01:49:30.000Z",
      "stale": false,
      "resources": {
        "session": {
          "kind": "consumption",
          "unit": "percent",
          "used": 42,
          "limit": 100,
          "remaining": 58,
          "utilization": 0.42,
          "resetsAt": "2026-07-13T06:00:00.000Z",
          "windowSeconds": 18000
        },
        "credits": { "kind": "balance", "unit": "credits", "available": 821 }
      }
    }
  }
}
```

Parsing rules:

- Accept exactly `openusage.limits.v2` and `crossbar.limits.v2`. Reject any
  other `schema` without storing, and report it in the source status, so a
  future format change is visible instead of silently misread.
- Key accounts by the full `providers` key (`codex@1a2b3c4d`). The provider kind
  is the part before `@`. Two accounts of one provider stay separate.
- Keep each resource's fields as given. A missing resource or field means the
  provider did not report it; do not fill zeros.
- The envelope carries no refresh errors in 0.8. A failed refresh leaves the
  last good reading in place until `expiresAt` (10 minutes after `fetchedAt`)
  passes. Recompute `stale` at read time from `expiresAt`; the stored flag is
  only as fresh as the last run.

## Daemon changes

### Configuration

```toml
[limits]
command = "/usr/local/bin/openusage"   # or the crossbar CLI
refresh_command = ["/usr/local/bin/crossbar", "refresh"]   # optional
interval = "5m"
timeout = "15s"
```

- The section is off when `command` is empty, which is the default.
- Use an absolute path. The launchd agent's `PATH` usually lacks
  `/usr/local/bin`.
- `refresh_command` is an optional argv for a CLI that can ask its app to fetch
  again. Neither CLI has one today, so it stays generic: AgentsView runs it
  only for a manual refresh, at most once every 30 seconds, with a 60-second
  limit, and reports its failure in `source.refresh_error` without failing the
  refresh.
- Run the command directly with `exec.CommandContext`, no shell and no
  arguments, so it prints every account. Cap stdout at 1 MiB and discard
  stderr beyond a short excerpt for the status message.

### Scheduling

Add one `poller.Job` named `limits` at daemon startup when the section is on
(see [Background work](../agents/background-work.md)). The scheduler owns
jitter, backoff, and cancellation. The job takes the daemon context, so a
stopped daemon kills a hung command. The configured `timeout` bounds each run. A
config reload that changes `[limits]` takes effect on restart, matching the rule
that jobs are fixed at startup. An exit code 2 stops the job until then.

The same code path serves `POST /api/v1/limits/refresh`. Runs of the command are
serialized, and concurrent refresh requests share one run, which belongs to the
daemon rather than to the first request.

### Storage

Two SQLite tables, created by `CREATE TABLE IF NOT EXISTS` in `schema.sql`, so
opening an existing archive adds them in place. Neither needs a data-version
bump, and a full resync copies both across the swap.

```sql
CREATE TABLE plan_limit_accounts (
  account_id     TEXT PRIMARY KEY,   -- providers key, e.g. codex@1a2b3c4d
  provider_kind  TEXT NOT NULL,      -- part before '@'
  display_name   TEXT NOT NULL,
  plan           TEXT,
  fetched_at     TEXT NOT NULL,      -- UTC, fixed-width, from the envelope
  expires_at     TEXT,
  resources_json TEXT NOT NULL,      -- resources object as received
  source_schema  TEXT NOT NULL,
  observed_at    TEXT NOT NULL       -- when AgentsView last saw this account
);

CREATE TABLE plan_limit_samples (
  account_id     TEXT NOT NULL,
  resource_key   TEXT NOT NULL,
  fetched_at     TEXT NOT NULL,
  used           REAL,
  limit_value    REAL,
  resets_at      TEXT,
  window_seconds INTEGER,
  PRIMARY KEY (account_id, resource_key, fetched_at)
) WITHOUT ROWID;
```

- Upsert an account row only when the incoming `fetched_at` is newer than the
  stored one. An older reading never overwrites a newer one, though
  `observed_at` still advances because the account was seen.
- Keep accounts that disappear from the output; clients see them by
  `observed_at`. A later cleanup can drop rows unseen for 30 days.
- Insert one sample per consumption resource that reports `used`, ignoring a
  duplicate `(account, resource, fetched_at)`. The limits job deletes samples
  older than 35 days after each successful store.
- A missing `fetchedAt` falls back to the envelope's `generatedAt`, then to the
  time of the run, so the reading can still be ordered.
- Source status (last run time, outcome, message, last schema seen, whether a
  refresh is running) stays in memory. It resets on restart, and the next run
  refills it within one interval.

### Today's delta

For each consumption resource whose `windowSeconds` is at least 6 days (the
weekly windows), the API adds an integer `today_delta`: percentage points used
since local midnight in the request's timezone. Five-hour windows get none.

- The baseline is the latest sample at or before local midnight; without one,
  the earliest sample today.
- The delta is the last sample minus the baseline, never below zero. A reset
  after the baseline moves the baseline to zero: points used today in the
  window that ended are left out, so the delta never exceeds the percentage
  beside it. A reset is `resetsAt` moving forward by more than 5 minutes
  (smaller moves are clock wobble in how the source computes the time), or
  `used` dropping when the source reports no `resetsAt`.
- Samples convert to percentage points as `used / limit * 100` when a limit is
  known, otherwise `used` as reported.
- The field is omitted when fewer than two samples cover the day.

### API

`GET /api/v1/limits?timezone=Area/City`, behind the normal `require_auth` bearer
check. `timezone` sets the midnight that `today_delta` counts from; it defaults
to the daemon's zone:

```json
{
  "source": {
    "enabled": true,
    "last_run_at": "2026-07-13T01:40:05Z",
    "outcome": "ok",
    "message": "",
    "schema": "crossbar.limits.v2",
    "refreshing": false
  },
  "accounts": [
    {
      "account_id": "codex@1a2b3c4d",
      "provider_kind": "codex",
      "display_name": "ChatGPT · Work",
      "plan": "Pro 200",
      "fetched_at": "2026-07-13T01:39:30Z",
      "expires_at": "2026-07-13T01:49:30Z",
      "stale": false,
      "observed_at": "2026-07-13T01:40:05Z",
      "resources": {
        "session": { "kind": "consumption", "unit": "percent", "used": 42, "limit": 100, "remaining": 58, "utilization": 0.42, "resetsAt": "2026-07-13T06:00:00Z", "windowSeconds": 18000 },
        "weekly": { "kind": "consumption", "unit": "percent", "used": 30, "limit": 100, "resetsAt": "2026-07-14T00:00:00Z", "windowSeconds": 604800, "today_delta": 12 }
      }
    }
  ]
}
```

- `outcome` is one of `off`, `ok`, `no_data`, `config_error`, `failed`,
  `unknown_schema`.
- `resources` passes through as received, so a new resource key or field from
  OpenUsage or CrossBar reaches the page without a daemon change. The only
  addition is `today_delta` on weekly consumption resources.
- `stale` is recomputed at read time: `now` is past `expires_at`. An account
  with no `expires_at` is not stale. `plan`, `expires_at` and `last_run_at`
  are omitted when not reported.
- `source.refresh_error` appears only after the optional refresh command failed.
- `accounts` is `[]`, never null, when nothing is stored yet.
- Mirror-backed servers return `source.enabled: false` and no accounts.
- The route is in the generated API client (`getApiV1Limits`). It is not in the
  MCP server; the page is the only consumer.

`POST /api/v1/limits/refresh` takes the same `timezone` parameter and returns
the same body as the `GET` route after running the source once:

1. If `refresh_command` is set and it last ran more than 30 seconds ago, run it
   (60-second limit). Its failure goes to `source.refresh_error` and never
   fails the request.
1. Run `command` once and store the result.
1. Return the body.

Concurrent requests share one run (single flight). With the feature off the
route returns the `GET` body with `source.enabled: false` and runs nothing. A
failing `command` is reported in `source.outcome`, not as an HTTP error.

`GET /api/v1/limits/history` feeds the chart that opens under a limit. It reads
`plan_limit_samples` for one account and resource and splits the readings into
windows at each reset. With `usage=true` it also sums archive usage between the
start of each window and its readings, so a percentage can be compared with the
tokens and cost behind it.

- Usage ends at the reading, not at the end of the slot or window, because the
  percentage says nothing about what came later.
- Which agents draw on a provider's limits is a fixed table, and the models a
  resource covers come from its key (`opusWeekly`, `nonGeminiWeekly`). A key
  that is not understood reports `unsupported` instead of counting everything.
- Sessions do not record the account they ran on. With more than one account of
  a provider in the range, the response reports `multiple_accounts` and carries
  no usage.
- The page asks without usage first, so the chart does not wait for the message
  scan.

`GET /api/v1/usage/series` feeds the token view. No existing endpoint buckets
tokens and cost by hour (`hourly_utc` in session stats counts prompts), so this
one takes the usual usage filters (`from`, `to`, `timezone`, `agent`, `project`,
`machine`, and the rest of `UsageFilterInput`) plus `bucket=hour|day`:

```json
{
  "bucket": "hour",
  "from": "2026-12-11",
  "to": "2026-12-11",
  "timezone": "Asia/Seoul",
  "total": { "tokens": 38400000, "cost": 41.2 },
  "buckets": [
    {
      "start": "2026-12-11T00:00:00+09:00",
      "tokens": 10800000,
      "cost": 11.4,
      "models": [{ "model": "opus-5.5", "tokens": 10800000, "cost": 11.4 }]
    }
  ],
  "models": [{ "model": "opus-5.5", "tokens": 38400000, "cost": 41.2 }],
  "agents": [{ "agent": "claude", "tokens": 38400000, "cost": 41.2 }]
}
```

- Every slot in the range is present, with zeros when idle: 24 hourly slots per
  local day (23 or 25 across a daylight-saving change), or one slot per day.
  `models` of an idle bucket is `[]`.
- `tokens` is input + output + cache writes + cache reads, the Usage dashboard's
  total. `cost` is the estimated cost in US dollars, priced and allocated like
  the dashboard, including authoritative per-session totals.
- `bucket=day` reads the daily usage rollups, as `/usage/summary` does.
  `bucket=hour` reads message rows for the range under the bulk-read lane and
  is limited to 7 days, so it needs a local archive; mirror-backed servers
  answer `501`. Ranges beyond the limits return `400`.
- Defaults: `to` is today in `timezone` (UTC when omitted); `from` is `to` for
  hours and 29 days earlier for days. "Today by hour" is
  `bucket=hour&timezone=<IANA>`; "last 7 days by day" is `bucket=day` with
  `from` six days before `to`.

## The glance page

A new frontend route, `agentsmeter` (the page's name, always lowercase), built
for a phone first and usable on desktop. It has two tabs and reads existing or
new endpoints in parallel:

| Section                                         | Endpoint                                                              |
| ----------------------------------------------- | --------------------------------------------------------------------- |
| Limits tab: plan limits per account             | `GET /api/v1/limits?timezone=<IANA>`                                  |
| Limits tab: history of one limit                | `GET /api/v1/limits/history?account_id=&resource=&timezone=<IANA>`    |
| Limits tab: manual refresh                      | `POST /api/v1/limits/refresh?timezone=<IANA>`                         |
| Tokens tab: today by hour, 7 and 30 days by day | `GET /api/v1/usage/series?bucket=hour\|day&from=&to=&timezone=<IANA>` |
| How fresh the laptop's data is                  | `GET /api/v1/sync/status` (`remote_hosts[].last_sync`)                |

Layout, top to bottom:

1. Limits tab: one card per account: provider name and plan, then a bar per
   consumption resource (session, weekly, model-specific windows) with percent
   used and a reset countdown. Weekly bars also show `today_delta`. Balances
   (credits, extra usage) show as plain values.
1. Tokens tab: an hourly chart for today or a daily chart for 7 or 30 days,
   stacked by model, with the range total, estimated cost, and a short
   per-agent breakdown.
1. A footer line per source: "limits as of 3 min ago", "laptop synced 2 h ago".

Behavior:

- Every number carries its age. A `stale` account, a failed limits source, or a
  remote host with `last_error` shows a visible warning, not a silent old
  value.
- Refresh when the page becomes visible (`visibilitychange`) and on a manual
  pull or button. No background timers while hidden.
- Order accounts by highest utilization first, so the limit about to run out is
  on top.
- Follow `DESIGN.md`, reuse shared components, and add every string to all
  message catalogues.

## Installable page (PWA)

- Add `manifest.json` (served as `application/json`; Go's MIME table has no
  `.webmanifest`) with `display: standalone`, `start_url` pointing at the
  agentsmeter route, theme colors from the design tokens, and 192 px and 512
  px icons showing the wordmark's "a" in Gloock on the light ground. Add an
  `apple-touch-icon` link for iOS.
- Ship no service worker in the first version. iOS and current Chrome install a
  home-screen app from the manifest alone. A worker would add a second cache
  of the embedded UI that can outlive a daemon upgrade, and archive API
  responses are private data that must not be cached.
- The page is served over the tailnet HTTPS name, which satisfies the secure
  context that installation needs.
- Static assets, including the manifest, stay outside the auth gate, matching
  the current server. The page asks for the bearer token as the main UI does
  today. An installed iOS home-screen app has storage separate from Safari, so
  the token must be entered once inside the installed app.

## Operating it on the always-on Mac

1. Install OpenUsage or CrossBar, sign in to each provider **on that Mac**, and
   add it to Login Items so the menu bar app keeps refreshing. Do not copy
   tokens from another machine: two machines refreshing one OAuth refresh
   token can invalidate each other.
1. Install the CLI from the app's settings and run it once by hand. Accept any
   keychain prompt with "Always Allow" so the launchd-started daemon is not
   blocked by a dialog later.
1. Set `[limits] command` to the CLI's absolute path and restart the daemon.
1. On the phone, open the tailnet HTTPS address, enter the token, and add the
   page to the home screen.

Freshness chain: provider → menu bar app (every 5 min) → AgentsView job (every 5
min) → phone (on open). A reading on the phone is at most about 10 minutes old
while everything runs; past `expiresAt` it is flagged stale. If the menu bar app
quits, the readings age and turn stale, which the page shows.

## Testing

- Parser and job: a fake CLI script per case under `testdata` printing synthetic
  envelopes for both schemas, multiple accounts of one provider, missing
  resources, an unknown schema, exit codes 2 and 4, a hang past the timeout,
  and output over the 1 MiB cap. Assert stored rows and the source outcome.
- Storage: an older `fetched_at` never overwrites a newer row; a vanished
  account keeps its row.
- Storage: sample inserts ignore duplicates; samples older than 35 days are
  pruned; both tables survive a rebuild.
- Today's delta: a baseline before midnight, none before midnight, a mid-day
  weekly reset (by `resetsAt` and by a drop in `used`), and `resetsAt` wobble.
- API: `stale` is recomputed from `expires_at` at read time; a mirror-backed
  server reports the feature off; refresh is single-flight and the refresh
  command honors its 30-second guard.
- Series: every hour or day is present; hourly buckets sum to the daily totals
  that `getDailyUsageLegacy` reports; totals equal the sum of the buckets.
- Frontend: component tests for ordering, stale and error warnings, and missing
  resources rendered as absent rather than zero.

## Rollout

1. Daemon: config, job, tables, `GET /api/v1/limits`,
   `POST /api/v1/limits/refresh`, `GET /api/v1/usage/series` (built).
1. The agentsmeter route (built).
1. Manifest and icons (built).
1. Public docs: the `[limits]` section in `configuration.md` and the phone setup
   in `remote-access.md`.

Each step is usable on its own: step 1 already lets MCP clients or `curl` read
limits from the always-on Mac.

## Alternatives considered

- **Port the provider clients to Go.** Rejected: provider endpoints and sign-in
  flows change often, and OpenUsage and CrossBar already follow them. A port
  would need the same fixes on a second schedule.
- **Read the local HTTP API.** Gone in OpenUsage 0.8.
- **A separate phone app.** Rejected: it would need its own daemon, storage,
  auth, and tailnet exposure, while AgentsView already runs all four on the
  always-on Mac and already holds the token and cost data.
- **Hard-code CrossBar.** Rejected for the public default: the two CLIs share
  the envelope, so a configurable command keeps AgentsView independent of
  either app.

## Open questions

- Whether limit alerts belong here or in CrossBar.
- Whether CrossBar should gain a refreshing CLI mode so the menu bar app need
  not stay open. That is CrossBar work, outside this repository.

## Account switching

When a limit runs out, the phone page can move Claude Code, the Claude app, or
Codex on the always-on Mac to another account, so work continued through remote
control runs on an account with limit left.

- CrossBar owns the switch. Its `CrossBarSwitch` module is the one
  implementation: the CrossBar menu calls it directly, and `crossbar switch`
  exposes it to AgentsView. When agentsmeter moves into CrossBar it calls the
  module instead of the CLI, and the rules stay the same.
- `[limits] switch_command` (`["…/crossbar", "switch"]`) is run with no
  arguments after each limits run; its `crossbar.switch.v1` output marks each
  limits account `active` (signed in now) and `switchable` (a saved sign-in
  exists). The state is kept in memory, not stored: it describes the machine
  now, not a reading.
- A Claude account stands for two apps: Claude Code (its Keychain item and
  `~/.claude.json`) and the Claude app, whose Code tab runs Claude Code with
  the app's own sign-in (its `config.json` and claude.ai cookies). Switch
  moves every app of the provider that has a saved sign-in for the account,
  Claude Code first because it needs no restart; the Claude app is quit,
  swapped, and reopened, and the switch waits for its log to name the new
  account. An app with no saved sign-in for the account keeps its own.
- The Limits card shows a laptop icon left of each account an app is signed in
  to and a Switch button right of each account an app can be moved to, so
  while the two Claude apps disagree, both accounts show the icon and each
  offers Switch. `POST /api/v1/limits/switch` runs the command with the
  account id appended and returns the limits body with the new state.
- Accounts are matched by identity, not name: `accountUuid/organizationUuid` for
  Claude, `chatgpt_account_id/email` for ChatGPT, read from each CrossBar
  account's last reading and from Claude Code's Keychain item, the Claude
  app's `main.log`, or Codex's `auth.json`.
- The switch changes the machine that runs the command. A switch on another Mac
  waits for CrossBar's SSH multi-device support.

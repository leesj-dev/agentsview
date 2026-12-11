# Mobile limits glance: design

Status: proposal, not built. Fork-only until it has run in daily use.

## Goal

From a phone, open one installed page and see, for every coding-agent account:

- how much of each plan limit (5-hour session, weekly, and the other windows the
  provider reports) is used and when it resets;
- how many tokens and how much estimated cost today's sessions used;
- how old each of those numbers is.

The page must work while the laptop that ran the sessions is asleep or off. An
always-on Mac runs the AgentsView daemon, reaches the laptop over SSH remote
sync, and is published to the tailnet with `tailscale serve`. The phone reads
that daemon over the tailnet.

## Non-goals

- Fetching limits from provider APIs inside AgentsView. Providers change their
  private usage endpoints and sign-in flows often; OpenUsage tracks those
  changes, and AgentsView reads its output instead.
- Push notifications, threshold alerts, and limit history charts. They need a
  service worker or a history table that nothing uses yet.
- Serving limits from PostgreSQL or ClickHouse mirrors.

## Two kinds of data

|                         | Today's tokens and cost                        | Remaining plan limits                                              |
| ----------------------- | ---------------------------------------------- | ------------------------------------------------------------------ |
| Origin                  | Session transcripts on each machine            | The provider's account-level usage endpoint                        |
| Already in AgentsView   | Yes, through local sync and SSH remote sync    | Only per-session readings (`PlanUsageView`), not the current value |
| While the laptop is off | Shows everything synced before it went offline | Account-level, so the always-on Mac can read it                    |
| New work                | A phone-sized view                             | A reader for the limits CLI, storage, an API, and the view         |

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
interval = "5m"
timeout = "15s"
```

- The section is off when `command` is empty, which is the default.
- Use an absolute path. The launchd agent's `PATH` usually lacks
  `/usr/local/bin`.
- Run the command directly with `exec.CommandContext`, no shell and no
  arguments, so it prints every account. Cap stdout at 1 MiB and discard
  stderr beyond a short excerpt for the status message.

### Scheduling

Add one `poller.Job` named `limits` at daemon startup when the section is on
(see [Background work](../agents/background-work.md)). The scheduler owns
jitter, backoff, and cancellation. The job takes the daemon context, so a
stopped daemon kills a hung command. The configured `timeout` bounds each run. A
config reload that changes `[limits]` takes effect on restart, matching the rule
that jobs are fixed at startup.

### Storage

Add one SQLite table with a non-destructive migration:

```sql
CREATE TABLE IF NOT EXISTS plan_limit_accounts (
  account_id     TEXT PRIMARY KEY,   -- providers key, e.g. codex@1a2b3c4d
  provider_kind  TEXT NOT NULL,      -- part before '@'
  display_name   TEXT NOT NULL,
  plan           TEXT,
  fetched_at     TEXT NOT NULL,      -- RFC 3339 from the envelope
  expires_at     TEXT NOT NULL,
  resources_json TEXT NOT NULL,      -- resources object as received
  source_schema  TEXT NOT NULL,
  observed_at    TEXT NOT NULL       -- when AgentsView last saw this account
);
```

- Upsert a row only when the incoming `fetched_at` is newer than the stored one.
  An older reading never overwrites a newer one.
- Keep accounts that disappear from the output; the API marks them by
  `observed_at`. Removing an account in the app should not erase the last
  reading without a trace. A later cleanup can drop rows unseen for 30 days.
- Store the latest reading only. A history table waits until a chart or alert
  uses it.
- Source status (last run time, outcome, error excerpt, last schema seen) stays
  in memory with the poller status. It resets on restart, and the next run
  refills it within one interval.

### API

`GET /api/v1/limits`, behind the normal `require_auth` bearer check:

```json
{
  "source": {
    "enabled": true,
    "last_run_at": "2026-07-13T01:40:05Z",
    "outcome": "ok",
    "message": "",
    "schema": "crossbar.limits.v2"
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
      "resources": { "session": { "kind": "consumption", "unit": "percent", "used": 42, "limit": 100, "remaining": 58, "utilization": 0.42, "resetsAt": "2026-07-13T06:00:00Z", "windowSeconds": 18000 } }
    }
  ]
}
```

- `outcome` is one of `off`, `ok`, `no_data`, `config_error`, `failed`,
  `unknown_schema`.
- `resources` passes through unchanged so a new resource key from OpenUsage or
  CrossBar reaches the page without a daemon change.
- Mirror-backed servers return `source.enabled: false` and no accounts.
- Add the route to the generated API client and the MCP server only when a
  consumer needs it; the page is the only consumer at first.

## The glance page

A new frontend route, `glance`, built for a phone first and usable on desktop.
It reads three existing or new endpoints in parallel:

| Section                                               | Endpoint                                                            |
| ----------------------------------------------------- | ------------------------------------------------------------------- |
| Plan limits per account                               | `GET /api/v1/limits`                                                |
| Today's tokens and estimated cost, by agent and model | `GET /api/v1/usage/summary?from=<today>&to=<today>&timezone=<IANA>` |
| How fresh the laptop's data is                        | `GET /api/v1/sync/status` (`remote_hosts[].last_sync`)              |

Layout, top to bottom:

1. One card per account: provider name and plan, then a bar per consumption
   resource (session, weekly, model-specific windows) with percent used and a
   reset countdown. Balances (credits, extra usage) show as plain values.
1. Today's totals: tokens, estimated cost, and a short per-agent breakdown.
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

- Add `manifest.webmanifest` with `display: standalone`, `start_url` pointing at
  the glance route, theme colors from the design tokens, and 192 px and 512 px
  icons generated from the existing favicon. Add an `apple-touch-icon` link
  for iOS.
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
- API: `stale` is recomputed from `expires_at` at read time.
- Frontend: component tests for ordering, stale and error warnings, and missing
  resources rendered as absent rather than zero.

## Rollout

1. Daemon: config, job, table, `GET /api/v1/limits`.
1. Glance route.
1. Manifest and icons.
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

- Whether limit history (for burn-rate charts or alerts) belongs here or in
  CrossBar.
- Whether CrossBar should gain a refreshing CLI mode so the menu bar app need
  not stay open. That is CrossBar work, outside this repository.

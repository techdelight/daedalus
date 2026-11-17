# Chat interface — project plan

**Status:** PLANNED. Starts once
[`chat-interface-requirements.md`](chat-interface-requirements.md) is
approved; phase numbering here is independent of the forge roadmap's.
**Date:** 2026-11-15
**Scope:** deliver the Telegram chat interface the requirements describe —
notifier, queries, approvals — with a Slack adapter as a final phase that is
scheduled only if still wanted by then.
**Planning authority:** when a phase is scheduled it becomes `BACKLOG.md` /
`SPRINTS.md` items; this document orders the work and defines what "done"
means per phase, it does not hold a competing backlog.

## 1. Outcome

A `daedalus chat` process runs on the host next to the daemons. Within
seconds of a task entering awaiting-approval, the operator's phone shows a
message saying which task and why; two taps later the task is approved, and
the confirmation in chat reflects the state read back from the control
daemon. Restarting the process, the daemon, or both loses nothing and
re-sends nothing.

## 2. Existing implementation vs. the actual change

| Existing area | Reuse | Required change |
|---|---|---|
| `internal/control/client.go` — Go client over the Unix socket | as-is: dial the human socket (`DefaultSocketPath`, defined in `internal/control/daemon.go`) | a client method for the new events read |
| `internal/control/service.go` — `TaskAPI` | as-is for everything except events | **one new read-only operation** (decision D4): a global events read with a since-seq cursor, each row carrying its resolved owning task id. `TaskEvents(id)` is today deliberately the only event-facing operation on the interface — the addition crosses that boundary and is decided, not discovered |
| `internal/control/scope.go` — `callerScope` | the per-listener authority wrapper; `ResolveProposal` already shows the human-only idiom (inline caller check, `ReasonForbidden`) | the new read is **human-only** (see D4): the `ResolveProposal` idiom applied to a read, in a reads block that today delegates everything untiered. This row is where point-of-authority for the operation gets decided — not an incidental compile fix |
| `internal/control/daemon.go` | the existing route pattern | one route for the new operation |
| `internal/web/control.go` | the existing handler-per-operation pattern | one handler for the new operation. `TestControlSurface_CoversEveryOperation` (`internal/web/control_test.go`) reflects over `TaskAPI` and forces either a handler or an explicitly documented empty-route exemption; we take the handler — a global events read is useful in the Ledger too, and declining would create that table's first-ever exemption |
| `internal/control/operations.go` — `Admits`, `RemediesFrom` | as-is: drives which buttons/commands are offered | none |
| `internal/control/store.go` — `Event.Seq`, `ListEvents` | the cursor premise holds store-side: the global log is already ordered by seq ascending; `ListEventsForTask` already writes the task→job→artifact join | a since-seq store query backing the new operation, projecting the owning task id by inverting that join |
| `internal/web/ledger_browser_test.go` — `scriptedPlane` | — | compile-forced: the `TaskAPI` fake grows the method (trivial, listed so Phase 1's count is honest) |
| `internal/auth` | not reused — web token and chat allowlist are separate identity domains | none |
| `config.json` handling | the `auth-token` storage pattern | new keys: bot token, chat-id allowlist, cursor location |
| `cmd/daedalus` | subcommand wiring pattern | new `daedalus chat` subcommand |
| — | — | **new** `internal/chat`: event tailer, command router, message rendering, confirm flow |
| — | — | **new** `internal/chat/telegram`: the one messenger adapter (long poll, send, edit, inline keyboards) |

Daemon-side the change is exactly one new read-only listing operation, and
it fans out mechanically across seven layers: `TaskAPI`, store query,
daemon route, client method, Ledger handler, the `callerScope` authority
decision, and the compile-forced test fake. The TUI is untouched.

## 3. Invariants

Non-negotiable across all phases; each phase's drill re-checks the ones it
touches.

1. **Truthful completion.** Chat reports state read back after an operation,
   never an optimistic echo. A failed call reads as a failed call.
2. **No authority invention.** The process holds `CallerHuman` via the human
   socket and can do exactly what `TaskAPI` admits — no shell, no agent
   socket, no side channel.
3. **Allowlist before routing.** Every incoming update is checked against
   the chat-id allowlist before any command parsing or callback handling.
4. **Cursor durability.** At-least-once delivery with `Event.Seq` dedup;
   restarts resume, never replay as a flood, never skip. The never-skip
   half rests on the store's serialized writes — pinned in D4 (§11).
5. **Zero new dependencies** through Phase 4. The Telegram adapter is
   `net/http` + `encoding/json`. Phase 5 may argue for a Slack SDK on its
   own merits.
6. **Text is data.** Nothing typed in chat reaches a shell, a session, or a
   steering payload.

## 4. Phase 1 — the events operation, the vocabulary, the notifier spike

The requirements name moments ("awaiting approval", "job failed"); the
control daemon emits an enum. This phase closes that mapping before any
messenger code exists, because it is the place a mismatch would be found.
It also carries the project's only daemon-surface change, already known
precisely (§2): the global events read does not exist today — `TaskAPI`
exposes per-task `TaskEvents` and nothing else event-shaped — so the phase
implements it rather than discovering whether it is needed.

### Work

- Implement D4 (decided before the phase starts): the global events read on
  `TaskAPI` — read-only, ordered by seq, since-seq + limit parameters, no
  write counterpart, preserving the interface's "immutable through the API"
  property, each row carrying its resolved owning task id (projection
  store-side, per D4). Fan-out per §2: store query, daemon route, client
  method, Ledger handler, the human-only caller check in `callerScope`,
  and the compile-forced test fake. The since-seq + limit shape is
  deliberately cheap against the store: `seq` is the rowid (`INTEGER
  PRIMARY KEY AUTOINCREMENT`), so the query is a bounded rowid range scan.
- Pin the assumption the cursor's no-skip guarantee rests on (stated in
  D4): the store serializes everything through one connection
  (`db.SetMaxOpenConns(1)` in `internal/control/store.go`). Ship a comment
  at that line naming the notifier dependency, and the guard test — an
  in-package assertion that `store.db.Stats().MaxOpenConnections == 1`,
  with the no-skip dependency named in its comment; no reflection, no
  build tags. The drill below cannot catch a widened pool, because a
  single-writer system can't produce the interleaving that breaks it.
- Inventory the event moments and classify each: notify / ignore /
  missing-moment. The kind set is a closed const list of sixteen in
  `internal/control/store.go`, so the table's size is known up front — but
  the key is **(kind, to-state)**, not kind alone: "awaiting approval" is
  `EventTransition` with `to_state = approval_required`, not a kind, and a
  kind-only table either over-notifies on every transition or loses the
  approval moment. `to-state` stays empty for kinds that aren't
  transitions. Read the emitters, not the docs — concretely: the events
  table's own schema comment still lists six kinds of the sixteen. The
  table also carries a stated row for task-less events (project- and
  queue-scoped, empty owning task id) — what the notifier does with those
  is decided here, not left to the implementer.
- Build the tailer as `daedalus chat --dry-run`: tail the event log via the
  new operation to stdout with a persisted cursor, no messenger attached.
  Pick the poll cadence against the single-connection store — the tailer
  competes with dispatch and verification for that connection — and record
  the number with its reason, so it isn't re-litigated later as a mystery.

### Deliverables

- The events operation, with tests at each layer of the fan-out — among
  them one that the agent socket is **refused** the operation with
  `ReasonForbidden`, the assertion `waiver_test.go` and
  `budgetamend_test.go` already make for their human-only writes — plus
  the single-connection comment and its guard test.
- A table in this repo's docs: (kind, to-state) → notify/ignore, plus any
  missing-moment findings with their proposed (read-only) additions.
- The working dry-run tailer with cursor persistence and a stated cadence.

### Exit checkpoint

A scripted drill in the style of `scripts/spike-forge-contract.sh`,
assertion-counted so a skipped block cannot read as green: generate a known
event sequence, kill and restart the tailer mid-stream, assert every event
observed exactly once and the cursor file matches the last seq.

## 5. Phase 2 — Telegram transport and notifications

Outbound only: after this phase the bot speaks, but listens to nothing except
its own long poll.

### Work

- `internal/chat/telegram`: `getUpdates` long polling with backoff and
  jitter, `sendMessage`, `editMessageText`, `answerCallbackQuery` — raw
  `net/http`.
- Config: bot token and allowlist in `config.json` per requirement R4.3/R4.1.
- Render the Phase 1 notify-set as messages per R1.3: id, objective, state,
  the ask.
- Digest behavior: a backlog on reconnect collapses to one summary message.

### Deliverables

- Live bot delivering real notifications from a real board.
- Non-allowlisted senders measurably get nothing.

### Exit checkpoint

A live drill against a real Telegram bot: drive a task to
awaiting-approval, see the notification arrive; stop the process, generate
several events, restart, see one digest; message the bot from a
non-allowlisted account, observe silence and a log line.

## 6. Phase 3 — read commands

### Work

- Command router in `internal/chat`: `/status`, `/approvals`, `/task <id>`,
  anything else → help text (requirement R4.4).
- `/status` is one `ProgrammeBoard` call plus a client-side group-by
  `Project`: `BoardCard` already carries task id, project, objective,
  state, `BlockedOn` / `Unsatisfiable`, and `QueuedForCapacity`, so
  "waiting on what" keeps the dependency-versus-capacity distinction a
  one-line phone summary would otherwise flatten — no per-task follow-up
  calls, none of the O(tasks) concern that shaped D4. This is why the
  phase is sized small.
- The renderer is an allowlist by construction (R4.6): each message is
  built from named fields — task id, objective, state, `BlockedOn`,
  `Unsatisfiable`, `QueuedForCapacity` — never by filtering a payload. A
  field nobody asks for cannot leak, including human-only fields that
  don't exist yet; the two that do (`BoardCard.RepoPath`,
  `TargetView.RepoPath`) are marked only by comments, which is exactly why
  a denylist would drift. Same derive-don't-enumerate standard as the
  `/task` affordances below.
- `/task` renders admissible operations from `Admits`/`RemediesFrom` — no
  hand-kept list (the repo has been burned by enumerated checks drifting
  from the code; derive, don't enumerate).

### Exit checkpoint

Against a prepared board with tasks in several states: each command's output
matches what the Ledger shows for the same board; `/task` on each state
offers exactly the operations the Ledger offers; no rendered message
contains a host path from the payload; an unknown command answers with help
and nothing else.

## 7. Phase 4 — approvals

The privileged step, last among the Telegram phases on purpose: by now the
transport, identity boundary, and rendering have history.

### Work

- Inline-keyboard approve/reject on approval notifications and `/approvals`
  output, with the two-step confirm of R3.2.
- Execute via `TaskAPI`; report the read-back state (R3.3).
- Callback idempotency (R3.4) takes the shape the daemon already decided,
  and it differs per action: approve is idempotent at the source
  (`OpApprove` admits `approved`; a second call returns the task and emits
  nothing) and needs no handling. A second reject refuses with a state
  error — so on any refusal, read the state back and compare it to the
  action's intent: already `rejected` after a reject means "already
  rejected", not "failed". No callback-id store; one read-back comparison.
- A refused callback's `StateError` already carries
  `Remedies: RemediesFrom(...)` — the same computed affordance list the
  Phase 3 `/task` rendering displays — so the refusal message says what is
  possible from the current state without a second call.
- Reject-reason flow per decision D1.

### Exit checkpoint

A live drill on a real board: approve from the phone and verify the task's
state via `daedalus task` CLI, not just the chat echo; double-tap approve
and verify a single state transition in the event log; double-tap
**reject** — the non-idempotent side, the one that can misreport — and
verify the second tap answers "already rejected" while the log still shows
exactly one rejection; attempt the callback from a non-allowlisted chat and
verify no transition; kill the daemon, tap approve, verify the chat message
reports the failure truthfully.

## 8. Phase 5 (optional) — Slack adapter

Scheduled only if Slack is still wanted when the Telegram interface has
real usage behind it.

### Work

- Extract the adapter boundary from what Phases 2–4 actually needed (send,
  edit, buttons, updates) — the interface is carved from two consumers'
  reality, not designed in advance.
- Socket Mode client, Block Kit rendering; the SDK-versus-hand-rolled call
  is made here, against invariant 5's successor.

### Exit checkpoint

The Phase 2–4 drills, re-run green on Slack.

## 9. Sequencing

Strictly 1 → 2 → 3 → 4; 5 floats. Rough sizes: Phase 1 medium — it carries
the daemon-surface change, its seven-layer fan-out, and the human-only
authority check — Phase 2 medium,
Phase 3 small, Phase 4 medium, Phase 5 medium. Phase 1 is the only one that
changes anything daemon-side (the D4 events operation), so daemon review
load concentrates at the start.

## 10. Risks

- **The event vocabulary doesn't name human moments.** Likeliest real risk;
  that is why Phase 1 is the inventory and nothing else. Worst case it
  yields a short list of read-only emitter additions, reviewed before any
  messenger work builds on them.
- **D4 is declined.** If the deliberate one-event-operation boundary on
  `TaskAPI` is kept, the notifier's only fallback is per-task `TaskEvents`
  polling — O(tasks) round trips, no cursor, blind to entities it didn't ask
  about — which cannot meet R1.2's no-loss guarantee. The honest consequence
  would be descoping the notifier, not building it on that fallback anyway.
  That is why D4 closes before Phase 1, not inside it.
- **Long-poll flakiness from the host network.** Backoff with jitter; the
  cursor makes every reconnect safe by construction.
- **Localhost Ledger links are dead on a phone.** Decision D2 — default to
  no links, add an external-URL knob when there is a URL worth sending.

## 11. Decisions to close (before the phase that needs them)

- **D4** (before Phase 1): add a global events read to `TaskAPI`. The
  interface's comment names `TaskEvents` "the only event-facing operation"
  — that reads as a boundary drawn on purpose, and this project asks to
  cross it, so the crossing is decided here rather than slipped in as
  Phase 1 plumbing. Recommend yes, shaped as the narrowest thing the
  notifier needs: read-only, global, seq-ordered, since-seq + limit, no
  append/amend/delete counterpart — the immutability the comment protects
  is untouched — and **each row carries a resolved owning task id**,
  projected store-side. Without it the operation hands the notifier rows it
  cannot render under R1.3: "job failed" is an event on
  `entity_type = 'job'`, and no client path resolves a job to its task
  short of a `TaskStatus` sweep over every task — the same O(tasks)
  fallback §10 rejects, one layer down. The store already writes this join
  in the other direction (`ListEventsForTask` fans a task out to its jobs
  and artifacts); the projection inverts it where the SQL already lives.
  Events stay immutable — the task id rides the response type, not the
  row. Project- and queue-scoped events have no owning task and carry an
  empty task id; what the notifier does with those is a stated row of the
  §4 notify-set table, not an implementer's guess. The alternative is
  rejected in §10.
  The operation is **human-only**, and D4 says so because the default
  would decide otherwise, silently: remote callers reach `TaskAPI` through
  `callerScope`, whose reads block delegates every read untiered — reads
  are free to agents by construction (`agentAuthority`'s comment: anything
  absent is allowed for reads; only writes are listed and table-tested).
  Every read free today is either scoped to an id the caller already named
  or a deliberately thin aggregate (`PlaneStatus`: counts and limits only,
  no project names the caller could not already list). A global,
  seq-ordered log is the opposite — every project name, objective,
  rejection reason, actor, and note across the whole board's history — and
  it would arrive as a side effect of a notifier feature. The chat process
  never needs agent access (R4.2: it dials the human socket), so
  human-only costs this project nothing. The mechanism is precedented in
  the same file: `ResolveProposal` is human-only via an inline caller
  check returning `ReasonForbidden` — the rejection reason whose stated
  meaning is "the caller class may not perform this operation at all, and
  may not propose it either". D4 copies that three-line idiom onto the new
  method in the reads block; what is new is the application, not the
  mechanism — this would be the interface's first human-only **read** (the
  precedent is a write). A third option exists and is declined with
  reasons: the two nearest cross-project reads (`ProjectTargets`,
  `ProgrammeBoard`) answer sensitivity by caller-scoped rendering — the
  agent gets a reduced view, not a refusal. A redacted event row (seq,
  kind, to-state, owning task id; no objectives, notes, or rejection
  reasons) would be a legitimate agent read, but no agent consumer exists
  and this project needs none, so the narrowest change wins — redaction
  can arrive with the consumer that wants it, the same reasoning that
  holds the Slack adapter boundary until its second consumer. One assumption is
  load-bearing and is part of the decision: a since-seq cursor over an
  autoincrement column can silently skip under concurrent writers (seq is
  allocated at insert but visible at commit, so a reader polling between
  two out-of-order commits advances past the unseen row). That cannot
  happen here solely because the store serializes everything through one
  connection (`db.SetMaxOpenConns(1)`); D4 ships with that line commented
  and guarded by a test, so a future pool-size change cannot quietly break
  invariant 4.
- **D1** (before Phase 4): is a reason required on reject? Recommend yes —
  the Ledger requires one, and chat should not be the lower-friction way to
  reject work unexplained.
- **D2** (before Phase 2): links in messages. Recommend omit by default,
  optional `external-url` config knob.
- **D3** (before Phase 2): process model. Recommend its own `daedalus chat`
  subcommand/process — shared fate with nothing, per requirement N2 — over
  hosting it inside the web server.

## 12. Acceptance

The feature is done when, on a live board with a real bot:

- [ ] R1: each notify-set moment produces exactly one message with id,
      title, state, and the ask (Phase 2 drill).
- [ ] R1.2: the kill/restart drill shows no loss, no flood (Phases 1, 2).
- [ ] R2: `/status`, `/approvals`, `/task` match the Ledger on the same
      board (Phase 3 drill).
- [ ] R3: approve and reject work from the phone, two-step, idempotent,
      truthfully reported, verified outside chat (Phase 4 drill).
- [ ] R4: the allowlist holds at every entry point — messages, commands,
      callbacks (Phases 2–4 drills).
- [ ] N3: `go.mod` diff across Phases 1–4 is empty.

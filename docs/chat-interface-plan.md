# Chat interface — project plan

**Status:** In progress — Phase 1 shipped (Sprint 72, reviewed as
techdelight/daedalus#1); Phase 2 under way (Sprint 73, designed in
[`chat-phase2-design.md`](chat-phase2-design.md)).
[`chat-interface-requirements.md`](chat-interface-requirements.md) was
approved 2026-11-27; of §11's decisions, D2–D5 are closed, D1 closes
before Phase 4. Phase numbering here is independent of the forge
roadmap's.
**Date:** 2026-11-15
**Revised:** 2026-11-27 — requirements R5 (topic-per-project): D4 rows gain
an owning project, D5 added (topic lifecycle), Phases 2–4 pick up routing,
command scoping, and the group-member callback drill. R5 was approved
with the rest of the requirements on 2026-11-27 (reviewed as PR #8 on
the forge).
**Scope:** deliver the Telegram chat interface the requirements describe —
notifier, queries, approvals — with a Slack adapter as a final phase that is
scheduled only if still wanted by then.
**Planning authority:** when a phase is scheduled it becomes `BACKLOG.md` /
`SPRINTS.md` items; this document orders the work and defines what "done"
means per phase, it does not hold a competing backlog.

## 1. Outcome

A `daedalus chat` process runs on the host next to the daemons. Within
seconds of a task entering awaiting-approval, the operator's phone shows a
message — in that project's own topic — saying which task and why; two taps
later the task is approved, and the confirmation in chat reflects the state
read back from the control daemon. Restarting the process, the daemon, or
both loses nothing and re-sends nothing. Each project reads as its own
thread; quieting one project is a long-press on its topic in Telegram, not
a bot feature (requirement R5).

## 2. Existing implementation vs. the actual change

| Existing area | Reuse | Required change |
|---|---|---|
| `internal/control/client.go` — Go client over the Unix socket | as-is: dial the human socket (`DefaultSocketPath`, defined in `internal/control/daemon.go`) | a client method for the new events read |
| `internal/control/service.go` — `TaskAPI` | as-is for everything except events | **one new read-only operation** (decision D4): a global events read with a since-seq cursor, each row carrying its resolved owning task id **and owning project** (what R5 routes on). `TaskEvents(id)` is today deliberately the only event-facing operation on the interface — the addition crosses that boundary and is decided, not discovered |
| `internal/control/scope.go` — `callerScope` | the per-listener authority wrapper; `ResolveProposal` already shows the human-only idiom (inline caller check, `ReasonForbidden`) | the new read is **human-only** (see D4): the `ResolveProposal` idiom applied to a read, in a reads block that today delegates everything untiered. This row is where point-of-authority for the operation gets decided — not an incidental compile fix |
| `internal/control/daemon.go` | the existing route pattern | one route for the new operation |
| `internal/web/control.go` | the existing handler-per-operation pattern | one handler for the new operation. `TestControlSurface_CoversEveryOperation` (`internal/web/control_test.go`) reflects over `TaskAPI` and forces either a handler or an explicitly documented empty-route exemption; we take the handler — a global events read is useful in the Ledger too, and declining would create that table's first-ever exemption |
| `internal/control/operations.go` — `Admits`, `RemediesFrom` | as-is: drives which buttons/commands are offered | none |
| `internal/control/store.go` — `Event.Seq`, `ListEvents` | the cursor premise holds store-side: the global log is already ordered by seq ascending; `ListEventsForTask` already writes the task→job→artifact join | a since-seq store query backing the new operation, projecting the owning task id by inverting that join, and the owning project one hop further (D4) |
| `internal/web/ledger_browser_test.go` — `scriptedPlane` | — | compile-forced: the `TaskAPI` fake grows the method (trivial, listed so Phase 1's count is honest) |
| `internal/auth` | not reused — web token and chat allowlist are separate identity domains | none |
| `config.json` handling | the `auth-token` storage pattern | new keys: bot token, chat-id allowlist, forum group id (D5), cursor location |
| `cmd/daedalus` | subcommand wiring pattern | new `daedalus chat` subcommand |
| — | — | **new** `internal/chat`: event tailer, command router, message rendering, confirm flow, project → topic registry (persisted beside the cursor, D5) |
| — | — | **new** `internal/chat/telegram`: the one messenger adapter (long poll, send-into-topic, edit, inline keyboards, topic creation) |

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
   Both promises presume a surviving cursor: a notifier starting with no
   cursor file begins at the latest seq, not at zero — D4 fixes that
   initial value and why — so never-skip is a promise about a running
   notifier, not about history from before a lost cursor.
5. **Zero new dependencies** through Phase 4. The Telegram adapter is
   `net/http` + `encoding/json`. Phase 5 may argue for a Slack SDK on its
   own merits.
6. **Text is data.** Nothing typed in chat reaches a shell, a session, or a
   steering payload.
7. **Routing is not authority.** The topic a command arrives in scopes what
   the command means (R5.4) — never what its sender may do. The allowlist
   check of invariant 3 runs before and ignores topic context.
8. **Mute never hides a decision.** Per-topic mute shapes what interrupts
   the operator, never what a query returns: a General-topic `/approvals`
   lists every pending decision, muted projects included (R5.2). This is
   the invariant that keeps topics from being worse than the flat chat
   they replace — the one failure mode that would make them so is a muted
   project sitting blocked and invisible.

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
  property, each row carrying its resolved owning task id **and owning
  project** (projection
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
  table also carries a stated row for task-less events (empty owning task
  id): project-scoped rows still carry their owning project and route to
  its topic; queue-scoped rows carry neither and route to General (R5.1) —
  whether each of them notifies at all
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
  jitter, `sendMessage` (carrying `message_thread_id`), `editMessageText`,
  `answerCallbackQuery`, `createForumTopic` — raw
  `net/http`, still zero new dependencies (invariant 5). This list is the
  phase family's vocabulary; `editMessageText` and `answerCallbackQuery`
  are BUILT in Phase 4 with their consumer and `reply_markup`
  (chat-phase2-design.md §2.3), so Phase 2 ships the three calls it uses.
- Config: bot token, allowlist, and the forum group id in `config.json`
  per requirements R4.3/R4.1 and decision D5. Setup is a documented
  one-time step: create a forum supergroup, add the bot as admin with
  `can_manage_topics`.
- Topic registry per D5: project → topic id, persisted beside the cursor;
  first message for an unknown project creates its topic; a send into a
  hand-deleted topic fails, is recreated once, and says so.
- Routing per R5.1: task- and project-scoped messages into the owning
  project's topic (the D4 row carries the project — no lookup); queue-scoped
  messages and the digest into General.
- Render the Phase 1 notify-set as messages per R1.3: id, objective, state,
  the ask. The project is the topic, not message text.
- Digest behavior: a backlog on reconnect collapses to one summary message
  in General, counting per project.

### Deliverables

- Live bot delivering real notifications from a real board, each in its
  project's topic.
- Non-allowlisted senders measurably get nothing.

### Exit checkpoint

A live drill against a real Telegram bot, run in order — later steps
depend on state earlier ones create — with one assertion per step, so a
skipped step cannot read as green (Phase 1's standard, applied to the
live drill):

1. Drive a task to awaiting-approval: the notification arrives in that
   project's topic.
2. Drive an event in a **second** project, one with no topic yet: the
   topic appears. (Step 1 already created the first project's topic, so
   only a different project asserts creation on first use.)
3. Delete that topic by hand, drive another event: the topic is
   recreated and opens with the stated history-was-lost notice.
4. Remove the whole state directory and restart against the same group:
   the one-time no-registry announcement appears in General.
5. Restart again with no event in between: no second announcement.
6. Drive one event: the duplicate topic appears beside the original.
7. Same event, asserted separately: no replay of older events — the D4
   start-from-latest rule, observed.
8. Same event, asserted separately: **no** orphaned-history notice — a
   lazy registry fails exactly here, by misreading the quiet-board
   restart of step 5 as a loss.
9. Delete the cursor file alone and restart: the cursor-lost
   announcement appears in General. Depends on step 6 having written a
   registry entry — the surviving registry is what makes this loss
   detectable.
10. Stop the process, generate several events, restart: one digest in
    General.
11. Message the bot from a non-allowlisted account: the assertion is the
    log line naming the allowlist as the refusal reason — the line, not
    the silence, because silence is also what ordinary group text from
    an allowlisted account earns (R4.4).

## 6. Phase 3 — read commands

### Work

- Command router in `internal/chat`: `/status`, `/approvals`, `/task <id>`;
  non-commands follow R4.4's split — help text in a private chat and for
  an unrecognized `/command` anywhere, **silence for ordinary group
  text**. The silence branch is forced, not chosen here: D5 makes the bot
  a group admin (topic creation requires `can_manage_topics`, and any
  granted right makes a bot an administrator), and Telegram exempts admin
  bots from privacy mode — so the transport filters nothing in a group,
  R4.4 is entirely the router's job, and a help reply to every stray line
  would answer each note the operator types into a topic.
- Topic scoping: the incoming topic id, reverse-looked-up in the D5
  registry, scopes the command to its project (R5.4); General or a private
  chat means global. A non-General topic the registry cannot resolve is
  answered with "I don't know which project this topic is" plus the
  `/status <project>` escape hatch — never silently answered globally
  (invariant 1 applied to scope; D5 states why misses can happen and how
  the registry heals). Scoping follows the allowlist check, never precedes
  it (invariant 7).
- `/status` is one `ProgrammeBoard` call plus a client-side group-by
  `Project`: `BoardCard` already carries task id, project, objective,
  state, `BlockedOn` / `Unsatisfiable`, and `QueuedForCapacity`, so
  "waiting on what" keeps the dependency-versus-capacity distinction a
  one-line phone summary would otherwise flatten — no per-task follow-up
  calls, none of the O(tasks) concern that shaped D4. This is why the
  phase is sized small. Topic-scoped (or `/status <project>`), it is the
  same call filtered to one project client-side.
- `/approvals` in General is always complete across projects, muted or not
  (R5.2, invariant 8); in a project's topic it scopes like everything else
  — scoping is the reader asking, which is the opposite of mute hiding.
- The renderer is an allowlist by construction (R4.6): each message is
  built from named fields — task id, project, objective, state, `BlockedOn`,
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
matches what the Ledger shows for the same board; `/status` inside a
project's topic matches the Ledger filtered to that project; `/approvals`
in General lists a muted project's pending approval (R5.2's completeness,
demonstrated); `/task` on each state
offers exactly the operations the Ledger offers; no rendered message
contains a host path from the payload; an unknown command answers with help
and nothing else; ordinary group text from an allowlisted account earns
silence and nothing else — R4.4's negative branch, drilled because a
negative behavior is exactly what gets implemented as a forgotten branch;
a command typed in a topic the operator created by hand — never in the
registry, so no sabotage is needed to stage this — answers
"I don't know which project this topic is" and never answers globally.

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
exactly one rejection; attempt the callback from a non-allowlisted account
**that is a member of the group** — topics put the inline keyboard in front
of every member, the exposure R5.6 names, so this drill uses a second
account inside the group, not a stranger outside it — and
verify no transition; kill the daemon, tap approve, verify the chat message
reports the failure truthfully.

## 8. Phase 5 (optional) — Slack adapter

Scheduled only if Slack is still wanted when the Telegram interface has
real usage behind it.

### Work

- Extract the adapter boundary from what Phases 2–4 actually needed (send,
  edit, buttons, updates, and the routing seam — "where does this message
  go", a topic id on Telegram, one channel per project on Slack per R5) —
  the interface is carved from two consumers'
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
- **Forum topics are a Telegram feature with edges.** Creation needs the
  bot to be a group admin with `can_manage_topics`; a hand-deleted topic
  invalidates the stored id (caught by the send failure, recreated once —
  D5). Worst case — forum groups prove unreliable or unpleasant — the
  fallback is one plain group with a `#<project>` hashtag prefixed by the
  renderer: Telegram's hashtag search becomes the per-project view, native
  mute coarsens to the whole group, and nothing else in the design moves,
  because routing is confined to the adapter's send call and the D5
  registry. The fallback trades away exactly R5.2 and R5.3's quality, which
  is why it is a fallback.

## 11. Decisions — closed, and those still to close before their phase

- **D4** (before Phase 1): add a global events read to `TaskAPI`. The
  interface's comment names `TaskEvents` "the only event-facing operation"
  — that reads as a boundary drawn on purpose, and this project asks to
  cross it, so the crossing is decided here rather than slipped in as
  Phase 1 plumbing. **Decided yes** — closed 2026-11-27 with the
  operator's go-ahead to schedule Phase 1, which cannot be pulled into
  `SPRINTS.md` without it — shaped as the narrowest thing the
  notifier needs: read-only, global, seq-ordered, since-seq + limit, no
  append/amend/delete counterpart — the immutability the comment protects
  is untouched — and **each row carries a resolved owning task id and
  owning project**,
  projected store-side. Without the task id the operation hands the
  notifier rows it
  cannot render under R1.3: "job failed" is an event on
  `entity_type = 'job'`, and no client path resolves a job to its task
  short of a `TaskStatus` sweep over every task — the same O(tasks)
  fallback §10 rejects, one layer down. Without the project it hands the
  notifier rows it cannot **route** under R5.1 — the same argument one
  field over, since resolving task → project client-side is again a
  `TaskStatus` call per event. The store already writes this join
  in the other direction (`ListEventsForTask` fans a task out to its jobs
  and artifacts); the projection inverts it where the SQL already lives,
  and the project is the same join one hop further — tasks carry their
  project, and project-scoped events name theirs directly.
  Events stay immutable — both ids ride the response type, not the
  row. Queue-scoped events own neither and carry both empty; what the
  notifier does with those is a stated row of the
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
  D4 also fixes the cursor's **initial value**, a gap D5's cold-start case
  made visible: with no cursor file — fresh install or lost state
  directory, indistinguishable per D5 — the tailer starts from the
  **latest** seq, never zero. The third absent-cursor case, cursor alone
  with the registry surviving, is distinguishable and handled below.
  Zero on a mature board would replay the
  whole history, and under R5 do worse than replay it: the registry heals
  forward, so every project that ever emitted an event would get a topic
  on first start, dead ones included, right behind the cold-start
  announcement. Latest is correct for the fresh install and an accepted
  loss after a wipe — a cold start has no claim to history it never saw.
  The choice cannot be made by detection (D5 establishes the two states
  are indistinguishable), so it is stated here with its consequence
  accepted, and invariant 4 carries the matching qualifier: never-skip is
  a promise about a running notifier with a cursor, not about a notifier
  that has lost one.
  One absent-cursor case **is** distinguishable, and it is announced:
  cursor missing while the registry survives proves this install has run
  before, so the start-from-latest skip is real, not hypothetical — the
  bot says so once in General: its cursor was lost and events before this
  point were not delivered. How many is unknowable, the same unresolvable
  ambiguity D5's cold-start line already chose to announce rather than
  hide — and a silent gap would be the worst of the three loss modes,
  because duplicate topics are visible and self-explaining while an
  approval that never buzzed is neither.
- **D1** (before Phase 4): is a reason required on reject? Recommend yes —
  the Ledger requires one, and chat should not be the lower-friction way to
  reject work unexplained.
- **D2** (before Phase 2): links in messages. **Decided** — closed
  2026-11-28 at Phase 2 start: omit, unconditionally, in Phase 2. The
  Ledger lives on localhost, so a URL in a chat message is dead on the
  phone it was sent to; R1.3's "know they need to open the Ledger" is
  satisfied by naming the task id. The `external-url` knob is NOT built —
  it arrives if and when there is a reachable URL worth sending, a
  configuration with its own exposure questions that deserve their own
  review rather than a speculative key nobody can set truthfully today.
- **D3** (before Phase 2): process model. **Decided** — closed 2026-11-28
  at Phase 2 start: its own `daedalus chat` subcommand/process — shared
  fate with nothing, per requirement N2 — over hosting it inside the web
  server. Phase 1 already built the shape (cmd/daedalus/chat.go runs as
  its own process per invocation); Phase 2 extends that process rather
  than relocating it.
- **D5** (before Phase 2): topic lifecycle, serving requirement R5.
  **Decided yes** — closed 2026-11-27, settled across PR #8's review
  rounds. One forum supergroup, its chat id in `config.json`; the bot is
  a group admin
  with `can_manage_topics` — an admin right, and Telegram exempts admin
  bots from privacy mode, so the bot receives all group text. R4.4's
  silence rule for group text exists because of this line; there is no
  restricted-promotion path that keeps privacy mode, because any granted
  right makes a bot an administrator. The project → topic-id registry
  persists beside the notifier cursor. Losing it never loses messages, but
  it is not harmless: the send side recreates topics (duplicates alongside
  the originals, which keep the old history), and the command side loses
  topic → project resolution — which is why the Phase 3 router answers an
  unresolvable topic with "I don't know which project this topic is"
  rather than guessing global. There is no rebuild path: the Bot API has
  no call that lists a group's existing topics, so the registry heals
  forward only — a project's next outbound message creates a fresh topic
  and a fresh entry, and — when the loss is detectable — that topic opens
  with a notice that this project's earlier history lives in an older
  topic. The hand-deletion notice below would be false here: that history
  was orphaned, not deleted. Detectable means the registry is missing or
  unreadable while the cursor beside it survives — a premise that holds
  only because both files share a birth moment: the registry is written
  **empty at first start**, alongside the cursor, not lazily at the first
  outbound message. Written lazily, a healthy new install on a quiet
  board would sit cursor-present-registry-absent and be misread as a
  loss, its first topic opening with an orphaned-history notice pointing
  at a topic that never existed. The eager empty file makes missing mean
  lost rather than not-yet-needed, and makes the cold-start announcement
  one-time by the same mechanism — the next start finds both files
  present. Losing the whole state
  directory — wiped volume, rebuilt host, an install moved without its
  state — takes the cursor too and is indistinguishable from a fresh
  install: the bot cannot know whether topics already exist, and the Bot
  API's missing topic listing means no detection can close this. The
  ambiguity is announced even though it cannot be resolved: on a cold
  start with registry and cursor both absent, the bot says so once in
  General — starting with no topic registry; if this install previously
  had topics, new ones will be created alongside them. One message, no
  detection needed, and General is the one destination guaranteed
  reachable when nothing else is known. A fresh install reads it as a
  startup line; an operator who lost a volume reads it as the explanation
  for the duplicates about to appear. The event cursor has its own
  cold-start rule for the same indistinguishable state — start from the
  latest seq, never replay — fixed in D4 with the same no-detection
  reasoning. Beyond that announcement the limitation stands as accepted:
  moving the registry to its own directory would only narrow it, because
  the loss modes above take volumes, not files. First message for a
  project with no registry entry: `createForumTopic`, record the id,
  send. Send
  into a stale id (topic deleted by hand): Telegram refuses with a
  thread-not-found error — recreate the topic, update the registry, retry
  that one send, and open the new topic with a stated notice that the old
  topic's history was deleted with it (truthful-completion posture applied
  to routing: never silently pretend continuity). Renamed topics keep their
  id and need nothing. A project that disappears from the board gets no
  cleanup — its topic simply goes quiet, and deleting it is the operator's
  call in the client. A topic the operator creates by hand is the mirror
  case: it is never in the registry — the bot records only topics it
  itself created — so commands typed there get the Phase 3
  unresolvable-topic answer indefinitely. That answer is steady-state
  behavior for operator-made topics, not only a recovery mode; two taps
  in a forum group reach it with no state loss at all. The General topic
  is Telegram's built-in — a send that omits `message_thread_id` lands
  there, so it needs no registry entry — and it carries queue-scoped
  events, the digest, and global command output per R5.1.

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
- [ ] R5: every message lands in its project's topic, topics are created on
      first use and recreated with a notice after hand-deletion, commands
      scope by topic, and a General `/approvals` stays complete while a
      project is muted (Phases 2–3 drills). R5.3 has no drill by design —
      "history is a convenience, not a record" asserts nothing falsifiable.
- [ ] R5.6: a non-allowlisted account **inside the group**, inline keyboard
      visible to it, taps approve and nothing transitions (Phase 4 drill).
- [ ] N3: `go.mod` diff across Phases 1–4 is empty.

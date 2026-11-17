# Chat interface — requirements

**Status:** DRAFT for review. Nothing in this document is implemented.
**Date:** 2026-11-15
**Scope:** a third interface next to the web Ledger and the TUI: a messaging
app on your phone — Telegram first, Slack as a possible second adapter — for
notifications, status questions, and approvals away from the keyboard.
**Design basis:** `internal/control/service.go` (`TaskAPI`),
`internal/control/operations.go` (`Admits`, `RemediesFrom`),
`docs/control-plane.md`, `docs/system-map.md`, `VISION.md`.
**Planning authority:** the companion plan is
[`chat-interface-plan.md`](chat-interface-plan.md). When phases are scheduled,
implementation items go into `BACKLOG.md` and `SPRINTS.md`, not into either
document.

## 1. Why a chat interface

Daedalus exists to run coding agents autonomously for long stretches. That
means most of the time there is nothing for the human to do — until there
suddenly is: a task is awaiting approval, a job failed, a budget ran out, a
proposal needs a confirm or deny. Today the only way to learn any of that is
to go look. The web Ledger polls the control daemon — every 15 seconds for
the board, every 5 for approvals (`BOARD_MS` / `APPROVALS_MS` in
`internal/web/static/control.js`) — the TUI shows approvals when you open
it, and nothing in the system can reach out. The event log is pull-only, and
only partly reachable at that: the one event read a client has is per-task
(`TaskAPI.TaskEvents`, served as `GET /api/control/tasks/{id}/events` and
backed by `Store.ListEventsForTask`); the global log (`Store.ListEvents` in
`internal/control/store.go`) is not exposed over the socket at all. There
are no webhooks, no email, no push of any kind.

A chat interface closes that loop. The system tells you the moment a decision
is needed, and for the small set of decisions that are a single yes or no —
approve, reject — you answer from the phone. Everything larger still points
you at the Ledger.

## 2. Where it sits

Both existing interfaces are in-process Go clients of the same two back ends:
the control daemon over its Unix socket (`control.NewClient` →
`control.TaskAPI`) and the session coordinator (`internal/coordinator`). The
TUI covers approvals plus sessions; the web server re-exposes the whole
`TaskAPI` as REST, one handler per operation (`internal/web/control.go`).

The chat interface follows the same pattern: a long-running process on the
host, dialing the **human** control socket (`DefaultSocketPath`, carrying
`CallerHuman` authority — never the agent socket), plus the messenger's API
outbound. It is a third client, not a third back end.

Two things are new, and they are the actual work:

1. **An outbound notifier.** Nothing in the repo pushes today. `Event.Seq`
   is a monotonic cursor over the append-only event log, which makes tailing
   cheap and restart-safe — but the global log is not yet readable from a
   client. `TaskAPI` deliberately carries a single event operation, the
   per-task `TaskEvents`; its comment names it "the only event-facing
   operation on this interface". The notifier therefore needs one new
   read-only operation — a global events read with a since-seq cursor — and
   adding it crosses that boundary on purpose, so it is a decision closed up
   front (plan decision D4, before Phase 1), not an implementation detail.
   With it, the notifier is a cursor-tailing loop, not an event bus. Without
   it the only fallback is polling `TaskEvents` per task — O(tasks) round
   trips, no cursor, blind to entities it didn't ask about — which cannot
   meet R1.2.
2. **A second identity domain.** Web auth is one shared token
   (`internal/auth`); chat introduces messenger-platform identities. Binding
   those to daedalus authority is a requirement, not an implementation
   detail — see R4.

## 3. Functional requirements

### R1 — Notifications (system → human)

- **R1.1** Notify on the human-decision and human-attention moments: task
  awaiting approval, a job stopped waiting for input (`input_required` —
  the agent sits idle burning wall-clock until someone answers, which makes
  it at least as urgent as the approval moment), job failed, verification
  completed, budget exhausted, proposal awaiting confirm/deny. The exact
  list is fixed in Phase 1 by inventorying what the control daemon actually
  emits, keyed on (kind, to-state) rather than kind alone — the most
  important moments are transitions into particular states, not kinds of
  their own. This document names the intent, not the enum.
- **R1.2** Delivery is at-least-once, deduplicated by `Event.Seq`. The
  notifier persists its cursor; a restart resumes where it left off. No
  silent loss, and a backlog after downtime collapses into one digest message
  instead of a flood.
- **R1.3** A notification carries enough to act on: task id, objective
  (`Task.Objective` — the struct's human-readable field; there is no
  title), state, and what is being asked. The reader should either decide
  from the message or know they need to open the Ledger — never need a
  follow-up question to find out what happened.

### R2 — Queries (human → system, read-only)

- **R2.1** `/status` — board summary per project: active task, state, waiting
  on what.
- **R2.2** `/approvals` — everything currently awaiting a human decision.
- **R2.3** `/task <id>` — one task's state, recent events, and the operations
  admissible right now. `Operation.Admits(state)` and `RemediesFrom` already
  compute "what can I do from here" — the chat interface renders that rather
  than hard-coding its own list, so a new operation or state change in
  `internal/control` cannot silently diverge from what chat offers.

### R3 — Actions (human → system, privileged)

- **R3.1** Approve and reject, exactly the decisions the TUI's approval
  surface carries. Nothing else in the first delivery; retry and cancel are
  candidates for later, steering is explicitly excluded (see §6).
- **R3.2** Every action is two-step: the bot presents buttons, the tap is
  confirmed before execution. A stray tap in a pocket must not approve a
  task.
- **R3.3** Truthful completion: after executing an operation the bot reports
  the state **read back from the API**, never an optimistic "done". If the
  call failed or the state is not what the action implies, the message says
  so. (Same principle Phase 0 pinned for forge landings.)
- **R3.4** A redelivered or double-tapped callback never misreports, and
  the handling follows what the control daemon has already decided — which
  differs per action. Approve is idempotent at the source: the operation
  admits the `approved` state, and a second approve returns the task
  unchanged with no event. A second reject is refused as a state error. So
  no callback-id bookkeeping: on a refusal the bot reads the state back
  and compares it to the action's intent — a task already `rejected` after
  a reject tap means the truthful answer is "already rejected", never
  "failed". This is R3.3 applied with intent-awareness; without it, a
  messenger retry would turn a succeeded rejection into a reported
  failure.

### R4 — Identity and authority

- **R4.1** An explicit allowlist of messenger user ids, in `config.json`.
  Senders not on it get no data and no affordances; privileged callbacks
  from them do nothing.
- **R4.2** The process dials the human socket only. Chat never carries
  `CallerAgent` authority and never exposes the agent socket. The cut runs
  the other way too: the one operation this project adds — the D4 global
  events read — is itself human-only, so agents do not gain the whole
  board's cross-project history as a side effect of the notifier (plan
  D4 names the mechanism).
- **R4.3** The bot credential lives in `config.json` alongside `auth-token`,
  with the same posture: generated/entered once, never committed, never in a
  URL that gets logged.
- **R4.4** Message text is data. Nothing a chat user types is ever forwarded
  into a shell, an agent session, or a steering payload. The router matches
  known commands; everything else gets help text.
- **R4.5** Single-authority stays single-authority. `VISION.md` names
  multi-user auth a non-goal; the allowlist is "which devices are mine", not
  roles or permissions.
- **R4.6** Chat messages are **built from a permitted set of fields** —
  task id, objective, state, and the dependency answers (`BlockedOn`,
  `Unsatisfiable`, `QueuedForCapacity`) — never by passing a payload
  through a filter that strips known-bad fields. The renderer asks for
  what it needs by name, so a field nobody asks for cannot leak, including
  human-only fields that don't exist yet; a denylist would have to be
  edited whenever `internal/control` grows one, and the marks are only
  comments (two today: `BoardCard.RepoPath` and `TargetView.RepoPath`,
  both absolute host paths populated for human callers alone). The rule
  needs to exist because R4.2 cuts against it: chat holds human authority
  on purpose, and human authority is exactly what populates those fields —
  the redaction the authority model performs for agents is redaction chat
  opted out of, so the renderer supplies it by construction. The messenger
  is an untrusted egress even though the caller is trusted: every message
  crosses the messenger's servers and lands in phone history and backups.
  Same hygiene R4.3 applies to the bot credential.

## 4. Non-functional requirements

- **N1 — No inbound ingress.** The deployment has no public URL (the same
  constraint Phase 0 worked around for CI runners). The messenger transport
  must be outbound-only: Telegram long polling (`getUpdates`) or Slack Socket
  Mode. Webhooks are excluded by this requirement, not by taste.
- **N2 — Own process, shared fate with nothing.** Runs on the host where the
  sockets are, as its own subcommand. A chat-process crash must not touch the
  daemons; a daemon restart must only pause chat, which reconnects and
  resumes from its cursor.
- **N3 — Dependency posture.** The repo holds 8 direct dependencies, all
  earning their place. The Telegram adapter must add zero — its API is plain
  HTTPS + JSON, within reach of `net/http`. A Slack adapter gets to argue
  for its SDK when (if) it is scheduled.
- **N4 — Quiet by default.** Notification moments are the ones in R1.1 and
  nothing else. A chat interface that relays every event trains its reader
  to ignore it.

## 5. Platform choice: Telegram first

| | Telegram | Slack |
|---|---|---|
| Prerequisites | one bot token from @BotFather | a workspace, an app, Socket Mode enabled |
| Credentials | 1 | 2 (app-level + bot token) |
| Transport without ingress | long polling, plain HTTPS | Socket Mode WebSocket |
| Approval UX | inline keyboard buttons | Block Kit (richer) |
| Implementation cost | `net/http` + JSON, no new dependency | SDK or substantial WebSocket protocol code |
| Fit for a single-operator tool | personal account, phone-native | organization-shaped |

Daedalus is a single-operator tool; the decision follows from that. Telegram
reaches the operator's phone with one credential, one simple API, and zero
new dependencies. Slack's strengths — workspace distribution, richer message
layout, threads — pay off for teams, which `VISION.md` explicitly does not
serve.

**Decision: Telegram is the first adapter.** Messenger-specific code lives
behind a small adapter boundary (send, edit, buttons, receive updates) in its
own package, so Slack later is a second adapter, not a rewrite. The boundary
is sized by what the Telegram delivery actually needed — it is extracted in
the Slack phase, not designed speculatively before a second consumer exists.

## 6. Explicit exclusions

- **No terminal attach over chat.** The PTY surface stays with the TUI and
  web relay.
- **No steering and no free text to agents from chat.** Follows from R4.4.
  If ever wanted, it is a separate decision with its own requirements, after
  the privileged-action flow has history.
- **No multi-user roles.** See R4.5.
- **No inbound webhooks.** See N1.
- **Not a second Ledger.** Anything beyond notify / read / yes-no links to
  the Ledger rather than growing chat-side screens.

## 7. Open questions

1. **Links in messages.** The Ledger lives on localhost; a URL in a chat
   message may be unreachable from the phone. Omit links by default and add
   an optional external-URL config knob, or always include them? (Plan
   decision D2.)
2. **Reject reason.** Require a reason text on reject, as the Ledger does,
   or allow a bare reject from the phone? (Plan decision D1.)
3. **Event-kind coverage.** Whether the current event vocabulary cleanly
   expresses "awaiting a human" or Phase 1 finds gaps that need small,
   read-only additions in `internal/control`.

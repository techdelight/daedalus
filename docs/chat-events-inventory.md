# Chat notifier — the event-moment inventory

**Status:** Phase 1 deliverable (Sprint 72, item 5), per
[`chat-interface-plan.md`](chat-interface-plan.md) §4.
**Date:** 2026-11-27
**Method:** read from the emitters, not the schema comment — every
`logEvent` / `TransitionTaskWith` / `TransitionJobWith` / `LogDecision` call
site in `internal/control` as of this sprint. The schema comment had drifted
twice (six kinds listed of sixteen; six entity types listed of seven) and both
comments are fixed in the same change as this document.

## The rule, then the table

The notify-set reduces to one derivable rule plus two kind-keyed rows, which
is the form least likely to rot:

> **Notify on a `task`-entity row entering one of
> {`approval_required`, `input_required`, `verified`, `rejected`, `failed`,
> `expired`} — whatever its kind — plus any `budget` row, plus any
> `proposal` row. Everything else is ignore.**

Two of those states (`input_required`, `expired`) have no emitter today —
see "missing moments" below. They are in the set NOW, and in `Notify`'s
switch, so the day an emitter lands the moment notifies without anyone
editing the classifier; a rule that needed editing first would be a promise,
not a rule.

Why the rule works, measured against the emitters:

- **Every job-side moment that matters has a task-side mirror.** A failed run
  drives the JOB to `failed` and the TASK to `rejected` in the same call
  (`failJobRejectTaskFor`); `terminate` drives both to the same terminal
  state; verification settles both. Notifying on task rows only is therefore
  complete AND deduplicated — one buzz per moment, never two.
- **The key is (kind, to-state), and reading the emitters mattered.** The
  plan guessed "awaiting approval" would be `(transition, approval_required)`.
  It is not: every transition into `approval_required` carries kind
  `approval` (approval.go, service.go:1745) or `waiver`
  (`waiveVerification`). A kind-only table would also fail the other way:
  `approval` rows cover approved/rejected/requested alike. The to-state is
  what names the moment.
- **`budget` rows are refusals of something by policy** — attempts, review
  cycles, concurrency envelope, a create over the project ceiling. The
  requester may have been an agent, so "the caller was told synchronously"
  does not mean the operator was. R1.1 names this moment.
- **`proposal` rows are literally "awaiting confirm/deny"** (R1.1). They land
  on the TASK when the proposal names one, on a `proposal` entity otherwise —
  both notify; the task-less one routes to General (no owning project).

## The table

Sixteen kinds; **(kind, to-state)** keyed where the kind carries transitions.
"—" means the rows have no to-state (decision/annotation rows).

| Kind | Entity, to-state (observed at the emitters) | Verdict |
|---|---|---|
| `created` | task→initial, job→initial, artifact→—, programme→— | ignore (N4: a created thing is not a decision) |
| `transition` | task/job → queued, working, candidate, verifying (dispatch/retry plumbing); task/job → terminal via `terminate` | ignore, EXCEPT task rows into the notify states (reconcile's `terminate` writes plain-kind terminal rows — the rule catches them where a kind table would not) |
| `budget` | task — / project — (refusals, with reason) | **notify** |
| `rejection` | job→failed + task→rejected (failed run); job/task→rejected (verify failed, integration failure); refusal rows — | **notify** via task rows into `rejected`/`failed`; refusal-only rows (no to-state) are synchronous CLI answers → ignore |
| `verification` | job→verified, task→verified | **notify** via (task, verified) |
| `governance` | retry/replan/rebase, reconcile recovery, queue bookkeeping | ignore |
| `integration` | task→integrated, queue —, adoption rows | ignore — integration follows an explicit human act seconds earlier; candidate for a later knob, recorded here so it reads as chosen |
| `approval` | task→approval_required, task→approved, task→rejected | **notify** via (task, approval_required); approved/rejected are the operator's own acts → ignore |
| `review` | task — (the reviewer's judgement, recorded) | ignore — the verdict reaches chat through verification's own rows |
| `proposal` | task — / proposal — | **notify** |
| `schedule` | task — (admitted / not-admitted + reason) | ignore — queued-for-capacity is board state the Ledger and `/status` carry; notifying it would train the reader to ignore the bot (N4) |
| `graph` | task — (edge added), task→planned/blocked, task→cancelled (upstream terminal cascade) | ignore |
| `steering` | job —, task — (issued/delivered/settled) | ignore (operator's own act plus delivery bookkeeping) |
| `reverify` | job/task→candidate | ignore (human act; the re-verdict notifies via verification/rejection) |
| `checks_amended` | task — | ignore (human act) |
| `waiver` | task —, then job/task→approval_required | **notify** via (task, approval_required) — the rule catches it; a kind table keyed on `approval` alone would have missed this second road into the same moment |

Task-less events and their R5.1 routing: `project`-entity rows (budget
refusals at create) carry the project name and route to its topic;
`queue`-entity rows (target bookkeeping) own neither task nor project and
route to General; `programme`-entity rows (programme created) likewise route
to General — a programme spans projects by definition. The D4 projection
resolves all of these store-side; `queue` and `programme` rows arrive with
both fields empty.

## Missing moments (R1.1 names them; no emitter exists)

1. **`input_required` is never emitted.** The state exists in the model, the
   board maps it, the operations table admits operations from it — and
   nothing in `internal/control` ever transitions a task or job INTO it. The
   runner boundary (`CoordinatorRunner`, one-shot `claude --print`) has no
   input-detection seam, the same shape as M17's steering finding. R1.1
   treats this as at least as urgent as the approval moment, so the gap is
   real. **Proposed read-only addition** (not built in Phase 1): when the
   session observer can detect an agent waiting on input, a
   `(transition, input_required)` task row — the notify rule above, and the
   `Notify` switch that implements it, both carry `input_required` already,
   so the moment notifies the day it exists. Until then the chat interface simply cannot
   deliver this moment, and saying so here beats discovering it in Phase 2.
2. **`expired` is never emitted.** Consistent with M18's honest wall-clock
   finding (bookkeeping plus context cancellation, not process death). The
   notify rule covers it if it ever fires; no addition proposed.

## What this feeds

Phase 2 renders exactly the notify rows above (R1.3: id, objective, state,
the ask — the project is the topic). The dry-run tailer (`daedalus chat
--dry-run`, Sprint 72 item 6) prints every row with its verdict so the
classification can be watched against a live board before any messenger
exists.

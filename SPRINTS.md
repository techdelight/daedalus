# Sprints

## Current Sprint

### Sprint 73: Chat Interface Phase 2 — Telegram transport and notifications

Goal: Outbound only: after this sprint the bot speaks, but listens to nothing except its own long poll (plan §5). Delivered as three stacked PRs, each with its own design and implementation review: the Telegram adapter, the D5 topic registry + config, and the live notifier. Done means the plan's Phase 2 exit checkpoint — the eleven-step live drill — with the phone-side steps as an operator checklist in the acceptance `- [ ]` form — the sprint closes on the TICKED boxes, not the written page, since only the operator holds the bot token and forum supergroup the live steps need.

Milestone: 23

| # | Item | Status |
|---|------|--------|
| 1 | P2-M1 — the Telegram adapter (internal/chat/telegram): the three calls Phase 2 consumes — getUpdates long polling with backoff and jitter, sendMessage carrying message_thread_id, createForumTopic (editMessageText and answerCallbackQuery are BUILT in Phase 4 with their consumer and reply_markup; chat-phase2-design.md §2.3) — raw net/http, zero new dependencies (invariant 5); typed error taxonomy including the thread-not-found detection D5's recreate path needs; tested against a fake Telegram HTTP server **DONE.** Three design review rounds then two implementation rounds on PR techdelight/daedalus#2, every fix red-first. Shipped: the three-call client (threadID 0 omits message_thread_id — Telegram's General spelling), the envelope decoded once, *APIError wrapped %w so errors name their call while errors.Is(ErrThreadNotFound) — D5's recreate trigger — survives, the brittle thread-not-found match isolated in one tested function, 429 reported typed and never slept on, HTTP.Timeout pinned zero with per-call deadline FLOORS (caller's own deadline always wins; test 9 pins never-hangs from both sides), token scrubbed from every error with context sentinels preserved, getUpdates bounded at limit=100 with a derived 4 MiB read cap that DETECTS truncation and names our cap, sub-second holds rounded up to whole-second long polling, and the zero-value Backoff IS the 1s/30s policy. go.mod untouched; no importer yet, by design — M3 is the consumer. | Done |
| 2 | P2-M2 — config + the D5 topic registry: config.json keys (bot token, chat-id allowlist, forum group id) in the auth-token posture; the project→topic registry born empty beside the cursor at first start; create-on-first-send; stale-id recreate with the history-was-lost notice; the orphaned-history notice when the registry alone is missing; the one-time cold-start announcement in General when both files are absent **DONE.** Six design rounds then three implementation rounds on PR techdelight/daedalus#3, every fix red-first. Shipped: Topics as a state machine over the registry×cursor pair — five readable states (the four of D5's table plus unreadable-with-either), announce-before-birth so a failed announcement re-fires, cursor-first birth so a partial failure degrades to the hedged reading and never to a false "events were skipped", bornInLoss persisted in the file so loss-mode survives restarts; an unreadable registry (failed read OR failed parse) renamed aside to the first free .corrupt name as evidence, never a refusal; Send as M3's single seam — create-on-first-send, recreate-once on ErrThreadNotFound, all four notices verbatim and below the seam; a failed persist falls through (the topic exists on Telegram — the notice and delivery proceed), marks the registry dirty, heals on the next send, and writes one Info line naming the error so a sick disk is diagnosable; ConfigFromApp failing as ONE error naming all three keys; LatestSeq and the cursor write shared with the tailer so each has one implementation. | Done |
| 3 | P2-M3 — the live notifier: render the Phase 1 notify-set per R1.3 from named fields only (R4.6); route per R5.1 (task/project rows to the owning project's topic, queue/programme rows and the digest to General); backlog-on-reconnect digest counting per project; daedalus chat live mode next to --dry-run; non-allowlisted senders get silence and a log line naming the allowlist; the scriptable half of the Phase 2 exit drill against the fake server, plus the operator checklist (tickable, gating) for the phone-side steps |  |

## Sprint History

### Sprint 72: Chat Interface Phase 1 — the events operation, the vocabulary, the notifier spike (v0.55.0)

Goal: Close the daemon-side surface and the event-moment mapping before any messenger code exists. Done means the plan's Phase 1 exit checkpoint: a scripted, assertion-counted drill — generate a known event sequence, kill and restart the tailer mid-stream, every event observed exactly once, cursor file matching the last seq. (Plan: docs/chat-interface-plan.md §4; decisions D4 and D5 are closed in §11.)

Milestone: 23

| # | Item | Status |
|---|------|--------|
| 1 | Implement D4: the global events read on TaskAPI — read-only, seq-ordered, since-seq + limit, each row carrying its resolved owning task id AND owning project (store-side projection); fan-out across all seven layers: store query, daemon route, client method, Ledger handler, human-only callerScope check, compile-forced test fake  **DONE.** `Store.ListEventsSince` (one query, LEFT JOINs inverting the task→job→artifact join, owning project one hop further), `GlobalEvent` riding the response type, `Service.GlobalEvents`, `GET /events` on the daemon, `Client.GlobalEvents`, `GET /api/control/events` in the Ledger, the human-only check in `callerScope` beside ResolveProposal, and the compile-forced `scriptedPlane` method — which was indeed the only fake. | Done |
| 2 | Tests at each fan-out layer, including the agent-socket refusal with ReasonForbidden (the waiver_test.go / budgetamend_test.go idiom applied to the first human-only read)  **DONE.** `globalevents_test.go`: projection per entity type with a seen-check so no case can go vacuous, strict-since/limit/caught-up cursor bounds, the agent refusal (ReasonForbidden, nothing proposed, human passes through), and a wire round-trip where the agent LISTENER gets the same typed refusal. The projection and strictness tests were verified by mutation — each fails exactly where the mechanism breaks. | Done |
| 3 | Pin the no-skip assumption: comment at db.SetMaxOpenConns(1) in internal/control/store.go naming the notifier dependency, plus the in-package guard test asserting MaxOpenConnections == 1  **DONE.** The comment at `db.SetMaxOpenConns(1)` names the seq-visible-at-commit interleaving and why no tailer drill can catch it; `TestStoreSerializesWritesForTheEventCursor` pins the pool at 1. | Done |
| 4 | Cursor initial-value rule per D4: no cursor file means start from the latest seq, never zero; invariant 4's qualifier holds  **DONE.** `Tailer` starts a missing cursor at the latest seq (wire-only page-through, nothing printed); a present-but-corrupt cursor REFUSES rather than cold-starts — treating corruption as new-install is the misreading D5 warns about one file over. Drilled in [2] of the drill script. | Done |
| 5 | Event-moment inventory: classify all sixteen kinds keyed on (kind, to-state) — notify / ignore / missing-moment — by reading the emitters, not the schema comment; stated rows for task-less events (project-scoped route to topic, queue-scoped to General); deliver the table into this repo's docs  **DONE.** `docs/chat-events-inventory.md`: the rule (task rows into approval_required/verified/rejected/failed/expired, plus budget and proposal rows) with the per-kind table. Reading the emitters paid for itself: awaiting-approval is kind `approval` (and `waiver`), NOT `transition` as the plan guessed; `input_required` and `expired` have NO emitters (missing moments, recorded); the schema comment had drifted on both kinds and entity types (fixed, with `programme` as the undocumented seventh type). | Done |
| 6 | Dry-run tailer: daedalus chat --dry-run tailing the new operation to stdout with a persisted cursor; poll cadence chosen against the single-connection store and recorded with its reason  **DONE.** `internal/chat.Tailer` + `daedalus chat --dry-run` (`--cursor`, `--poll`): at-least-once with the cursor persisted after each printed row, transient read errors retried with the cursor unmoved, SIGTERM ends between rows. Cadence: 2s, reason recorded at `DefaultPoll` — one bounded rowid scan holding the single connection for microseconds against the seconds real operations hold it. | Done |
| 7 | Exit drill: scripted, assertion-counted (spike-forge-contract.sh style) — known event sequence, kill/restart mid-stream, every event exactly once, cursor file equals last seq  **DONE.** `scripts/drill-chat-tailer.sh`, 10 counted assertions, no Docker (fake runner/verifier, throwaway data dir): cold start prints nothing and lands the cursor on the latest seq; SIGTERM mid-stream (8 of 14 rows observed); restart finishes the stream; every event after the cold-start cursor observed exactly once; final cursor == last seq; notify and ignore verdicts both exercised live. Its own first run caught a drill bug — killing the wrapper subshell orphaned the tailer and two tailers double-observed — now pinned in a comment. | Done |

### Sprint 71: Suggestions that stay suggestions, and per-programme numbers (v0.54.0)

Goal: finish M22 with the two things the divergence report makes possible. First, print the exact `task depends` command for each declared edge nothing enforces — and never run one, because a dependency edge decides what must happen before a Task is graded, so a tool that added them from a plan would be writing the enforcing graph on somebody else's authority. Second, answer a question nothing could answer: how much of the machine a programme is holding. Both are reporting. Programme-aware ADMISSION is not in this sprint and is not in this milestone: it needs a queue that survives a restart (#70), and fairness over an in-memory map that a restart erases would look like a guarantee and not be one.

Milestone: 22

| # | Item | Status |
|---|------|--------|
| 1 | **`programmes status <name> --suggest-deps`.** For every declared edge with open work on both sides and nothing enforcing it, print the `daedalus task depends <downstream> --on <upstream>` command that would. Printed, never run. The flag is read out of the argument list rather than through a flag set, matching what the other `programmes` subcommands do, and it is order-independent because `status --suggest-deps x` and `status x --suggest-deps` are the same request.  **DONE.** `takeFlag` strips it from anywhere in the arguments. Suggestions are produced only for the case that has one — work open on both sides — and the other three cases say what is actually true instead: nothing open in the upstream project to wait for, nothing open downstream to do the waiting, or no open work at all. A report that told someone to declare an edge between tasks that do not exist is a report that gets ignored. | Done |
| 2 | **Per-programme running and queued counts.** `CountRunningJobsByProgramme` in the store, `ProgrammeRunning` / `ProgrammeWaiting` on `PlaneStatus`, carried through the board response the Ledger already polls rather than a second request that could be stale in a different way. Tasks serving no programme are not counted under an empty key — a bucket named `""` in a report gets read as a programme.  **DONE.** One `GROUP BY` with the same running-state filter the per-project count uses, so the same Job can never be running in one report and idle in the other; that agreement is pinned by a test that moves a Job to `candidate` and expects the count to drop. A failure to compute either map costs the two maps and never the answer. Both are labelled as reporting in the struct comment, in the docs and on the page. | Done |
| 3 | **Say what is NOT here.** `docs/control-plane.md` and `docs/using-daedalus-control.md` record that the scheduler admits on the global and per-project limits alone, that programme-aware admission waits on #70, and that the declared graph still gates nothing. CHANGELOG.  **DONE.** Written in all three, in those words. The precondition is stated as a precondition rather than a preference: the numbers are honest reporting today, and the thing that would make them a scheduling input is a durable queue, not a policy decision. | Done |

### Sprint 70: The distance between the plan and the graph that gates (v0.54.0)

Goal: compare the two dependency graphs that have never been compared. A programme declares project→project edges that order a plan; `task_dependencies` holds Task→Task edges that gate landings. Both stay — that split is how programme management has always worked, and merging them would give an agent that can draft a plan the power to gate work. The defect is that a programme could declare that `app` follows `other` while nothing made any landing wait, and the only mention of it was a Note printed once, at write time, to whoever already knew. A declared order nobody checks is a claim that cannot be wrong, which is the same as one that cannot be useful.

Milestone: 22

| # | Item | Status |
|---|------|--------|
| 1 | **Grade the declared order against the enforcing graph.** `ProgrammeStatus` gains `Declared` — every declared edge with whether a Task edge realises it, and the Task edges that do — and `Undeclared`, every cross-project Task edge the plan does not mention. Computed in the walk `ProgrammeStatusFor` already performs, not a second pass.  **DONE.** The enforcement map is keyed by PROJECT PAIR, which is what makes the two graphs comparable at all, and it counts edges onto work OUTSIDE the programme too: such an edge still makes the landing wait, so refusing to count it would report an ordering as unenforced while the plane was enforcing it. Verified by reverting — flipping the key's direction fails two tests with the messages that name the property. Same-project edges are excluded from the undeclared report: they are ordinary task dependencies, and reporting them would bury the real findings in noise. | Done |
| 2 | **An unenforced edge says why.** Work open on both sides is a missing declaration; an empty side is work that does not exist yet. The two need different answers from an operator, so the report distinguishes them rather than printing one sentence for both.  **DONE.** Four cases, in `printDivergence` and on the page: nothing open on either side, nothing open upstream to wait for, nothing open downstream to do the waiting, and candidates on both sides. The candidates are scoped to Tasks IN the programme — a Task elsewhere in the upstream project might satisfy the ordering, and suggesting an edge onto work nobody put in the programme would quietly widen it. | Done |
| 3 | **The report reaches every surface.** `programmes status` prints it, the roll-up carries it over HTTP, and the Ledger's programme entry renders it. `programmes status` no longer returns early when a programme has no Tasks — a declared order with no work is exactly the case the report has something to say about.  **DONE.** All three, with the undeclared direction carrying the note that matters: the work found a dependency the plan does not mention, so either the plan is out of date or the edge is wrong. The page falls back to the ungraded edge list while the roll-up is still loading rather than withholding the edges. | Done |

### Sprint 69: The programme, on the page, beside the decision (v0.54.0)

Goal: build the surface M20 did not. A programme was readable from a CLI and invisible in the browser, and a Task's programme and rationale were invisible everywhere a human decides. This sprint puts the shared intent in the Ledger as an entry of its own, and puts the programme and the recorded reason on the Task entry and in both approval queues — the browser's and the TUI's.

Milestone: 21

| # | Item | Status |
|---|------|--------|
| 1 | **A programme is an entry in the Ledger.** Listed in the same list as tasks and proposals, opening into what it is for, the projects, the work serving it by state, and the edges that leave it. Against `/api/control/programmes*`, which has existed since Sprint 66 with no consumer.  **DONE.** `selectProgramme` / `paintProgramme`, with the roll-up fetched as a second request exactly as a Task's detail is, and re-read on the poll so a page that looks live is live. The section is last in the list on purpose: the board is what interrupts you, and the programme is what you go looking for. **No commands on it** — forming, amending and dissolving stay at a CLI or a confirmed proposal, because a page that could dissolve a programme between two clicks would make the most consequential gesture the easiest to reach. | Done |
| 2 | **The Task entry says what the work is FOR.** Programme name and description, the rationale, and the rationale's AUTHOR, on the entry page where the commands are. The programme list is polled with the board so the name is there when the entry paints instead of an id that becomes a name a beat later.  **DONE.** `paintIntent`, called from the objective page. When there is neither a programme nor a reason and the Task is at a gate, the page says so in a sentence rather than leaving a blank: deciding on the objective alone is a fact about the decision. The author travels with the reason for the purpose it was recorded for — an agent-drafted reason is weaker evidence of intent than one a human wrote, and the person deciding is the one who should weigh that. | Done |
| 3 | **The TUI queue, and the unreachable path.** The same intent under the cursor in `daedalus tui`, and a programme surface that says the plane is not running rather than rendering blank.  **DONE.** Under the cursor only — a queue where every row is three lines is a queue you scroll rather than read, and the intent matters where the decision is. An unresolvable programme id is shown as the id: worse than a name, far better than nothing, which would report a Task that serves a programme as one that serves none. The unreachable path came free and is the right one: the programme section lives inside the board's list, so the existing "the ledger is closed" panel already covers it, and a failure to read only the programmes leaves a reason in the section instead of an empty heading. | Done |
| 4 | **The e2e suite was testing deleted routes.** Found while wiring this: `e2e/web-ui.spec.ts` still drove `/api/programmes`, the file-backed CRUD deleted in Sprint 66. Nine tests asserting 200s from handlers that no longer exist.  **DONE.** Rewritten against `/api/control/programmes`, addressing programmes by ID — which is the whole reason they moved into the plane — and SKIPPING when the control daemon is not running rather than failing, since the Web UI deliberately never spawns one. **Not run here**: the suite needs a browser and a live server, and neither exists in this environment, which is exactly why the dead tests survived three sprints unnoticed. | Done |

### Sprint 68: What the person deciding was never shown (v0.54.0)

Goal: close the three small gaps left after M20, and fix the asymmetry underneath them. The reviewer agent is handed the diff, the objective, the rationale and the programme; the approvals payload carried an objective and a base SHA. The party that only reports was shown more of the intent than the party with the authority to act. Also here: the Guild Master could propose a programme into existence and then never say another word about it, and the board tool was still named for a subject it has never had.

Milestone: 21

| # | Item | Status |
|---|------|--------|
| 1 | **The approvals payload carries the programme and the reason (the asymmetry).** `approvalTask` gains the programme id, its NAME, what it is for, the rationale and the rationale's author. The name is resolved server-side because the id is what a client keys on and a person deciding has no use for `PR-3`.  **DONE.** One list call rather than a lookup per row, and a failure to read the programmes costs a NAME and never a ROW — an approval that vanished because a lookup failed would read as "nothing needs you", which is the one answer this surface must never give wrongly. Pinned by two tests, one of which asserts exactly that failure mode. | Done |
| 2 | **#85 — the Guild Master can amend and dissolve, not only form.** Both operations were tiered when programmes landed and both gained an `executeProposal` case in #82; only the agent-facing tools were missing, which is the same half-built shape #82 was about.  **DONE.** `propose_programme_amendment` and `propose_programme_dissolution`. The amendment MERGES: an omitted field is left alone rather than blanked, because the agent is describing a change and a tool that dropped the projects while fixing a description would be a data-loss bug in the shape of an update. The merge happens at proposal time so the human confirming sees the finished programme rather than a patch to apply in their head. **Dissolution deliberately takes no `why`**: `callerScope` builds its argument as `dissolve <id>` with no room for one, and a field the record silently dropped would be worse than the absent field. Four new assertions in `verify-guild-control.sh` drive both over the real sockets. | Done |
| 3 | **#86 — `programme_board` is `task_board`.** The board groups TASKS and has never had anything to do with programmes; the collision cost #82 a paragraph explaining that the tool is a red herring.  **DONE.** Renamed, with the old name registered to the same handler and marked deprecated, because a Guild Master's instructions may name it and a rename that breaks a running agent is a rename that gets reverted. `OpBoard` was renamed too — safe because it is `TierAllowed` and a read is never recorded as a proposal, so no stored row carries the old string. | Done |
| 4 | **#87 — the verification playbook claimed a surface that did not exist.** `docs/m20-verification.md` said a Task's programme was visible in its Ledger entry. `control.js` contained no reference to `programme` or `rationale`.  **DONE.** Corrected and **left recorded rather than edited away**, for the same reason the #82 entry beside it is: that document exists to catch prose claiming more than the code, and it did it in its own known-gaps list. | Done |

### Sprint 67: The reviewer — a second party that reads, and reports (v0.54.0)

Goal: Build the rung that has shipped as StubReviewRunner since M15: a separate agent that reads the artifact's diff against what the Task promised and reports a judgement to the human. This is the question an exit code cannot answer, and the measurement is blunt — of the seven verdicts the machine oracle has ever produced, one was a statement about the work being graded. The reviewer does not replace verification; it answers a different question, and its answer is EVIDENCE rather than a gate. That flips the current behaviour, which auto-rejects a Task on a failed review: a reviewer is a model reading untrusted input, so a verdict that moves plane state on its own is an oracle nobody bounded. What this buys is autonomy — a human stands at every gate today because "a command exited non-zero" is never enough to decide on, and a report written in the operator's own terms moves them from in the loop at every step to in the loop at the end.

Milestone: 20

| # | Item | Status |
|---|------|--------|
| 1 | **The reviewer is shown the promise, not just the patch.** `ReviewSpec` today carries the objective and nothing else about intent. Add the Task's **rationale** and its author, and the **programme** it serves (name + description), because the two questions worth asking are "did this deliver what it promised" and "was this worth doing", and neither is answerable from a diff alone. Sprint 66 put all of it in `control.db`; this is the sprint that spends it. Keep naming COMMITS and never a working tree, the property `ReviewSpec` already has: a reviewer must not be shown something different from what would land.  **DONE.** `ReviewSpec` gained `Rationale`, `RationaleBy`, `ProgrammeName` and `ProgrammeFor`, populated in `ReviewTask` from the Task and its programme. The author travels with the reason for the same purpose it serves in the record: a reason the agent drafted is weaker evidence of intent than one a human wrote, and the reviewer should be able to weigh it. `ReviewPrompt` is pure and exported, so the thing most likely to need tuning is the thing easiest to read and test — and it OMITS the reason section entirely when there is none rather than printing an empty heading, because an empty heading reads as "there was a reason and it was blank". Commits only, still: the spec names `BaseSHA`/`HeadSHA` and the diff is computed by the plane, so a reviewer cannot be pointed at something other than what would land. | Done |
| 2 | **A judgement, attributed — not a boolean.** `ReviewOutcome` is `{Passed bool, Detail string}`, which is exactly the shape that cannot say anything useful. Replace it with a verdict plus **findings** (each with a severity, a location and a sentence of why) plus the reviewer's reasoning, and persist it: a `reviews` table keyed to the artifact, recording the reviewer's identity, so a judgement is attributable the way a rationale now is. Reviews ACCUMULATE — a Task may be reviewed more than once and the earlier reading is part of the record, not something the later one overwrites.  **DONE.** `ReviewOutcome` is now a verdict + `Reasoning` + `[]Finding` + `Reviewer`, and `Finding` carries a severity, a location and a `Why` — **a finding without a why is an opinion, which is what the old `{Passed, Detail}` pair could already express**. Three severities and no more: a reviewer able to express five gradations spends its judgement choosing between them. Stored in a `reviews` table keyed to the artifact, INSERT-only, so a second reading accumulates and the first survives — pinned by a test, because "reviews accumulate" is the kind of property an ORM-shaped instinct quietly breaks. `StatusView` carries them, which is what puts findings in front of the person deciding rather than one fetch away. | Done |
| 3 | **A real ReviewRunner: a separate agent, in its own container.** Host-only, and built with the same discipline as `CoordinatorRunner` and `CleanVerifier` — an injectable seam whose pure parts are host-tested and whose Docker path is exercised only on a real host. A CLEAN checkout of the artifact (`git worktree add --detach`, as the verifier does), a container that is NOT the worker's, and a prompt carrying the diff, the objective, the rationale and the programme. Two properties it must have, both stated in code: it is a DIFFERENT session from the one that did the work — it must not read the Job's transcript, or it is grading its own homework — and unlike the verifier it needs the network and credentials, which is a real weakening of the clean room and must be written down rather than absorbed.  **DONE.** `internal/control/reviewer.go`: fresh `git worktree add --detach` of the artifact commit, a throwaway project named `daedalus-review-<job>` (**distinct from `daedalus-job-<job>` and tested to be** — a review running under the Job's name is indistinguishable from the work in every record that mentions it), its own seeded home so it cannot read the Job's transcript, and the judgement read back from a FILE the plane created rather than parsed out of stdout. **`ParseReviewJudgement` is tolerant of fenced blocks and surrounding prose** — the two things models reliably do to JSON, and discarding a real judgement over punctuation is the wrong trade — **but refuses a file with no verdict**, because Go's zero value would render "the model wrote nothing useful" as "the reviewer disapproved". An unknown severity is downgraded to a note, never promoted. The network-and-credentials cost is written into the file header rather than absorbed: this container is NOT the verifier's clean room, and advisory output is the compensating control. | Done |
| 4 | **Advisory, and said so everywhere.** A failed review currently drives the Task to `rejected` and reclaims the worktree; that stops. The reviewer reports, the human decides — which is what "findings are reported, never auto-acted on" means, and it is the one property that makes it safe to point a language model at an untrusted diff. `requireReviewPassed` stops refusing integration on the reviewer's say-so; the findings surface at the approval gate and in the Ledger's record instead. Say plainly in `docs/control-plane.md` and `docs/using-daedalus-control.md` that the machine verify gate is ADVISORY and that `verified` means no more than "the plane applied what checks it could" — with the seven-verdict tally, because a claim about an oracle should carry its evidence. CHANGELOG.  **DONE.** `ReviewTask` records everything and transitions nothing; `requireReviewPassed` is a no-op **kept under its old name so the decision is visible where it used to be enforced**. A harness failure returns `reviewUnavailable` — a CONCERN saying no judgement was produced, with reasoning that explicitly disclaims any statement about the change — because a broken harness reading as a criticism of the work is the exact confusion this milestone exists to end. Surfaced in `task status`, in `task review` (which now says in as many words that nothing moved and the task is still in whatever state it was), and in the Ledger's record page above the log. **Also fixed, because otherwise "advisory" was still false: a waived Job could reach the approval gate and not land.** Integration looked for a Job in `verified` and a waived one is deliberately never there; it now accepts a Job with a RECORDED WAIVER (keyed on the waiver, not the state — an unwaived Job at the gate still cannot land, pinned by a test) and carries that waiver through the merged re-verification, which would otherwise have refused a second time for the same broken check. Docs carry the seven-verdict tally, and both say `verified` means no more than "the plane applied what checks it could". CHANGELOG written. | Done |

### Sprint 66: The join — a Programme the plane owns, and a Task that says what it is for (v0.54.0)

Goal: Make intent structural. Today a Task carries a free-text objective and a project name, and nothing else — so "why is this work worth doing" exists only in whoever asked for it. This sprint gives the control plane a first-class Programme, points Tasks at it, and records each Task's rationale with the caller class that authored it. It also collapses the second notion: `core.Programme` is a file-backed store of projects and project→project edges that the plane has never read, and leaving it beside a plane-side entity would make three notions where there were two. One store, one graph, no double-write open at sprint end.

Milestone: 20

| # | Item | Status |
|---|------|--------|
| 1 | **A Programme the plane owns, with the file-backed store collapsed into it.** New `programmes` table (id `P?`-style, name, description, intent, timestamps) plus membership of projects, in `control.db` via the established idempotent pattern — `CREATE TABLE IF NOT EXISTS` in the schema const, `addColumnIfMissing` for anything additive. Import the existing `<data-dir>/programmes/*.json` ONCE, idempotently, at migration, so no definition anybody wrote is orphaned; `internal/programme` is demoted from a second store to the importer that runs once, and `core.Programme` becomes its wire shape rather than its home. Authoritative in the plane for the same reason every other row is: a Task that points at a programme must not have it renamed out from under it by an editor, and the existing file store has no identity beyond its filename. Keep `core.DependencyGraph`'s topological sort — it is pure and correct, and the plane needs exactly that operation.  **DONE.** `internal/control/programme.go`: a `programmes` table (id `PR-`, not `P-` — proposals own that prefix and two id spaces differing only by context is a trap for whoever reads the event log), name UNIQUE, projects and deps as JSON columns the way `task_checks` and `budget` already are. `ImportProgrammes` takes the DEFINITIONS rather than a directory, so the file layout stays the daemon's knowledge and the import is testable with no filesystem; the daemon calls it on every start and it is idempotent by name, which is what removes the need for a migration flag — and a migration flag is the thing that gets forgotten on a fresh install. **Deps survive the import deliberately**: they are somebody's declared ordering, and destroying user data on a migration is not a trade this makes — but they gate nothing, and both the code and the CLI say so, because a second graph that looks like it blocks things is exactly the confusion the milestone exists to undo. | Done |
| 2 | **A Task points at a programme, and says what it is for.** Additive `programme_id`, `rationale` and `rationale_by` columns on `tasks`. `rationale_by` is the CALLER CLASS, derived from the transport exactly as `Proposal.ProposedBy` and `SteeringEvent.IssuedBy` are, never supplied in the request — that is what makes "the rationale is the human's own words" a checkable property rather than a promise, and it means an agent-drafted rationale is visible as one instead of silently reading as the operator's. `task create --programme <id> --rationale <text>`; both optional, because a Task with no stated reason should be *visibly* unattributed rather than impossible to create. Refuse a `programme_id` that does not exist (a dangling pointer is the failure the file store had), and refuse deleting a programme that still has Tasks.  **DONE.** `programme_id`, `rationale` and `rationale_by` added additively (in the CREATE for fresh DBs, `addColumnIfMissing` for existing ones); the `programme_id` index is created AFTER the ALTERs and not inside the schema const, because on a control.db predating the column an index over it would fail the whole migration. `resolveProgramme` accepts an id OR a name — a person types the name, a client stores the id, and a CLI that took only one would disagree with the API — and refuses an unresolvable one, which is the dangling-pointer failure the file store had by construction. `rationaleBy = caller.Class` and is stamped only when there is a rationale to attribute, so an unattributed Task reads as unattributed rather than as authored by a human who wrote nothing. **Recorded rather than refused**: an agent may draft a good reason, and the useful property is that it is visibly the agent's. | Done |
| 3 | **The roll-up: what is a programme waiting on.** A programme view that joins its Tasks and rolls the EXISTING Task→Task dependency graph (`task_dependencies`, Sprint 62) up to the programme — reusing that graph rather than adding a second one at a different node type, which is the mistake this milestone exists to undo. Report per programme: its Tasks by state, what those Tasks are blocked on, and — the part worth having — **edges that leave the programme**, since work blocked on something nobody has put in the programme is the fact an operator most needs and the one no per-project view can show. Read-only and derived; there is no programme state to store and therefore none to reconcile.  **DONE.** `ProgrammeStatusFor` joins the Tasks and walks the EXISTING `task_dependencies` edges, classifying each as inside or outside the programme by looking up the dependency's own `programme_id`. Internal edges are dropped — they are already visible in each Task's dependency view, so reporting them again would bury the new information in the old. External ones carry the outside Task's project, ITS programme (a dependency on another programme's work is a different fact from one on unattached work, and the difference is what an operator acts on), its state, and satisfaction judged by `integrated` alone, the same rule the scheduler uses. Derived entirely: there is no programme state stored, so there is none for reconcile to repair. A dependency the plane cannot read is reported as `unknown` rather than skipped, because saying nothing would make a blocked programme look unblocked. | Done |
| 4 | **One store, one surface — no double-write left open.** Repoint `daedalus programmes` and the Web `/api/programmes` CRUD at the plane so exactly one thing answers "what programmes exist". Note the behaviour change honestly in the docs: programme CRUD now needs the control daemon, which the CLI already auto-spawns and the Web UI deliberately does not — so the Web surface reports the plane as unreachable rather than editing a file the plane will not see. `task status` and `task list` show the programme and the rationale. ARCHITECTURE/control-plane/using-daedalus-control + CHANGELOG, including what this sprint does NOT do: no Ledger surface for programmes yet, no Guild-Master proposal path, and part two of M20 (the reviewer) untouched.  **DONE.** `cmd/daedalus/programmes.go` rewritten as a control-plane client (plus a new `status` subcommand for the roll-up); `internal/web/programmes.go` DELETED along with its 296 lines of tests, and plane-backed routes added under `/api/control/programmes*` — so no double-write survived the sprint, which was the point of the item rather than a side effect. **`TestControlSurface_CoversEveryOperation` earned its keep the day after it was written**: adding six methods to `TaskAPI` failed it six times with the exact routes missing, before any of this reached a browser. `task status` prints the programme and the rationale with its author. Docs updated in ARCHITECTURE (including the module graph, where `web --> programme` became `web --> control`), control-plane.md and using-daedalus-control.md; CHANGELOG written. **NOT done, and stated in the sprint rather than discovered: no Ledger surface for programmes, no Guild-Master proposal path exercised end to end, and part two of M20 — the reviewer — untouched.** | Done |

### Sprint 65: Re-verification — grading an artifact without re-running the Job (v0.54.0)

Goal: Make a wrong verdict recoverable without destroying the work it judged. The plane already treats *no verdict* as recoverable — `CountReviewCycles` subtracts `verifying → candidate` recoveries precisely so a crash does not permanently spend a budget for work that never happened — but treats a *wrong verdict* as final, which is backwards. Add the missing door, and split it on the trust boundary: a harness fault is a free replay under the same frozen policy, an amended oracle is a recorded human-only governance act, and a rejection that was a statement about the artifact itself stays unappealable. Everything needed is already persisted: `doReject` removes a Job's worktree directory but never its branch, so `head_sha` stays reachable, and `VerifySpec` is reconstructible from the task/job/artifact rows. Design and prior art in ROADMAP M19.

Milestone: 19

| # | Item | Status |
|---|------|--------|
| 1 | **Re-verify an existing artifact — the edge, and the guards that keep it honest.** Add `StateRejected → StateCandidate` to `legalTransitions` (`model.go:159`), **plane-only** — deliberately absent from `workerReachable`, with the same justification as the existing `StateVerifying → StateCandidate`: it is a *downgrade* that returns an artifact for grading and brings nothing closer to `verified`. Add `Service.ReverifyTask` returning the Task to `candidate` so the existing `VerifyTask` precondition (`service.go:1033`) is satisfied unchanged — re-verification must reuse the one verification path, not fork it, or the second path becomes the weaker oracle. Guards, each with a test: **refuse when the rejection was a statement about the artifact** — `ReasonIntegrityGate` and `ReasonNullAgentFloor` are unappealable, since re-grading a self-grading diff is exactly the laundering the gate exists to stop; **check the artifact is still reachable** (`git cat-file -e <head_sha>`) and fail closed with the branch name, because a human may have deleted it; **human callers only**, like approve and integrate — an agent that can request re-grading until it passes has an unbounded oracle, and `TierFor` already has the machinery. Refuse from any state other than `rejected`, and record the rejection reason on the Job so the guard has something to read. **DONE.** The edge is in `legalTransitions` with the argument for it written beside it — symmetry with `verifying → candidate`, which the plane already treats as recoverable, so treating a WRONG verdict as more final than NO verdict was backwards. `Service.ReverifyTask` (new `internal/control/reverify.go`) returns the Task to `candidate` and then calls the one `VerifyTask`; a second grading path was the obvious implementation and the wrong one, because two paths drift and the weaker becomes the oracle. `LastRejectionReason` reads the verdict being set aside from the append-only event log rather than from a column, since a Task can be rejected more than once for different reasons. Guards: `unappealable` for the integrity gate and the null-agent floor, `artifact_gone` when the commit is unreachable, `ErrWrongState` off any non-`rejected` state, and `TierProposal` in `agentAuthority` — tiered even though it *looks* like a read, because an agent that may re-roll a grading at will has an oracle bounded only by patience. Verified by reverting; the reachability guard is the most instructive, since without it the operator gets `git diff --name-only: exit status 128` instead of a typed refusal | Done |
| 2 | **A harness fault must not spend a review cycle.** Re-verification needs no Job, so the attempts budget is untouched for free — `Attempt = CountJobsForTask + 1` — and that property should be asserted, not assumed. Review cycles need the same discount the crash path already gets: add an `EventReverify` kind and subtract harness-fault replays in `CountReviewCycles` (`store.go:846-856`) with one more subquery in SQL that already has exactly this shape. The reasoning belongs in the comment beside it: entering `verifying` is not being verified, and a verdict produced by a verifier that never ran the check examined the artifact no more than a crashed one did. An `--amended` re-grade **does** charge a cycle, because a real grading happened against a real oracle. Test the boundary both ways — a replay must not consume, an amended re-grade must — and test that an exhausted budget still refuses rather than silently granting a free pass. **DONE.** `EventReverify` plus one more subquery in `CountReviewCycles`, which already had exactly this shape for interrupted verifications. **The subquery needs `from_state = ''`, and that is load-bearing rather than decoration** — found by the test, which reported 0 cycles where it wanted 1: a re-verification writes its reason onto the two state transitions it performs as well as onto the decision that ordered them, so counting every matching row discounted one replay three times over and handed back cycles that were genuinely spent. The same distinction is what already makes `entered` count transitions and not decisions, one subquery above. Attempts needed no code at all: re-verification creates no Job and `Attempt = CountJobsForTask + 1`, so the property falls out — which is exactly why it is asserted rather than assumed | Done |
| 3 | **Amended-policy re-grading: rebase the artifact, not the Job.** The case that motivated the milestone: fixing a bad oracle means committing to the repo, which moves the integration target, which makes the artifact's `base_sha` stale — so a same-policy replay cannot help, and today's only offer is to discard the work. The machinery for this already exists and is used for landing: `integrate.go`'s race-safe transaction serializes, rebases onto the current tip, re-verifies the **merged** result, and compare-and-swaps. Expose that transaction's re-verify step as a **grading** operation rather than only a landing one, so `reverify --amended` rebases the artifact's commit onto the current target, re-reads the policy at the new base, and grades the merged result — without landing anything. Re-freeze `acceptance_hash` the way `RebaseTask` does, and **stamp the lineage permanently on the Task** (old hash → new hash, with the amending caller): a verdict produced under a policy amended after the artifact existed must stay visibly weaker forever, or the freeze is theatre. `refuseSelfAuthoredRebase` still applies unchanged — the new tip must not contain the Job's own work. **DONE**, and it exposed a latent bug worth more than the feature. `rebaseTaskToTip` was EXTRACTED from `prepareRetry` rather than copied, so `retry --rebase` and `reverify --amended` cannot drift — a second copy would be a second place for the Sprint-59 laundering fix to be forgotten — and the hash lineage now goes into the note on both paths. **The latent bug: the integrity gate and the null-agent floor measured against the TASK's base, and both are questions about what the JOB did.** The two values coincide everywhere else (a Job is created at the Task's base; `retry --rebase` moves the Task and then dispatches a fresh Job), so `reverify --amended` is the first operation that can separate them — and against the Task's base the diff stops describing the Job at all. It describes the divergence between two trees, so every file the new base added reads as a file the Job deleted, and an amended re-grade whose corrected policy was itself `.daedalus/verify.json` trips the integrity gate on the very commit that fixed the oracle. The test found it by failing in exactly that way. Fixed by measuring from `job.BaseSHA`, which weakens nothing: the gate still catches every acceptance file the Job touched, from where the Job actually started. **Deliberately NOT built: a real rebase of the artifact commit.** The item proposed grading the merged result by reusing the integration transaction; measuring from the Job's base makes that unnecessary for grading, and re-verifying the merged result is what `task integrate` already does at the point where it is load-bearing. Doing it here would have verified a merge nobody had asked to land | Done |
| 4 | **Surface it, document it, and say what it does not fix.** `daedalus task reverify <id> [--amended]`, wired into dispatch/usage/completions, with the rejection reason and the re-verify history visible in `task status` and `task events` — an operator must be able to see that a verdict was replayed and why, without reading the database. Update `docs/control-plane.md` (the verdict is no longer terminal for grading purposes; the two modes and their different trust properties) and `docs/using-daedalus-control.md` (the walkthrough currently offers only retry/replan when a verify fails). Correct the reject hint in `cmd/daedalus/task.go`, which today names retry and replan as the only remedies. CHANGELOG. Record the honest limit: this makes a wrong verdict recoverable, it does **not** make the oracle better — a policy that cannot run a project's build (backlog #74) still grades on documents alone, and re-grading against a weak oracle more cheaply is not the same as grading well. **DONE.** `daedalus task reverify <id> [--amended]` (alias `regrade`), routed, flag-parsed, and present in both usage blocks and both subcommand-list hints. The reject hint names re-verification as a third remedy **only where it can apply** — suppressed for the integrity gate and the null-agent floor, since advertising a door that is locked is worse than not mentioning it. `docs/control-plane.md` gains a section with the two modes as a table and the Job-base subtlety recorded; `docs/using-daedalus-control.md` reframes the recovery verbs around the question that actually chooses between them — *was the WORK wrong, the INSTRUCTION, or the GRADING?* — and spells out the order of operations for `--amended`, because the policy is read from the commit and not from the working tree. The honest limit is stated in both: this makes a wrong verdict recoverable, it does not make the oracle better | Done |

### Sprint 64: Post-Arc Hardening — dependency enforcement, bounded steering, honest wall-clock (v0.53.0)

Goal: act on the correctable findings of the post-arc external review (`daedalus-development-branch-review.md`, reviewing `development` @ `e2139df`). Three defects, each cheap and local, plus one claim the code contradicts two lines below itself. The review's verdict is worth quoting because it names the shape of the remaining work: *"a serious control plane surrounding an execution substrate that still cannot reliably stop, steer, or automatically schedule the work it claims to control."* This sprint fixes the control plane's own correctness gaps; it does **not** fix the execution substrate — real termination and a durable scheduler are milestone-sized and go to the backlog, chosen later rather than smuggled in here. Every finding below was re-verified against the source before being written down, and the full suite is green (34 packages) at the reviewed revision — the reviewer could not run it, having neither Go nor Docker. Note also the defect class: two of the four items are the prose claiming more than the code, which is the same recurring failure the M15 audit found five times.

Milestone: 18

| # | Item | Status |
|---|------|--------|
| 1 | **Make dependency enforcement match its claim.** `Service.AddDependency` (`internal/control/graph.go:237`) accepts an edge against a Task in ANY state, but `refreshBlockedState` (`graph.go:263`) returns early for anything but `planned`/`blocked`, and neither `VerifyTask` (`service.go:928`) nor `integrate.go` consults `DependencyStatusFor`. So an edge declared against a `working`/`candidate`/`verified` Task is recorded, shown by `task depends` and on the board (`board.go:171`), and gates nothing. There are two coherent answers and the sprint must pick ONE deliberately: refuse the edge outside `planned`/`blocked` — which matches `docs/control-plane.md:822` ("the scheduler never admits it") — or gate integration on the graph, which matches the justification at :841 ("what must happen before this is graded"). Whichever is chosen, the OTHER document must be corrected to agree, because today they promise different scopes. The state check and the edge insert belong in ONE store transaction. Tests must cover a late edge at every later lifecycle state; `graph_test.go` currently declares edges only against `planned` Tasks, so the behaviour gap and the coverage gap are the same gap. Watch the collision with backlog #68: with no `RemoveDependency`, a refused-late edge leaves cancel-and-recreate as the only operator escape. **DECIDED: gate landing.** The deciding fact was found while weighing the two: `base_sha` is frozen at task CREATION (`store.go:507`) and only `retry --rebase` moves it (`store.go:721`), so admission ordering alone never puts the dependency's work under the dependent's — a dependent that merely *starts* later still runs against a tree that predates its dependency. The integration rebase-and-re-verify is where the two are genuinely combined, so that is where the edge has content. Grading stays ungated: verifying an artifact against its own frozen oracle says nothing about what else must land, and refusing there would spend a review cycle to learn nothing. The gate sits before the approval walk and before the already-landed recovery path, which is safe *because satisfaction is monotonic* — `integrated` is terminal and no operation deletes a Task, so a Task that passed the gate cannot be refused on a retry, and the idempotent settle can never be stranded while its commits are live. Kept from the other option: a **terminal** Task cannot acquire an edge at all (checked in the same transaction as the insert), since nothing remains that could gate it. `RemoveDependency` (#68) is now closer to a missing escape hatch than a convenience, and `docs/control-plane.md` says so | Done |
| 2 | **Bound steering delivery, and make supersede-and-replace atomic.** (a) `deliverSteering` (`steer.go:262-270`) calls the adapter synchronously, so an adapter that ignores its context blocks the calling goroutine forever and `steerTimeout` bounds nothing it promises to bound. The fix already exists 640 lines away in this package — `runUnderWallClock` (`service.go:910-919`) races the call against `ctx.Done()` on a buffered channel — so this is applying a pattern the codebase already chose, not inventing one. Mitigating but not excusing: the call sits inside `unlockedDuring`, so a hang costs one handler goroutine and never holds `s.mu`. Dormant today because no `SteeringDeliverer` implementation ships; fix it before the first real adapter inherits the trap. (b) `steerJob` (`steer.go:230-236`) supersedes pending steering and creates its replacement in two separate transactions, so a failure between them leaves ZERO pending instructions where the comment promises exactly one. Supersede + insert + events in one store transaction. **DONE.** (a) is now raced against the deadline on a buffered channel; `SupersedePendingSteering`+`CreateSteering` were replaced by a single `ReplacePendingSteering` (both had exactly one caller, so no compatibility surface), with `settleSteeringTx` factored out so a supersede can share the insert's transaction. Both fixes were **verified by reverting them**: with the synchronous call the new test hangs for 20s and fails, and with the supersede restored to its own committed transaction the atomicity test reports the predecessor settled as `superseded` by a replacement that never existed. Worth recording why that mattered — the existing `steerableRunner` double *selects on `ctx.Done()`*, so every pre-existing test exercised a COOPERATIVE adapter and would have passed against the bug; the new double ignores cancellation entirely. Also asserted: `s.mu` is not held across a hung delivery | Done |
| 3 | **Describe the wall-clock budget as what it is.** `service.go:889-892` calls it "the first of §6's strongly enforceable axes" and states the Job "is terminated" — and the honest paragraph immediately beneath it says the runner may ignore its context and the container may outlive the verdict. Both cannot be true, and the honest one is the accurate one. Correct the claim in the code comment and any matching prose in `docs/control-plane.md`, keeping the honest limit intact; what is enforced is the plane's own bookkeeping plus context cancellation, not the death of a process Daedalus did not fork. Same defect class as the M17 re-cite in `b9df320`, and worth noting how it was found: by reading two adjacent comments against each other, which is exactly what the review did. **DONE.** The comment no longer cites "§6's strongly enforceable axes" or says the Job is terminated: it says the Job **row** goes terminal on time whether or not the runner cooperates, that this is bookkeeping plus a cancellation *request*, and that real termination wants a persisted execution handle (now backlog #69) rather than something this function can fake. `docs/control-plane.md`'s budget table now reads **"Enforced plane-side — it is not a kill"** and the honest-limit paragraph says why the point is made twice: because it was previously made *inconsistently*, in two adjacent comments. One deliberate non-edit: `guild-master-plan.md` §6's "strongly enforceable" list is design intent and stays as written — the as-built document now says explicitly that where the two differ, the as-built one is right. Rewriting the design record to match what was built would erase the evidence that they diverged, which is the drift this item exists to catch | Done |
| 4 | **Record what is deliberately NOT being fixed; docs; close M18.** New BACKLOG entries for the review's two milestone-sized findings, so they are chosen rather than forgotten: (a) real execution termination — a persisted execution handle with an idempotent `Stop`/`Kill`, capacity released only on CONFIRMED termination, which is the prerequisite for item 3's claim ever becoming true; (b) a durable scheduler — persisted queue entries plus a loop that dispatches when capacity frees, replacing retry-driven admission (today `DispatchTask` is reachable only from the HTTP handler at `daemon.go:178`, the `waiting` map is in-memory, and a daemon restart erases queue order). Plus the review's hostile black-box test list (daemon killed between durable operations, concurrent clients, hand-edited databases, a runner ignoring cancellation), which is a fair critique of a test suite that is thorough but white-box. CHANGELOG; close Milestone 18. **DONE.** BACKLOG **#69** (real execution termination — persisted execution handle, idempotent `Stop`/`Kill`, capacity released only on CONFIRMED death, since releasing a slot on an unconfirmed timeout is the same over-commit class Sprint 62 fixed) and **#70** (durable scheduler — persisted queue entries plus a dispatch loop, preserving Sprint 61's fair leases but reconstructible after a crash rather than rebuilt by luck). **#71** carries the hostile black-box list, minus the three this sprint already covered — a runner ignoring cancellation, a crash during supersede-and-replace, and a dependency added at every lifecycle state are now tests, not wishes — plus the review's adjacent point that miniature post-mortems in function comments belong in ADRs, which is the maintenance smell that produced item 3's defect in the first place. #68 was re-scoped rather than restated: gating landing on the graph promotes `RemoveDependency` from convenience to escape hatch. Released as v0.53.0 | Done |

### Sprint 63: Typed Steering & the Programme Board — closing the arc (v0.52.0)

Goal: finish the control-plane arc with the piece the plan itself **demotes**, and keep it honest. Represent steering as a **typed, audited control-plane operation** — `steer_job(job, instruction)` recorded as a `SteeringEvent` with issuer, timestamp and delivery state, delivered at a **supported boundary** — rather than an ad-hoc terminal injection. Then round out the coordination surface with cross-project task-board views over control-plane state, so the whole orchestration model is uniform and auditable. Closes Milestone 17 and the M13–M17 arc. Design in `docs/guild-master-plan.md` (M17, V3) + §9's "runner coupling" caveat: the authority path must stay runner-agnostic, and steering delivery is the one genuinely runner-specific piece — keep that boundary clean.

Milestone: 17

| # | Item | Status |
|---|------|--------|
| 1 | **Typed `steer_job` with provenance and delivery state.** A `SteeringEvent` carrying issuer (from the Sprint-60 transport-derived caller class, never a request field), timestamp, target Job, instruction, and an explicit **delivery state** — `pending` / `delivered` / `undeliverable` / `superseded`. Steering is **plane-owned state**, not a message the worker can forge or replay. It never bypasses a gate: a steered Job still reaches `candidate` and is still independently verified, so steering changes *what the worker is told*, never *what counts as done*. Agent callers are **proposal-tier** like every other consequential op. |Done |
| 2 | **Delivery at a supported boundary, and honest failure.** Deliver through the runner/hook layer at the next boundary the runner actually supports — **never mid-turn**, per §3. If the runner cannot accept steering, the event must record `undeliverable` rather than silently succeeding; a steering op that reports success without delivering is worse than one that refuses. Keep the runner-specific delivery behind an injectable seam (as `AgentRunner`/`VerifyRunner` already are) so the authority path stays runner-agnostic and the logic is host-testable. Cancellation of a pending steer; superseding an undelivered steer with a newer one. |Done |
| 3 | **The programme board — cross-project views over control-plane state.** A task-board view spanning projects, built on the existing read API: what is running, queued, blocked (and on what), awaiting approval, and what landed. Surfaced in the CLI plus Web/TUI, reusing the Sprint-59 approvals surface and the Sprint-62 dependency graph rather than duplicating either. Uniform provenance — tasks, jobs, steering, approvals and proposals all read from the same event log, with the agent-facing projection honouring the Sprint-60 opaque queue ids. |Done |
| 4 | **Validate the demotion, document the arc, close M17 and V3.** The plan says steering should *prove its value* before earning a milestone. Record honestly what this sprint actually bought versus cancel-plus-redispatch — if the answer is "little for short Jobs", say so in the docs rather than justifying the work retroactively. Then write the arc's closing summary in `docs/control-plane.md`: what M13–M17 guarantee, what they explicitly do not, and the standing limits (heuristic liveness, wall-clock bookkeeping, tests as an incomplete oracle, class-not-identity callers). CHANGELOG; close Milestone 17. |Done |


### Sprint 62: Per-Job Liveness, the Cross-Project Task Graph & the M16 Close (v0.51.0)

Goal: finish parallel programme execution. First **repair reconciliation** — Sprint 61's audit showed that lifting the one-Job-per-project invariant turned a benign stale-Job leak into a capacity denial-of-service, because liveness is observed per *project* and a ghost Job still consumes a scheduler slot. Then add the **cross-project task graph**: Tasks that depend on other Tasks, with `blocked`/`ready` scheduling composing with the existing `programmes` feature. Closes Milestone 16. Pure Go + git + SQLite; the coordinator seam stays injectable and host-testable. Design in `docs/guild-master-plan.md` (M16, V3).

Milestone: 16

| # | Item | Status |
|---|------|--------|
| 1 | **Reconcile both entities, and give a Job real liveness.** Two defects from the Sprint-61 audit, one pass. (a) **F1:** a crashed Job among healthy siblings is never reaped — `HasSession(project)` cannot name a Job — so it stays `working`, keeps consuming a `PerProject` slot and holding its worktree, accumulating until the project can never dispatch again. Ship the **heuristic interim** (fail a `working` Job whose worktree is gone, or whose `updated_at` exceeds its wall-clock budget by a margin, independent of `HasSession`) **and label it a heuristic in code and docs** — it cannot distinguish a crashed Job from a slow one. Then add **per-Job liveness** properly: `HasSessionForJob(jobID)`; check first whether `CoordinatorRunner`'s existing `daedalus-job-<jobID>` registration already supplies the key. (b) **F4:** `Reconcile` iterates `ListActiveJobs` only, so a Task wedged in `working` with **zero** Jobs (crash between the transition and `CreateJob`) is invisible and only `cancel` escapes it. Reconcile active **Tasks** as well as active Jobs. |Done |
| 2 | **The cross-project task graph.** Task→Task dependencies spanning projects, held in the control-plane store; a Task whose dependencies are unmet is `blocked` and is not admitted; satisfying the last dependency makes it `ready`. Cycles must be **refused at creation**, not detected at dispatch. The dependency edge is plane-owned state like everything else — never read from an agent-writable file. New plane-only transitions must stay absent from `workerReachable`; extend the exhaustive transition test. |Done |
| 3 | **Dependency scheduling + composition with `programmes`.** The scheduler admits only `ready` Tasks, and a dependency completing must **wake** its dependents — Sprint 61's lesson applies directly: free capacity must become usable without human intervention, so the wake path needs the same liveness discipline as the queue lease. Compose with the existing `programmes` topology so a programme's dependency graph can drive Tasks rather than duplicating it. Tests for diamond dependencies, a failed dependency blocking its dependents, and a cancelled dependency not stranding them forever. |Done |
| 4 | **Derive the milestone test from the document; docs; close M16.** `core/milestone_test.go` hardcodes each milestone's status and has broken on **two consecutive milestone openings** — restating the document is the wrong shape. Derive the expectation (assert structural invariants: numbering is contiguous, titles and descriptions non-empty, at most one In Progress) rather than pinning statuses that must be hand-edited every close. Document the graph model and the reconcile heuristic honestly; note the Sprint-61 observation that a fair queue draining over successive passes **looks like a stall if you sample only one pass**. CHANGELOG; close Milestone 16. |Done |

Out of scope: typed steering (Milestone 17).


### Sprint 61: Concurrent Jobs & the Scheduler (v0.51.0)

Goal: lift the **one active Job per project** invariant that has held since M13, and make the M15 merge queue load-bearing instead of insurance. Multiple Jobs run concurrently — each already isolated in its own Git worktree, so this adds **only concurrency and scheduling**, not new execution machinery. A scheduler with per-project and global concurrency limits admits work; the existing budget `concurrency` axis becomes a real limiter; reconciliation, cancellation and the integration CAS must all stay correct with several Jobs genuinely in flight. Pure Go + git, host-testable with the existing `AgentRunner`/`VerifyRunner` fakes. Design in `docs/guild-master-plan.md` (M16, V3) + §5. Out of scope: the cross-project task graph and dependency scheduling (Sprint 62).

Milestone: 16

| # | Item | Status |
|---|------|--------|
| 1 | **Lift one-active-Job-per-project.** Remove the single-active invariant from the Task/Job admission path and replace it with the scheduler's limits. Every place that assumed it must be found and re-examined — `Reconcile`'s census, the `inflight` claim set, worktree naming, the `candidateJob`/`firstArtifact` lookups, and the CLI's status views. **Audit note:** `withClaim` is currently per-Task; concurrency is per-*project*, so the two are no longer the same question. Tests must cover several Jobs live on one project and several on different projects. |Done |
| 2 | **The scheduler.** A queue admitting Jobs subject to a **per-project limit**, a **global limit**, and the existing per-Task budget `concurrency` axis (which until now could effectively never fire — Sprint 58 audit finding 11). Deterministic, fair admission (no starvation of an older Task by a newer one), with the decision recorded as a typed event. Refusals reuse the Sprint-58 typed rejection, never a silent drop. Tests must include saturation, release-and-admit, and a fairness assertion. |Done |
| 3 | **Concurrency correctness across the existing machinery.** With N Jobs genuinely in flight: `Reconcile` must not adopt or settle another Job's work; cancellation must target exactly one Job; the integration CAS must serialize real competing landings on one queue (M15 proved the CAS serializes — this proves the *system* does); and worktree create/remove must not race. Run these under `-race` with real concurrency, not simulated interleaving. |Done |
| 4 | **Observability + docs.** `daedalus task list`/`status` and the Web/TUI must show what is actually running, per project and globally, and make a queued-but-not-admitted Job visibly distinct from a working one. `docs/control-plane.md`: the scheduler's limits and fairness rule, and — now that it is true — the merge queue described as load-bearing rather than insurance. CHANGELOG. |Done |

Out of scope (Sprint 62): the cross-project task graph, dependency scheduling (blocked/ready transitions), and composition with `programmes`.


### Sprint 60: The Guild Master Joins — `guild-control-mcp`, Tiered Authority & the M15 Close (v0.50.0)

Goal: let the Guild Master finally **act** — as a *gated* client. Give the control plane a **transport-derived caller identity** (a separate socket per caller class, since peer credentials cannot separate agent from human at the same uid), then `cmd/guild-control-mcp` exposing **intent-level operations only**, under **tiered authority**: read/status free, create-bounded-task allowed, and cancel / raise-budget / request-integration reduced to **human-confirmed proposals**. This is the §6 lethal-trifecta defence made structural — the Guild Master reads untrusted project docs, so a poisoned README may *propose*, never *execute*. Closes Milestone 15. Design in `docs/guild-master-plan.md` §4, §6 and M15 in §8.

Milestone: 15

| # | Item | Status |
|---|------|--------|
| 1 | **Transport-derived caller identity — a socket per caller class.** The actor must come from the transport, never the request body (an `Actor` field would let an agent *claim* to be human, which is worse than no label). Add a second, restricted listener alongside `control.sock` — agent callers connect there and are labelled structurally; `Service.callerActor()` becomes the single seam it was built to be. Note the socket is currently `srwxr-xr-x`, so peer credentials alone cannot separate agent from human at the same uid — **the socket split is the mechanism**, not a supplement to it. Every event thereafter carries a real, unforgeable caller class. |Done |
| 2 | **Opaque queue id + the cross-tenant disclosure fix.** `GET /targets` currently lists **every** queue with its absolute host `repo_path`, and `AdoptTarget`/`AdvanceTarget`/`SetTarget` write those paths into the append-only event log as `entity_id` — so once an agent can read, the paths are historical and unerasable. Add a stable opaque queue id (`sha256(canonicalPath)`, truncated), store it beside `repo_path`, use it as the event-log entity id, and render the path only to human callers. An agent keeps what it legitimately needs (whether two projects share a queue); it learns nothing about host layout. Do this now, while the log is short. |Done |
| 3 | **`cmd/guild-control-mcp` — intent-level tools only.** A new MCP server over the restricted socket exposing `create_task`, `get_task`, `list_tasks`, `task_events`, `request_verification`, and the proposal ops below. **Never** `run_shell` / `docker_run` / `mount` / `git_exec` / `start_container`, and **never** `coordinator.sock` — the plane resolves the project through the trusted registry and constructs all execution itself. Env-gated into the `guild-master` container only, exactly as `guild-mcp` is (`DAEDALUS_GUILD_MASTER=1`), so no ordinary project ever receives it. |Done |
| 4 | **Tiered authority + the human-confirmed proposal flow.** Read/status: allowed. Create-bounded-task: allowed within policy. **Cancel a Job, raise a budget, request integration, approve: refused as direct execution and recorded as a `proposal`** for a human to confirm or deny (`daedalus task proposals list|confirm|deny`, plus the Web/TUI surface from Sprint 59). A proposal carries its originating caller class, so an agent can never confirm its own proposal — and approval stays human-only, which is what makes "the Guild Master cannot approve its own work" true by construction rather than by convention. Tests must include an agent attempting every restricted op directly and being refused. |Done |
| 5 | **Carried audit items, distribution chain & the M15 close.** Fix the four items carried from the Sprint 59 audit: linked-worktree queue identity (`--git-common-dir` → parent root), `TargetView.Projects` derived from the **registry** rather than from tasks (today an unshared-looking queue may in fact be shared), and regression tests for the two mutation survivors (`errors.Is(ErrNotFound)` adoption gating; `EvalSymlinks` aliasing). **Then the distribution chain for the new binary — this has bitten twice (M12 `guild-mcp`, M13 `daedalus-control`): `Dockerfile`, `build.sh`, `setup.sh`, `scripts/package-release.sh`, `.github/workflows/release.yml` + `dev-release.yml`, `entrypoint.sh` injection, AND both test sims (`scripts/test-release-bundle.sh`, `scripts/test-install.sh`).** Docs, CHANGELOG, close Milestone 15. |Done |

Out of scope: parallel Jobs and the cross-project task graph (Milestone 16); typed steering (Milestone 17).


### Sprint 59: The Integration Transaction, the Plane-Owned Target Ref & Human Approval (v0.50.0)

Goal: make landing work **safe and race-free**, and close the acceptance-oracle laundering hole structurally rather than by patching an ancestry check. Introduce a **plane-owned target ref** the agent cannot write (the real fix for the Sprint-58 audit's F3/F4), the **merge-queue integration transaction** (serialize → rebase → re-verify the *merged* result → compare-and-swap), and the human **`verified → approval_required → approved → integrated`** gate with a CLI and Web/TUI surface, plus the independent **reviewer** pass. Git + pure Go; the verifier stays behind the existing `VerifyRunner` seam, so all of it is host-testable without Docker. Design in `docs/guild-master-plan.md` (M15, V2) + §6 ("Integration is a race-safe transaction"). Out of scope: `guild-control-mcp` and transport-derived caller identity (Sprint 60).

Milestone: 15

| # | Item | Status |
|---|------|--------|
| 1 | **Plane-owned target ref (closes the oracle-laundering hole).** The plane records a per-project integration ref that **only a completed integration transaction advances** — never the project checkout's mutable `HEAD`. `CreateTask` and `retry --rebase` freeze `acceptance_policy` at *that* ref, so an agent moving the repo's branch (by any means, including a cherry-picked commit with no ancestry link) cannot influence the oracle a future Task is graded against. The Sprint-58 ancestry guard survives as defence-in-depth, not as the mechanism. Tests must include the **cherry-pick laundering** attack the audit confirmed bypasses ancestry, and the unguarded-`CreateTask` path. Update `docs/control-plane.md` — the "what the rebase guard does NOT cover" subsection should now describe a closed hole. |Done |
| 2 | **The race-safe integration transaction.** `daedalus task integrate <id>`: **serialize** per project → **rebase** the Artifact onto the current target tip → **re-verify the *merged* result** (not the pre-merge branch — this is the semantic-conflict fix, and re-verification must run through the existing `VerifyRunner`) → **compare-and-swap** the target ref, retrying if it moved under us. Any step failing leaves the target ref untouched and the Task recoverable. Host-tested against real temp repos with a fake verifier, including a genuine concurrent CAS race and a semantic conflict that passes pre-merge and fails merged. |Done |
| 3 | **Human approval state machine + CLI.** Wire `verified → approval_required → approved → integrated` with `daedalus task approve|reject <id>`, and a per-project policy for whether approval is required at all (opt-in per §9's "keep governance opt-in"). Approval must be a **plane-authority** transition, absent from `workerReachable`, so no worker-driven request can approve anything. Record the §6 constraint honestly: today the actor label is request-origin, not authenticated identity, so "the Guild Master cannot approve its own work" is enforced by the socket boundary in Sprint 60, not by this state machine alone — say so in the docs rather than implying more. |Done |
| 4 | **Independent reviewer pass.** An injectable `ReviewRunner` (stub now, as `VerifyRunner` was in Sprint 56) producing the Artifact's `review` status, wired as a gate between `verified` and integration and bounded by the existing max-review-cycles budget. A failed review routes to `rejected` with a typed reason and feeds the Sprint-58 retry/replan path. |Done |
| 5 | **Web/TUI approval surface + claim-leak hardening + docs.** A minimal pending-approvals view with approve/reject in the Web UI and TUI, over the existing control-plane read API. Plus the class-level fix the Sprint-58 audit's residual calls for: a `withClaim(taskID, fn)`-style helper (or equivalent) making an in-flight claim **impossible to leak by a bare statement**, replacing the five hand-written `defer` sites — close the class, not the instances. `docs/control-plane.md`, CHANGELOG. |Done |

Out of scope (Sprint 60): `cmd/guild-control-mcp`, tiered/injection-safe authority and the human-confirmed proposal flow, transport-derived caller identity (a separate socket per caller class — peer credentials alone cannot separate agent from human at the same uid), and the M15 close.


### Sprint 58: Governance Core — Budgets, Rejection, Retry/Replan & the Event Log (v0.50.0)

Goal: make the control plane *governed* — it can now say **no**. Add a per-Task **budget** enforced host-side on the axes that are genuinely enforceable (wall-clock, max-attempts, review-cycles, concurrency), **typed rejection** with machine-readable reasons (over-budget, stale base), **retry/replan** out of `rejected` with a preserved Job chain, and the **control-plane-managed event log** (`daedalus task events`) — named honestly, immutable through the API rather than cryptographically tamper-proof. Pure Go + git, fully host-testable without Docker. Design in `docs/guild-master-plan.md` (M15, V2) + §6. Out of scope: the integration transaction + human approval (Sprint 59) and `guild-control-mcp` (Sprint 60).

Milestone: 15

| # | Item | Status |
|---|------|--------|
| 1 | **Budget model + host-side enforcement** — a per-Task budget (wall-clock seconds, max-attempts, max-review-cycles, concurrency) captured at create and stored authoritatively; the plane enforces the strongly-enforceable axes itself (wall-clock kills a running Job → `execution_result=timeout`; max-attempts blocks a further dispatch). Turn/token/cost remain *policy in the plane*, explicitly documented as runner-dependent measurement, not enforced. Defaults are per-project-overridable. Tests over the enforcement decisions, no Docker. |Done |
| 2 | **Typed request rejection** — the plane can say no, with a machine-readable reason: over-budget (dispatch beyond max-attempts / budget), and **stale base** (a candidate Artifact whose `base_sha` is no longer the project's target tip → rejected, must rebase + re-verify). A `RejectionReason` enum surfaced through the API + CLI exit codes, so a client can distinguish 'refused by policy' from 'failed'. Tests against real temp repos for the stale-base detection. |Done |
| 3 | **Retry / replan from `rejected`** — `daedalus task retry <id>` (rejected → queued, a fresh Job, attempt counter incremented, budget re-checked) and `daedalus task replan <id> --objective` (rejected → planned with a revised objective). Attempt history is preserved — never overwritten — so a Task carries its full Job chain. Enforced against max-attempts. Tests for both paths, including the exhausted-attempts refusal. |Done |
| 4 | **Control-plane-managed event log + `daedalus task events`** — every transition, budget decision, rejection and verification outcome recorded as a typed event with actor (human/plane/worker), immutable *through the API* (no update/delete op exists); a `daedalus task events <id>` view. Named honestly in the docs: control-plane-managed, NOT cryptographically tamper-proof (hash-chaining stays an optional later property). Tests assert the API exposes no mutation path. CHANGELOG. |Done |


### Sprint 57: The Clean Verifier Container (v0.49.0)

Goal: replace the stub with the **real clean verifier** — the piece that makes `candidate → verified` mean something. The control plane checks out the Artifact's `head_sha` into a **fresh, digest-pinned** project container (no worker mutable state), runs the frozen policy's `checks`, and reports pass/fail; plus the **`sha256:` image-digest pin**, an explicit **network/creds/`/opt/tools` verifier policy**, and a **null-agent floor** check. Closes Milestone 14. The verifier *logic* is host-testable (checkout + run behind the existing `VerifyRunner` interface, with a fake); the actual container run is host-only, as ever. Design in `docs/guild-master-plan.md` (M14) + §6.

Milestone: 14

| # | Item | Status |
|---|------|--------|
| 1 | **Clean verifier container (real `VerifyRunner`)** — a host-only adapter that checks out the Artifact's `head_sha` into a **fresh, clean** checkout and runs the frozen `policy.checks` inside a container built from the project's image (never the worker's worktree/env); returns pass + per-check detail. Behind the Sprint-56 `VerifyRunner` interface; host-tested with a fake, container run host-only. | Done |
| 2 | **Image digest pinning** — capture the project image's `sha256:` digest (at task create or first verify) and run the verifier against **that digest**, not a mutable tag, so the artifact is verified in the same environment it was authored against. Recorded on the task/job; tests over the capture/compare logic. | Done |
| 3 | **Verifier environment policy + null-agent floor** — an explicit, documented policy for the verifier container (network off/allowlisted, no ambient credentials, no inherited `/opt/tools`); a **null-agent floor** check (an empty/no-op change must NOT verify as "done") so a vacuous pass is caught. Tests for the policy plumbing + the floor. | Done |
| 4 | **Docs + close** — `docs/control-plane.md` (verifier section: clean checkout, digest pin, env policy, "reproducible verification result, not proof of correctness"); a `verify` phase in `scripts/verify-m13.sh` (or a sibling) for the host seam; CHANGELOG; `CGO_ENABLED=0` build + suite green; close Milestone 14. | Done |

Out of scope (Milestone 15, V2): budgets + request rejection, the race-safe integration transaction (rebase → re-verify merged → CAS), human approval + integration, the independent reviewer pass, and the `guild-control-mcp` Guild Master client. Parallel Jobs are M16.


### Sprint 56: Acceptance Contract & the Test-Integrity Gate (v0.49.0)

Goal: the host-testable half of independent verification — everything except the container itself. Define the **`daedalus verify` acceptance contract** (how a project declares its check), **freeze + hash the acceptance policy at `base_sha`** when a Task is created (so a worker can't weaken the check it must pass), add the **test-integrity gate** (reject any Job whose diff touches the frozen test/acceptance files — the cheap, high-value defence against the 30–100% test-gaming rates), and wire the plane-owned `candidate → verifying → verified | rejected` transitions behind an injectable `VerifyRunner` (a stub now; the real clean verifier container is Sprint 57). Pure Go + git-diff logic, **fully host-testable without Docker**. Design in `docs/guild-master-plan.md` (M14, V1) + §6. Milestone 14.

Milestone: 14

| # | Item | Status |
|---|------|--------|
| 1 | **`daedalus verify` acceptance contract** — decide + implement how a project declares its verify policy (e.g. a `verify:` list in config / a `.daedalus/verify` script / documented convention) and which paths count as the frozen **acceptance/test files**. A pure reader that returns the policy + the acceptance-file globs from a checkout. Tests. | Done |
| 2 | **Freeze `acceptance_policy@base_sha`** — at Task create, capture the policy from the task's `base_sha` and store a **hash** on the Task; a proposed policy change affects only future tasks. Tests assert the frozen hash is stable and independent of later working-tree edits. | Done |
| 3 | **Test-integrity gate (pure)** — given a Job's `base_sha..head_sha` diff and the frozen acceptance-file globs, **reject** (→ `rejected`) any Job whose diff touches those files; otherwise allow it to proceed to verification. Host-tested against real temp repos (touches test file → rejected; touches only src → allowed). | Done |
| 4 | **Plane-owned verify transitions + CLI** — wire `candidate → verifying → verified | rejected` into the control plane behind an injectable `VerifyRunner` interface (stub returns pass/fail for tests); `daedalus task verify <id>` drives it; `rejected → queued/planned` for retry. **Only the plane** performs `candidate → verified` (already structural). Tests; CHANGELOG. | Done |

Out of scope (Sprint 57): the real **clean verifier container** (checkout the Artifact commit into a fresh container from the **digest-pinned** project image + run the policy), the network/creds/`/opt/tools` policy, the null-agent floor, and the M14 close. Governance/integration/approval + the Guild Master client are Milestone 15.

### Sprint 55: Execution — daemon, worktree, headless Jobs & reconciliation (v0.48.0)

Goal: make the control plane *run work*. Stand up the `daedalus-control` daemon over `control.sock` (the `daedalus task` CLI becomes its client); dispatch a Task as a **Job in an isolated Git worktree** checked out clean at `base_sha`; run the agent **headless** via the coordinator, take **process exit** as the boundary, classify `execution_result`, capture the commit as `output_snapshot`, and promote **only success → candidate Artifact**; and add a **reconcile-on-boot + periodic loop** so state survives crashes. Completes Milestone 13. The daemon/worktree/reconcile *logic* is host-testable (coordinator behind an interface, real temp git repos); the actual container run is host-only. Design in `docs/guild-master-plan.md` (M13, V1); heed the critique's §4 (reconciliation) + §5/§6 (job-end, capture-vs-success).

Milestone: 13

| # | Item | Status |
|---|------|--------|
| 1 | **`daedalus-control` daemon + `control.sock`** — a long-running daemon that owns the SQLite store and an HTTP-over-UDS API (create/list/status/cancel/dispatch), with `EnsureRunning`/stale-detection modelled on `internal/coordinator`. The `daedalus task` CLI (Sprint 54) becomes a **thin client** of it. Tests over the API. | Done |
| 2 | **Isolated Git worktree per Job (the Job wrapper)** — `git worktree add` a clean checkout at `base_sha` on branch `daedalus/<task>/<job>`, at a deterministic path under `<DataDir>` (never the developer's checkout); cleanup on terminal. Pure git ops, host-tested against real temp repos. | Done |
| 3 | **Headless Job execution** — `daedalus task dispatch <id>` → the daemon creates a Job + worktree, runs the agent **headless** via the coordinator with the worktree as `/workspace`, waits for **process exit**, sets `execution_result` ∈ {success,failed,timeout,cancelled}, captures `head_sha` as `output_snapshot`, and promotes **only success → candidate**. Coordinator behind an injectable interface so the logic is host-tested; the real run is host-only. | Done |
| 4 | **Reconcile-on-boot + periodic loop + close** — on daemon start (and on a tick), for every non-terminal Job compare desired (DB) vs observed (worktree/coordinator session) state and drive/repair (adopt, resume, or fail orphans) with idempotent, deterministically-named side-effects; tested with a fake coordinator. CHANGELOG; verify; close Milestone 13. | Done |

Out of scope: the clean verifier performing `candidate → verified` + digest-pinning + the test-integrity gate (Milestone 14); budgets, the integration transaction, human approval, and the `guild-control-mcp` Guild Master client (Milestone 15); parallel Jobs (Milestone 16). One active Job per project still holds.

### Sprint 54: Control-Plane Core — model, store & the `daedalus task` CLI (v0.48.0)

Goal: lay the foundation of the host-side control plane — the Task/Job/Artifact data model, a SQLite store as the durable source of *desired* state, and a human `daedalus task` CLI as the first (and, for now, only) client. **No execution yet** — Sprint 55 adds the worktree, headless Job run, and reconciliation. This half is pure Go + SQLite, **fully host-testable without Docker or Git**. Design in `docs/guild-master-plan.md` (M13, V1); the CLI-first ordering is deliberate (a deterministic reference path, useful at N=1, before any agent client). Milestone 13.

Milestone: 13

| # | Item | Status |
|---|------|--------|
| 1 | **Core model + state machine (`internal/control`)** — pure-Go `Task` (project, objective, acceptance ref, base_sha) / `Job` (one attempt: base_sha, runner, budget, `execution_result`) / `Artifact` (head_sha, branch, verify/review status) types + the state machine (states + the legal transitions from `docs/guild-master-plan.md` §5), with the worker-can-only-reach-`candidate` / plane-owns-`verified` rule encoded. Unit-tested. | Done |
| 2 | **SQLite store (pure-Go, CGO-free)** — `modernc.org/sqlite` (must build under `CGO_ENABLED=0`) at `<DataDir>/control.db`; schema `tasks`/`jobs`/`artifacts`/`events`; open+migrate; CRUD + **atomic single-row state transitions** that reject illegal moves; an append-only `events` log write on every transition. SQLite holds *desired* state only. Tests over a temp DB. | Done |
| 3 | **`daedalus task` CLI (the reference client)** — `create` / `list` / `status <id>` / `cancel <id>` driving the store in-process (the daemon + `control.sock` are Sprint 55). Git-native + one-active-Job-per-project invariants enforced at create/dispatch. Wire into dispatch + `usage.go` + `--help` + completions. Tests. | Done |
| 4 | **Docs + guardrails** — CHANGELOG `[Unreleased]`; a short `docs/control-plane.md` stub describing the model + the V1 scope boundary (no execution/agent client yet); `go build`/`vet`/suite green; `gofmt` clean. | Done |

Out of scope (Sprint 55): the `daedalus-control` daemon + `control.sock`; the isolated Git worktree; headless Job execution via the coordinator; the reconcile-on-boot/periodic loop; `task dispatch`. Verification (the clean verifier) is Milestone 14; the Guild Master client is Milestone 15.

### Sprint 53: Cross-Project Document Access (v0.47.0)

Goal: give the Guild Master's agent read visibility across every project — read-only mounts of each project's directory + a `guild-mcp` server that enumerates and reads them — then close Milestone 12. The mount-arg builder and the MCP doc logic are pure host-side Go, fully testable; the container run itself is host-only. Design in ROADMAP M12.

Milestone: 12

| # | Item | Status |
|---|------|--------|
| 1 | **Read-only cross-project mount builder (core)** — a pure function that, for the guild-master project ONLY, emits read-only bind-mount args mounting every *other* registered project's directory at `/guild/<name>` (skip guild-master itself + missing dirs; sanitise the mount name). Wire into the coordinator/launch arg-building for that project. Unit tests over a fake registry | Done |
| 2 | **`cmd/guild-mcp` server** — MCP tools over the mounted `/guild/*` tree: `list_guild_projects` (names + basic parsed state), `read_project_doc(project, doc)` (a named doc's contents), `guild_overview` (per-project parsed milestones/sprints/progress via `core.Parse*`). Robust to missing/half-written docs. Tests over a fixture `/guild` tree | Done |
| 3 | **Scope + role wiring** — build `guild-mcp` into the image and declare it in `claude.json`, **gated so it is active only for the Guild Master** (the `/guild` mount presence / an env from launch). Seed the guild-master workspace with a short role doc (its scaffolded VISION/README or a CLAUDE.md) framing it as the read-only programme overseer. README/ARCHITECTURE note | Done |
| 3b | Keep the Sprint-52 protection + distinguished-hero behaviour intact | Done |
| 4 | **Verify + close** — `go build`/`vet`/`test` green; document the launch-time-mount limitation + the no-control scope + the host-only container bits; CHANGELOG; ship Milestone 12 | Done |

Out of scope: any control/dispatch of other agents (impossible by design — read-only visibility only); a live registry watch (mounts resolve at launch); a TUI cross-project view.

### Sprint 52: The Embedded Guild Master (v0.47.0)

Goal: bring the `guild-master` project into being — always present, un-removable, and launchable like any other project. This is the registry + protection + UI half of Milestone 12; cross-project document access is Sprint 53. Host-side and fully testable without Docker (the container launch itself is host-only, as ever). Design in ROADMAP M12.

Milestone: 12

| # | Item | Status |
|---|------|--------|
| 1 | **Auto-ensured registry entry (core/registry)** — a reserved `guild-master` name + an `EnsureGuildMaster` that creates the entry if missing, with a Daedalus-owned workspace dir (`<DataDir>/guild-master`) scaffolded via `core.ScaffoldDocs` on first create. Idempotent; invoked on the startup paths (CLI launch/list, coordinator, web) so it is always present. Tests | Done |
| 2 | **Removal / rename protection** — `RemoveProject`/`RemoveProjects`/`RenameProject` refuse the guild-master with a clear error (the `persona.go` "cannot remove built-in" precedent); `prune` skips it; the CLI `remove`/`prune` + web/TUI remove paths surface the refusal cleanly. Tests | Done |
| 3 | **Launch parity** — `daedalus guild-master` resolves and launches through the normal runner path (its `<DataDir>/guild-master` workspace at `/workspace`); no special-casing beyond the ensure. Verify the resolution + launch-arg building host-side (the container run is host-only). Tests | Done |
| 4 | **UI presence + a distinguished hero** — appears in `daedalus list` (marked as the built-in manager) and in the Web Guild view as a distinguished hero (a crown / special class ribbon or badge), never offered for deletion. `go build`/`vet` + suite green | Done |

Out of scope (Sprint 53): the cross-project read-only mounts and `guild-mcp` doc-access tools; the guild-master's programme-manager role doc; the milestone close.

### Sprint 51: Activity Fidelity & Party Polish (v0.45.0)

Goal: finish the Guild reforge — surface *what* each busy hero is doing, and make the party screen production-grade (responsive, accessible, graceful edges). All frontend: `/api/guild` already carries `detail`, `lastUsed`, and `sessionCount`. Design in ROADMAP M11.

Milestone: 11

| # | Item | Status |
|---|------|--------|
| 1 | **Action label from `detail`** — when a hero is busy, surface the agent's `detail` (e.g. a tool name) as a themed JRPG action ribbon/speech ("Casting **Edit**", "Reading the runes…"); map common details to flavour, fall back to the raw string. Hidden when idle/sleeping. Reads live on the 3s poll via the diff-update | Done |
| 2 | **Responsive / mobile** — the party roster reflows cleanly on a phone (the app has a 768px breakpoint used elsewhere); heroes scale, frames/gauges stay legible, no horizontal scroll | Done |
| 3 | **Accessibility & graceful edges** — honour `prefers-reduced-motion` (freeze the working/idle loops to a static pose, keep state legible via colour/label); a JRPG-styled empty state ("The guild hall stands empty…") and a first-load state; optional light JRPG stats from `lastUsed`/`sessionCount` (e.g. "Lv" / "last seen") if they fit tastefully | Done |
| 4 | **Docs + close** — CHANGELOG; refresh `guild-preview.html` to include a busy hero with an action label + a reduced-motion note; `go build`/`vet` + `TestHandleGuild` green; ship Milestone 11 | Done |

Out of scope: any new backend activity plumbing (the signal is sufficient); a TUI equivalent; per-archetype bespoke idle poses beyond the shared set.

### Sprint 50: Heroes & Activity Animation (v0.45.0)

Goal: the heart of the Guild reforge — replace the generic colour-permuted "mage" cards with a distinct **Secret-of-Mana-style pixel-art hero per project** whose animation is driven by real activity: **working** when the agent is busy, **at ease** when idle, **resting** when the container is asleep. Rides the existing `GET /api/guild` busy/idle/sleeping signal + 3s polling — no new activity plumbing. Design in ROADMAP M11.

Milestone: 11

| # | Item | Status |
|---|------|--------|
| 1 | **Distinct per-project hero** — deterministic archetype (e.g. knight / mage / archer / sprite) **and** palette from the project name (extend the existing `nameToHue`/`avatarColors` in `guild.js`), rendered as crisp pixel art (CSS box-shadow sprite grid or inline SVG with `image-rendering: pixelated`; self-contained, no external image assets). At least ~4–6 visually distinct archetypes so a programme of projects reads as a varied party | Done |
| 2 | **Activity-driven animation states** — bind the card's animation to `member.activity`: `busy` → an active working/casting loop (tool-swing, spell shimmer), `idle` → a calm idle-breathing/at-ease loop, `sleeping` → a resting loop (the existing ZZZ, dimmed). Smooth CSS transitions between states on the 3s poll; keep the diff-update (no flicker) already in `renderGuildMembers` | Done |
| 3 | **Secret-of-Mana UI framing** — reskin `guild.css`: ornate rounded panel/border frame per hero, retro pixel/serif JRPG type, a Mana-esque palette, the "HP" bar restyled as a proper JRPG gauge (keep it bound to `progressPct`), party-roster header. Cohesive, not garish | Done |
| 4 | **Wire-up + verification aids** — keep `/api/guild` + `showGuildView` polling intact; `go build` + existing `TestHandleGuild` green (extend if the JSON shape changes). Add a self-contained `internal/web/static/guild-preview.html` that renders the three states (busy/idle/sleeping) with mock data so the look can be reviewed without a running container/browser session. `bash`/`go vet` clean | Done |

Out of scope (Sprint 51): surfacing the agent `detail` ("what it's doing") as an action label/effect; responsive/mobile overlay; `prefers-reduced-motion`; empty/loading polish; final close + any backend `detail` enrichment.

### Sprint 49: Side-by-Side Versions & Rollback (v0.44.0)

Goal: a new install lands *alongside* the current one instead of clobbering it, and switching or rolling back is one command — so a user can try a new version and fall back if it misbehaves. Builds directly on Sprint 48's single archive. Design in ROADMAP M9 (#9).

Milestone: 9

| # | Item | Status |
|---|------|--------|
| 1 | **Versioned install layout (`setup.sh`)** — install into `$PREFIX/versions/<version>/`; maintain `$PREFIX/current` → the active version and point the PATH symlink at `current/daedalus`. Upgrades keep prior versions. Transparently **migrate a legacy flat install** into `versions/<old>/` on the first versioned upgrade; uninstall handles the new layout. `bash -n`; `scripts/test-install.sh` extended | Done |
| 2 | **`daedalus version` subcommand (Go)** — `list` (installed versions, marking current), `use <version>` (repoint `current` + PATH symlink, recording the prior as previous), `rollback` (switch back to the previously-active version). Derives the install prefix from the running binary (`os.Executable`), `DAEDALUS_PREFIX` override for tests. Wire into dispatch + usage + `--help` + completions; unit tests over a fake prefix | Done |
| 3 | **Prune + safety** — `daedalus version prune [--keep N]` removes old versions keeping the last N + current; refuse to remove the current/active version; clear errors on unknown/again-current version. Tests | Done |
| 4 | **Docs + close** — README (versioned install + switch/rollback/prune), CHANGELOG; extended local simulation (install v1 → install v2 alongside → `list`/`use`/`rollback`/`prune` → uninstall, no GitHub/Docker); verify; close Milestone 9 + release | Done |

Out of scope: a web/TUI version switcher; auto-pruning on install (explicit `prune` only); cross-machine/remote version sync.

### Sprint 48: Single Bundled Release Archive (v0.44.0)

Goal: replace the ~27 individual release assets with one self-contained per-platform archive plus a checksums file, and make `install.sh` download and verify a single archive instead of curling each file. The packaging logic is factored into a script both the release workflow and a local simulation call, so the whole chain is verifiable here without GitHub or Docker. Foundation for side-by-side installs (M9 #9) and the Homebrew formula (M10 #11). Design in ROADMAP M9 (#8).

Milestone: 9

| # | Item | Status |
|---|------|--------|
| 1 | **`scripts/package-release.sh` — the single packaging source of truth** — given a staging dir of built binaries + runtime files and a version, produce per-platform `daedalus-<os>-<arch>.tar.gz` + a `SHA256SUMS.txt`. `bash -n` clean; deterministic layout | Done |
| 2 | **`release.yml` calls the script** — replace the inline asset-prep (`cp`/`sed`) with `scripts/package-release.sh`; upload the archives + `SHA256SUMS.txt` + `install.sh` (still curl'd raw from master). Keep the changelog body + install one-liner intact | Done |
| 3 | **`install.sh` pulls one archive** — detect OS/arch, download the single `daedalus-<os>-<arch>.tar.gz` + `SHA256SUMS.txt`, verify the checksum, extract into `WORK_DIR`, then exec `setup.sh` — replacing the per-file curl sequence. Preserve `--prefix`/link flags + version patching; clear error if the archive/checksum is missing or mismatched | Done |
| 4 | **Local end-to-end simulation + docs + close** — `scripts/test-release-bundle.sh`: build host binaries → `package-release.sh` → run `install`/`setup` from the archive into a temp prefix, asserting binaries + runtime files land and the symlink works (no GitHub, no Docker). `bash -n` on every touched script. CHANGELOG; README/CONTRIBUTING install notes; ship | Done |

Out of scope: side-by-side versioned installs (#9, next sprint) and the Homebrew formula (M10); keeping the old individual-file assets as a parallel/back-compat path (new installs use the archive — older `install.sh` copies pin their own tag).

### Sprint 47: First-Run Onboarding & Value Proposition (v0.43.0)

Goal: close the "installed — now what?" gap. A new user gets a clear first step after install, and the README + first-run messaging say what Daedalus is and why in one breath. The messaging half of Milestone 8 (#45, #46), building on Sprint 46's doc-bootstrap backbone (`daedalus docs scaffold`). Design in ROADMAP M8.

Milestone: 8

| # | Item | Status |
|---|------|--------|
| 1 | **`daedalus init`** — a first-step command that carries a new user from install to first session: getting-started guidance (register a project, scaffold docs, start a session) with next-step hints; optionally bootstraps the current directory's docs via `core.ScaffoldDocs`. Host-side, testable (#45) | Done |
| 2 | **Post-install next-steps** — `install.sh` prints a clear getting-started pointer on a successful install (what to run next), pointing at `daedalus init` (#45) | Done |
| 3 | **Sharpen the value proposition (#46)** — tighten the README opening + first-run / `--help` messaging to the "hands-off AI coding in a safe container" pitch; say what it is and why in one breath | Done |
| 4 | **Docs + close** — CHANGELOG; usage/help; verify; close Milestone 8 + release | Done |

Out of scope: any in-container/first-session UX that needs a running Docker daemon (host-side onboarding only); a GUI wizard.

### Sprint 46: Bootstrap Conformant Project Docs (v0.43.0)

Goal: turn "read `docs/PROJECT-INIT.md` and hope" into one command — `daedalus docs scaffold [dir]` writes the required-doc skeletons (`core.RequiredDocs()`), already conformant to the structured-docs contract so `daedalus docs lint` passes on a fresh project. The concrete first step of Milestone 8's "install → first productive session" arc: a new project starts with a valid roadmap arc instead of an empty tree. Design in ROADMAP M8 (#54).

Milestone: 8

| # | Item | Status |
|---|------|--------|
| 1 | **`core.ScaffoldDocs(dir, force)` (core)** — write the 8 `RequiredDocs()` skeletons from templates; skip existing files unless `force`; return created/skipped lists. Tests assert the output parses and `ValidateDocs` is clean (one In-Progress milestone stub + a current-sprint stub linked to it). | Done |
| 2 | **Single source of truth for templates** — factor the skeletons so `docs/PROJECT-INIT.md` and the scaffolder can't drift; the ROADMAP/SPRINTS stubs must satisfy the same strict-format checks `docs lint` enforces. Tests | Done |
| 3 | **`daedalus docs scaffold [dir] [--force]` (CLI)** — wire into `manageDocs` beside `lint`; default to cwd; print a created/skipped summary; usage + `docs help` text | Done |
| 4 | **Docs + close** — document `docs scaffold` in README + `docs/structured-docs.md` (sibling of `docs lint`); CHANGELOG; verify `docs lint` passes on freshly scaffolded output; ship | Done |

### Sprint 45: Project-Management MCP Tools & File-Derived State (v0.42.0)

Goal: give the in-container agent MCP tools to manage the roadmap lifecycle (add/move/remove/start/finish/pause milestones & sprints), and derive project *read* state from files — replacing the unreliable self-report write tools. daedalus offers and validates its own writes; it does not gate the agent (it launches the CLI, it is not the agent's harness). Design in ROADMAP M7.

Milestone: 7

| # | Item | Status |
|---|------|--------|
| 1 | **`Paused` lifecycle state (core)** — add `StatusPaused` to `core/status.go`; recognize `(Paused)` in milestone/sprint headers and a `Paused` item cell in `ParseMilestones`/`ParseSprints`; extend `PhaseOf` + `ValidateDocs`. Tests | Done |
| 2 | **Structured doc writer (core) — the crux** — surgical, prose-preserving edits to `ROADMAP.md`/`SPRINTS.md`: `SetMilestoneStatus`, `AddMilestone`, `RemoveMilestone`, `AddSprint`, `SetSprintStatus`, `MoveSprint`, `RemoveSprint`, `RollSprintToHistory`. Round-trip + prose-preservation tests | Done |
| 3 | **Invariant validation on write (core)** — refuse edits producing an inconsistent roadmap (>1 In Progress milestone; current sprint not linked to it; finish a sprint with unfinished items unless forced; finish a milestone with an open sprint). Reuses `ValidateDocs`. Tests | Done |
| 4 | **Lifecycle MCP tools (`cmd/project-mgmt-mcp`)** — `add/remove/move/start/finish/pause_milestone` + `…_sprint`, each reading `ROADMAP.md`/`SPRINTS.md`, applying the #2 mutation, writing back, returning new state or a structured error. Tests; register in the server (+ `internal/mcpclient` if consumed) | Done |
| 5 | **File-derived read state (#52)** — derive vision (`VISION.md`), version (`VERSION`), progress (sprint item statuses → %) host-side; remove the self-report write tools (`report_progress`/`set_vision`/`set_version`). Point host readers at the derived source. Tests | Done |
| 6 | **Agent guidance + docs + close** — tool descriptions as agent guidance; document tools + `Paused` in `docs/structured-docs.md` (+ README); CHANGELOG; dogfood; close M7 + release | Done |

Out of scope (deferred): any enforcement/gating of the agent (impossible — capability only); a human-facing CLI for these tools; a web reordering UI; the #47/#48 coordinator-staleness work.

### Sprint 44: Sidebar Sprint Pipeline (v0.41.0)

Goal: surface the active milestone and its sprints in the session sidebar, framed by **ship-pipeline state** (Building → Ready → Shipped, + optional Proposed) rather than calendar time — the light version of the agentic reframe (keep the word "sprint"; derive phase from existing fields; make the verify/ship gate first-class). Design in ROADMAP M6.

Milestone: 6

| # | Item | Status |
|---|------|--------|
| 1 | `core.PhaseOf(Sprint) SprintPhase` (Shipped / Ready / Building / Proposed) derived from `Version` + item statuses, plus a done/total progress helper, with tests | Done |
| 2 | `GET /api/projects/{name}/milestone-sprints` — the active (In Progress) milestone + its sprints with derived phase and progress; handler + tests | Done |
| 3 | Sidebar "Sprints" section (`#docs-sidebar`) — markup, `loadMilestoneSprints`, renderer, phase-badge CSS; wired into `loadSidebar`. Order: Building, Ready (accented), Proposed, Shipped (dimmed) | Done |
| 4 | Optional: parse a `Status: Planned` sprint / `## Planned Sprints` section so the **Proposed** bucket can be non-empty (defer-able) | Done |
| 5 | Docs: define M6 (ROADMAP, In Progress), open Sprint 44 (SPRINTS, `Milestone: 6`), note the phase model in `docs/structured-docs.md` | Done |

Out of scope (deferred): the full sprint → batch/increment vocabulary rename; a rich planned-sprint planning UI; a mobile sprints overlay.

### Sprint 43: Milestone 5 Verification & Hardening (v0.40.0)

Goal: verify the Milestone 5 implementation on real Docker + a device — it was built in a container with no daemon or browser, so every image/container/volume/mobile behaviour is code-complete but unverified — fix what breaks, close the deferred pieces, and finish the Milestone 4 tail. Step-by-step in `docs/m5-verification.md`; design in `docs/milestone-5-plan.md`.

Milestone: 5

| # | Item | Status |
|---|------|--------|
| 1 | Build every Dockerfile target on real Docker (#51 restructure) and confirm the cache win — a Daedalus-binary change no longer busts the toolchain download layers. **Done 2026-08-04**: all six targets (base/utils/dev/godot/copilot-base/copilot-dev) build on a real host; cache win confirmed (a binary touch reused 20 cached layers, only the final COPYs re-ran) via `scripts/verify-m5.sh build`. | Done |
| 2 | Runtime verification on a real project: #55 skills/`.daedalus` mounts present; #37 shared Claude versions + #21 shared `.m2` populate under `<DataDir>/shared/`; #27 `/opt/tools` binary survives a stop/restart. **Watch the uid/permission assumption** (the top risk). **In progress 2026-08-04**: the top risk is now instrumented — daedalus records the build uid (`<DataDir>/build-uid`) and the coordinator logs a clear warning when it runs as a different uid (the exact "Permission denied" cause), turning the cryptic failure into a diagnosis + fix. Runbook §2 (`docs/m5-verification.md`) made executable (copy-paste inspect/exec/writability snippets). **Done 2026-08-04**: verified on a real host via `scripts/verify-m5.sh mounts` — uid preflight clean (build=run=container=1000), all five mounts present + writable, #27 tool survived a stop/restart. | Done |
| 3 | Trust idempotency — confirm an older project cache no longer fires the "trust this folder?" dialog. **In progress 2026-08-03**: the entrypoint force-set is regression-tested (`scripts/test-trust-idempotency.sh`, wired into CI — old-cache fixtures assert the trust keys are forced true, MCP servers merged, user data preserved, idempotent) and hardened non-fatal so a malformed cache can't crash startup under `set -e`. **Done 2026-08-04**: verified on a real host — no "trust this folder?" dialog on a fresh attach or after an old-cache (trust keys dropped) restart. | Done |
| 4 | Mobile #29 on a phone — reconnect + repaint on a backgrounded tab and a Wi-Fi/cellular switch. **Done 2026-08-03**: verified on a real device; mobile web session confirmed end-to-end (terminal touch-scroll, milestones overlay). | Done |
| 5 | Close deferral: pin the Claude/Copilot installers to a version + checksum (the `TODO(#51)` markers; supply-chain). **In progress 2026-08-04**: both installers pinned via Dockerfile build args (`CLAUDE_VERSION=2.1.221`, `COPILOT_VERSION=v1.0.78`) instead of unpinned `latest`; both installers checksum-verify the downloaded binary (Claude vs. the release `manifest.json`, Copilot vs. `SHA256SUMS.txt`). **Done 2026-08-04**: confirmed on a real build — `claude --version` = 2.1.221, `copilot --version` = 1.0.78. | Done |
| 6 | Close deferral if needed: Maven read-only-base + per-project overlay (#21), should the simple shared `.m2` show cross-project pollution. **Closed 2026-08-04 — no action**: a shared writable `.m2` is standard, safe practice (immutable coordinate-keyed artifacts); no overlay built. Revisit only if pollution is observed. | Done |
| 7 | Retire the classic tmux launch path — the Milestone 4 cleanup tail — once the runner default is proven. **Done 2026-08-01**: runner path is the only launch path; `internal/session`, the `DAEDALUS_USE_TMUX`/`DAEDALUS_USE_RUNNER` toggle, the `--no-tmux` flag + `no-tmux`/`tmux-prefix` config, and the Web tmux/control relays are removed. | Done |

All items done. Items 1–5 and 7 were verified on a real Docker host + a phone (via `scripts/verify-m5.sh` and `docs/m5-verification.md`); item 6 (Maven overlay) closed with no action. Milestone 5 complete; shipped as **v0.40.0**.

### Sprint 41: Trust-Prompt & Runner Terminal Fidelity (v0.40.0)

Goal: close the Web-UI-hangs-on-trust-prompt gap (Backlog #38) that blocks making the runner path the default. Two layers — (1) eliminate the redundant workspace-trust prompt inside the container (the container is already the trust boundary); (2) make the runner relay robust to any early one-shot full-screen prompt via initial PTY sizing and repaint-on-attach — then flip the runner path to default and retire the tmux launch path. Milestone 4 endgame.

Milestone: 4

| # | Item | Status |
|---|------|--------|
| 1 | Layer 1 — pre-seed workspace trust in the default `claude.json` (`projects["/workspace"].hasTrustDialogAccepted`) so Claude's "trust this folder?" dialog never fires inside the container | Done |
| 2 | Layer 2a — initial PTY sizing in `daedalus-runner`: size the PTY at startup (default 80×24, `--cols`/`--rows`) instead of creack/pty's 0×0 default, routed through the hub, with unit tests | Done |
| 3 | Layer 2b — repaint-on-attach: reconstruct the current screen on attach so one-shot dialogs render for late/second/same-size viewers. Delivered as **smart replay-from-boundary** (`ScreenSnapshot` replays scrollback from the last screen boundary) rather than a SIGWINCH nudge; see `docs/runner-repaint-design.md#decision-sprint-41` | Done |
| 4 | End-to-end verification — automatable half (`cmd/daedalus-runner/repaint_e2e_test.go` + `e2e/run-repaint.sh`, green) plus the manual real-Docker + Claude parity pass (`e2e/runner-parity-runbook.md`). **Passed 2026-07-27:** the trust dialog reconstructs on every attach tested — primary render (T1), a second CLI client at a different size (Layer 2a), and a clean same-size detach/reattach (Layer 2b snapshot), and the **Web painted the live prompt instead of hanging (#38 resolved)**. No blank/stale in any case. Residuals below. | Done |
| 5 | Flip the runner path to default and retire the tmux launch path. **Flip landed 2026-07-27** (`669b425`, `core.UseRunner()`: runner is the default, opt out with `DAEDALUS_USE_TMUX=1`; legacy `DAEDALUS_USE_RUNNER=1` still honored). The tmux-launch-path retirement was spun out to Sprint 43 (item 7), deferred until the runner default proves out. | Done |

**Runner-path hardening (surfaced while dogfooding the parity pass).** A chain of integration bugs that made the runner path unusable end-to-end, now fixed: the Web couldn't start runner sessions (`feat/web-runner-autostart`); `docker compose run --rm --detach` removed the container before the runner bound its socket — the root cause of the "socket did not appear" failures (`fix/coordinator-drop-rm-flag`); the CLI's tmux/duplicate guard blocked runner re-attach (`fix/cli-runner-attach-guard`); stale sessions for out-of-band-killed containers were handed back to callers (`fix/coordinator-reap-stale-sessions`); plus stale-container reaping before start, running-container guards, and start/timeout logging so the next failure isn't a silent 30s hang.

**Parity-pass residuals (2026-07-27, low-risk).** The pass verified the trust-prompt surface across Parts A/B/C/E; two things were deliberately not closed and don't block the item-5 flip:
- **Other one-shot surfaces not separately exercised** — the `--resume` picker, login, and copilot startup UIs. Same repaint-on-attach path as the verified trust prompt, so low-risk. Note the picker specifically isn't reachable through daedalus (its `--resume` requires a session id → direct resume, no picker; a picker needs a container shell, Backlog #6).
- **Mobile Enter-submit not cleanly confirmed on a physical phone** — the Web painted and answered fine on desktop, but the phone `\r`-submits assumption behind the mobile-send fix was not definitively exercised on-device. Tracked separately as part of the unverified-web-UI batch.

Also fixed while running the pass: two pre-existing "`./test.sh` as root in the golang container" failures — `TouchProject` tests relied on a `chmod` that root bypasses (now skipped when euid==0), and `TestIntegration_DaemonBinary`'s inner `go build` hit git "dubious ownership" during VCS stamping (now `-buildvcs=false`, matching `build.sh`).

### Sprint 42: Structured Project Documents & Dashboard Journey

Goal: make a project's own markdown the machine-readable source of truth, and turn the per-project dashboard into a file-derived "journey" — Purpose → Arc → Backlog. Ran in parallel with Sprint 41 on `development`; landed but unreleased. Cross-cutting DX/tooling, not tied to a single milestone.

| # | Item | Status |
|---|------|--------|
| 1 | Parse ROADMAP milestones (`core.ParseMilestones`, tri-state, neutral `core.Status`) and link a sprint to its milestone via a `Milestone: N` line in `core.ParseSprints` | Done |
| 2 | Aggregate `GET /api/projects/{name}/overview` (vision + milestones + current sprint + backlog in one fetch) plus `/milestones`; host-side `mcpclient.ReadMilestones` | Done |
| 3 | Cross-file `core.ValidateDocs` (contradictions = errors, information loss = warnings) and raw-text `core.LintHeadings` (catch silently-dropped headings), surfaced as `daedalus docs lint [--ci]` | Done |
| 4 | `docs/structured-docs.md` — the parseable-markdown contract the parsers rely on | Done |
| 5 | Frontend project-journey dashboard — replace the 5-KPI grid with Purpose → Arc (current sprint nested in the in-progress milestone) → Backlog, fed by `/overview` | Done |
| 6 | Reconcile `docs/PROJECT-INIT.md` to the structured-docs model (ROADMAP = milestones; add SPRINTS/BACKLOG; parseable templates verified against `daedalus docs lint`) and relocate it under `docs/` | Done |

**Frontend not yet browser-verified.** The journey dashboard is code-complete, static-checked, and its data path is verified against this repo's real documents, but it has never been rendered in a browser (no node in the build sessions). It rides the Sprint 41 real-Docker parity pass for a real paint against the approved mockup.

### Sprint 40: Coordinator-as-Daemon (v0.39.0)

Delivered 2026-07-11. Second slice of Milestone 4. Promoted `internal/coordinator` from an in-process, per-CLI map into a long-lived host daemon (`daedalus-coordinator`) exposing an HTTP-over-Unix-socket API, with a Go client, ssh-agent-style auto-spawn, and `sessions.json` persistence reconciled against `docker ps` across restarts. CLI and Web both attach through the daemon, so runner sessions are host-wide discoverable.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/coordinator/daemon.go` — HTTP-over-UDS server (`POST`/`GET`/`GET {name}`/`DELETE /sessions`), reusing the `Coordinator` type | Done |
| 2 | `sessions.json` persistence under `DataDir/.daedalus/` — write-on-change, load + `docker ps` reconcile at startup | Done |
| 3 | `internal/coordinator/client.go` — Go client mirroring the `Coordinator` method shape; swap by constructor | Done |
| 4 | `cmd/daedalus-coordinator` daemon binary + `daedalus coordinator start/stop/status`; systemd unit + launchd plist under `contrib/` | Done |
| 5 | Rewire CLI `launchProjectViaRunner` and Web `?mode=runner` to the daemon client with ssh-agent-style auto-spawn (TUI list deferred) | Done |
| 6 | Deprecate the in-process path; retain `Coordinator` as the daemon's engine (one non-test caller) | Done |
| 7 | Real Unix-socket integration test booting the daemon binary against a mock `docker` on PATH, driving Start/List/Get/dup-Start/Stop/Get | Done |

### Sprint 39: Runner Foundation & Foreman Removal (v0.38.0)

Delivered 2026-07-11. First slice of Milestone 4 (Layered Runner / Coordinator Architecture). New `daedalus-runner` PID-1 binary inside the container, `runproto` wire protocol, host-side `runclient` and `coordinator`, and CLI + Web attach paths (`DAEDALUS_USE_RUNNER=1`, `?mode=runner`). Foreman removed wholesale. Large god-object refactors of `main.go`, `web.go`, `tui/`, and `registry.go`. Parallel test installs. `install.sh` version-recording fix.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/runproto` — host ↔ runner wire protocol (`Hello`, `Output`, `Input`, `Resize`) | Done |
| 2 | `cmd/daedalus-runner` — PID-1 binary owning the container PTY with socket fanout | Done |
| 3 | `internal/runclient` — host-side socket client with scrollback replay and detach | Done |
| 4 | `internal/runner` — per-runner `Adapter` interface plus `claude` and `copilot` implementations | Done |
| 5 | `internal/coordinator` — host-side lifecycle owner: `Start` / `Get` / `List` / `Stop` with docker-compose-run and socket-readiness wait | Done |
| 6 | CLI runner path — `DAEDALUS_USE_RUNNER=1` short-circuits `launchProject` to `launchProjectViaRunner`, attaching via runclient | Done |
| 7 | Web terminal `?mode=runner` — `runnerRelay` bridges the runner socket to the browser WebSocket | Done |
| 8 | Foreman deprecated wholesale — CLI subcommand, HTTP routes, cascade machinery, Web view all removed | Done |
| 9 | Refactor: split `cmd/daedalus/main.go` (1674 → 171 line dispatcher + 12 topic files) (Backlog #50) | Done |
| 10 | Refactor: split `internal/web/web.go` god-object (1196 lines / 31 methods → topic files) (Backlog #49) | Done |
| 11 | Refactor: extract `controlRelay` from `handleTerminalControl` | Done |
| 12 | Refactor: split `internal/tui/tui.go` and `core/registry.go` into topic files | Done |
| 13 | Refactor: deduplicate `ShellQuote` — route `session` and `web` through `core` | Done |
| 14 | Parallel test installs — `--link-name`, `--container-prefix`, `--tmux-prefix`, `--image-prefix` on `install.sh`/`setup.sh` with matching `core.Config` support | Done |
| 15 | Web endpoints `/sprints`, `/backlog`, `/strategic-roadmap` to match post doc-split frontend (Backlog #34) | Done |
| 16 | Fix: runner-attach race — coordinator waits for socket before returning | Done |
| 17 | Fix: large paste kills WebSocket in tmux control mode (Backlog #47, #48) | Done |
| 18 | Fix: `install.sh` recorded `"version": "unknown"` — patch release tag into `config.json` before `setup.sh` | Done |

### Sprint 38: Document Structure Split (v0.37.0)

Delivered 2026-04-18. Separated the monolithic ROADMAP.md into three purpose-specific files — ROADMAP.md (strategic milestones), BACKLOG.md (prioritised work items), SPRINTS.md (sprint execution) — and updated all parsers, MCP tools, and the MCP client to support the new structure.

| # | Item | Status |
|---|------|--------|
| 1 | Split ROADMAP.md — extract backlog items to BACKLOG.md and sprint data to SPRINTS.md, keep only strategic milestones in ROADMAP.md | Done |
| 2 | `core/backlog.go` — `BacklogItem` type and `ParseBacklog()` parser with tests | Done |
| 3 | `core/roadmap.go` — rename `ParseRoadmap` to `ParseSprints` to reflect new file structure, add backward-compatible alias, with tests | Done |
| 4 | `cmd/project-mgmt-mcp/` — new `get_sprints`, `get_backlog`, `get_strategic_roadmap` MCP tools with `readSprintsFile()` fallback (SPRINTS.md → ROADMAP.md), with tests | Done |
| 5 | `internal/mcpclient/` — update MCP client methods for new tool names and add new methods for backlog and strategic roadmap, with tests | Done |
| 6 | Documentation — SPRINTS.md structure cleanup, VERSION, CHANGELOG | Done |

### Sprint 37: History Mode UX & Bug Fixes (v0.33.0)

Delivered 2026-04-18. History/scroll mode UX, crash recovery, Foreman roadmap fix, blank terminal fix.

| # | Item | Status |
|---|------|--------|
| 1 | `inHistoryMode` state tracking in `terminal.js` with `enterHistoryMode()` / `exitHistoryMode()` functions | Done |
| 2 | Visual banner (`#history-banner`) with "HISTORY MODE" label, hint text, and Exit button in `index.html` + `style.css` | Done |
| 3 | Exit via Esc key, any keystroke, or Exit button — sends `live-capture` to restore live viewport | Done |
| 4 | `CaptureVisible()` method on `ControlSession` and `live-capture` WebSocket message handler in `web.go` | Done |
| 5 | History mode state reset on WebSocket close, error, and `disconnectTerminal()` | Done |
| 6 | Foreman roadmap display — `showDashboard()` now resets roadmap panel and auto-loads via `loadRoadmap()`. Roadmap visible immediately when opening a project from Foreman or project list (backlog #41) | Done |
| 7 | Web UI blank terminal on attach — `ws.onopen` now sends `live-capture` request after resize to populate terminal immediately on connect (backlog #42) | Done |

### Sprint 36: tmux Control Mode — Web Terminal Relay (v0.32.0)

Goal: wire the ControlSession into the Web UI terminal as an alternative to the PTY relay. Add scrollback request support via WebSocket. Both modes coexist — control mode activates via `?mode=control` query parameter.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/web/web.go` — `handleTerminalControl()` handler using `ControlSession` instead of PTY, with `readControlMessages` / `writeControlMessages` relay goroutines | Done |
| 2 | WebSocket scrollback — client sends `{"type":"scrollback","lines":N}`, server calls `CapturePane()` and returns `{"type":"scrollback-response","content":"..."}` | Done |
| 3 | `internal/web/static/terminal.js` — add scrollback request message type and render response | Done |
| 4 | Tests and documentation | Done |

### Sprint 35: tmux Control Mode — Control Session & Parser (v0.31.0)

Goal: implement the control session package and message parser (Phase 1 of the tmux control mode plan). New `ControlSession` type that spawns `tmux -C attach-session`, parses `%output/%begin/%end/%error` messages, and provides `SendKeys()`, `CapturePane()`, and `ResizeWindow()` methods.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/session/controlparser.go` — `ControlMessage` type and `ParseControlLine()` parser for all `%`-prefixed message types, with tests | Done |
| 2 | `internal/session/control.go` — `ControlSession` struct with `Start()`, `SendKeys()`, `CapturePane()`, `ResizeWindow()`, `ReadMessage()`, `Close()` methods | Done |
| 3 | `internal/session/control_test.go` — unit tests for parser (all message types, edge cases) and integration tests for ControlSession with MockExecutor | Done |
| 4 | Documentation — ARCHITECTURE, CHANGELOG, VERSION | Done |

### Sprint 29: The Foreman Agent — Core Loop (v0.24.0)

Goal: Daedalus itself becomes an AI-driven project manager. The Foreman reads roadmaps, maintains a plan, monitors worker agents, and reports through the Web UI. Runs as a goroutine inside `daedalus web`.

| # | Item | Status |
|---|------|--------|
| 1 | `core/foreman.go` — `ForemanConfig`, `ForemanState`, `ForemanPlan` pure types | Done |
| 2 | `internal/foreman/foreman.go` — Foreman main loop: read programme, read roadmaps, build plan, monitor agents, report status | Done |
| 3 | `internal/foreman/planner.go` — sprint planning logic (reads roadmaps, proposes next actions) | Done |
| 4 | `internal/foreman/monitor.go` — monitoring loop: poll MCP client and agent observer for worker state | Done |
| 5 | `cmd/daedalus/main.go` — `daedalus foreman start/stop/status` subcommands | Done |
| 6 | `internal/web/` — `/api/foreman/status` endpoint, Foreman console panel in Web UI | Done |
| 7 | Documentation — ARCHITECTURE, CHANGELOG, VERSION, README | Done |

### Sprint 28: Agent Observability (v0.23.0)

Goal: define the agent observation interface and implement a container-status-based observer. Adds real-time agent state indicators to the Web UI. Partial implementation of backlog item 16 — full ACP integration deferred until the protocol is publicly stable.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/agentstate/` — `AgentState` enum, `Observer` interface, `ContainerObserver` implementation | Done |
| 2 | `internal/web/` — `GET /api/projects/{name}/state` endpoint returning agent state | Done |
| 3 | Web UI — agent state indicator (colored dot) on project cards in the list view | Done |
| 4 | `internal/foreman/` — `AgentObserver` interface matching `agentstate.Observer` | Done |
| 5 | Documentation — ARCHITECTURE, CHANGELOG, VERSION | Done |

### Sprint 27: Daedalus as MCP Client (v0.22.0)

Goal: Daedalus consumes the project-mgmt-mcp server from the host side via `docker exec` + stdio transport. Enables programmatic reading of project state and aggregated programme views. Implements backlog item 18.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/mcpclient/` — MCP client package using go-sdk, transport via `docker exec` + stdio | Done |
| 2 | High-level methods: `ReadProgress()`, `ReadRoadmap()`, `GetCurrentSprint()` | Done |
| 3 | `daedalus programmes show <name>` — aggregate progress from all member projects via MCP client | Done |
| 4 | Documentation — ARCHITECTURE, CHANGELOG, VERSION, README | Done |

### Sprint 26: Roadmap Parsing and Sprint Decomposition (v0.21.0)

Goal: Daedalus can read a ROADMAP.md file and parse it into structured sprint data. Adds a roadmap API endpoint and MCP tools for agents to query sprint status. Implements backlog item 17.

| # | Item | Status |
|---|------|--------|
| 1 | `core/sprint.go` — `Sprint`, `SprintItem`, `SprintStatus` types (pure, zero I/O) | Done |
| 2 | `core/roadmap.go` — `ParseRoadmap(markdown) ([]Sprint, error)` parser for Daedalus-native ROADMAP.md format | Done |
| 3 | `internal/web/` — `GET /api/projects/{name}/roadmap` endpoint, collapsible side panel in Web UI | Done |
| 4 | `cmd/project-mgmt-mcp/` — `get_roadmap` and `get_current_sprint` tools | Done |
| 5 | Documentation — ARCHITECTURE, CHANGELOG, VERSION, README | Done |

### Sprint 25: Programme Data Model and CLI (v0.20.0)

Goal: declare multi-project programmes with dependency relationships. Users can model project topology even without the Foreman. Pure data model sprint — no orchestration yet.

| # | Item | Status |
|---|------|--------|
| 1 | `core/programme.go` — `Programme`, `DependencyEdge`, `DependencyGraph` types; `TopologicalSort()`, `DetectCycles()`, `Downstreams()`, `Upstreams()` pure functions with tests | Done |
| 2 | `internal/programme/` — `Store` with `List`, `Read`, `Create`, `Update`, `Remove`, persisted to `programmes.json` with tests | Done |
| 3 | `core/config.go` — add `Programme` field and `ProgrammesArgs` to Config; `ProgrammesDir()` method | Done |
| 4 | `cmd/daedalus/main.go` — `daedalus programmes` subcommand: list, show, create, add-project, add-dep, remove | Done |
| 5 | Shell completions for `programmes` subcommand in bash, zsh, fish | Done |
| 6 | Documentation — update ARCHITECTURE.md, CHANGELOG.md, VERSION, README.md | Done |

### Sprint 24: Project Management MCP Server (v0.19.0)

Goal: add a second MCP server (`project-mgmt-mcp`) inside each container so Claude Code can report progress, set vision/version, and read sprint items. Daedalus reads progress via bind-mounted `.daedalus/progress.json`. Implements backlog item 14.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/progress/` package — pure progress file read/write operations with tests | Done |
| 2 | `cmd/project-mgmt-mcp/main.go` — new MCP server binary with `report_progress`, `set_vision`, `set_version`, `get_progress` tools | Done |
| 3 | `core/command.go` — mount `.daedalus/` directory into containers via `BuildExtraArgs` | Done |
| 4 | `claude.json` — register `project-mgmt-mcp` MCP server entry | Done |
| 5 | `Dockerfile` — copy `project-mgmt-mcp` binary into image, `entrypoint.sh` — ensure `.daedalus/` directory exists | Done |
| 6 | `build.sh` — build `project-mgmt-mcp` binary alongside existing binaries | Done |
| 7 | `internal/web/` — poll `.daedalus/progress.json` from host and feed into dashboard endpoint | Done |
| 8 | Documentation — update ARCHITECTURE.md, CHANGELOG.md, VERSION, README.md | Done |

### Sprint 23: Project Management View in Web UI (v0.18.0)

Goal: per-project dashboard showing vision, version, time spent, and progress percentage — the foundation for the Foreman agent's reporting layer. Implements backlog item 13.

| # | Item | Status |
|---|------|--------|
| 1 | `core/project.go` — add `ProgressPct`, `Vision`, `ProjectVersion` fields to `ProjectEntry` with tests | Done |
| 2 | `internal/registry/` — v2-to-v3 migration (new fields default to zero values) with migration test | Done |
| 3 | `internal/registry/` — `UpdateProjectProgress(name, pct, vision, version)` method with tests | Done |
| 4 | `internal/web/` — `GET /api/projects/{name}/dashboard` endpoint returning progress data with tests | Done |
| 5 | `internal/web/static/` — project detail panel (click project row to see vision, version, total session time, progress bar) | Done |
| 6 | Documentation — update ARCHITECTURE.md, CHANGELOG.md, VERSION, README.md | Done |

### Sprint 22: Runner/Persona Polish & Skill Fix (v0.17.0)

Goal: clean up the runner/persona split — add `daedalus runners` subcommand, separate `personas list` from runners, store persona details in companion `.md` files, fix skill installation path, and harden validation and test coverage.

| # | Item | Status |
|---|------|--------|
| 1 | `daedalus runners` subcommand — list and show built-in runner profiles with shell completions | Done |
| 2 | `personas list` shows only user-defined personas, `personas show` rejects built-in names | Done |
| 3 | Persona `.md` companion file — store CLAUDE.md content alongside `.json` config | Done |
| 4 | Fix `resolvePersonaOverlay` — use `cfg.Persona`, set `cfg.Runner` from `BaseRunner` | Done |
| 5 | `--runner` strict validation (builtins only), `--persona` validation (rejects builtins, checks store) | Done |
| 6 | Skill install target: `~/.claude/commands/` → `/workspace/.claude/skills/` | Done |
| 7 | Dev release workflow fix — replace `softprops/action-gh-release` with `gh release create` | Done |

### Sprint 21: Personas & Runner/Persona Split (v0.16.0)

Goal: allow users to define named persona configurations that layer custom system prompts and tool-permission overrides on top of a built-in runner, selectable via `--persona <name>`. Split the overloaded "agent" concept into **runner** (claude/copilot binary) and **persona** (user-defined overlay).

| # | Item | Status |
|---|------|--------|
| 1 | `core/persona.go` — `PersonaConfig` type, `PersonasDir()`, `ValidatePersonaName()` with tests | Done |
| 2 | `internal/personas` package — Store with List/Read/Create/Update/Remove, unit tests | Done |
| 3 | `core/runner.go` — `LookupRunner` resolves personas to base runner, `ValidRunnerNames` for builtins, update all callers | Done |
| 4 | `core/command.go` — `BuildExtraArgs` injects custom CLAUDE.md and settings mounts for persona overlays | Done |
| 5 | `internal/config` — `--runner` and `--persona` flags with independent validation, legacy `--agent` alias | Done |
| 6 | `daedalus personas` CLI subcommand — list, show, create, remove with help text and shell completions | Done |
| 7 | Rename across codebase — `AGENT` env → `RUNNER`, docker-compose, entrypoint, Dockerfile, all docs | Done |

### Sprint 20: Active Project Filter (v0.15.0)

Goal: add a toggle/filter to the Web UI and TUI that shows only running projects, helping users focus when the project list grows large.

| # | Item | Status |
|---|------|--------|
| 1 | Web UI — filter toggle button in the project list header, filters table to running projects only | Done |
| 2 | Web UI — persist filter state in `localStorage` so it survives page reloads | Done |
| 3 | TUI — keybinding to toggle active-only filter, update project list rendering | Done |

### Sprint 19: Mobile Select Mode (v0.14.0)

Goal: enable native text selection on mobile terminals by overlaying the xterm.js buffer as plain selectable HTML.

| # | Item | Status |
|---|------|--------|
| 1 | Replace Copy button with Select toggle — overlay terminal buffer as selectable `<pre>` text, Done button to dismiss | Done |
| 2 | Force `user-select` and `touch-callout` for real mobile browser compatibility | Done |

### Sprint 17: Mobile-Friendly Web UI (v0.13.0)

Goal: make the web dashboard usable on phones and tablets — scrollable terminal, mobile input area, card-based project list.

| # | Item | Status |
|---|------|--------|
| 1 | Scrollable terminal — increase xterm.js scrollback to 10 000 lines | Done |
| 2 | Multi-line mobile input — textarea + Send button below terminal, Ctrl+Enter submits, xterm.js stdin disabled on mobile | Done |
| 3 | Card-based project list on mobile — hide Target/Last Used columns, flex card layout, larger touch targets | Done |
| 4 | Playwright test suite for the web frontend | |

### Sprint 16: Copilot CLI Support (v0.11.0)

Goal: agent abstraction so projects can use either Claude Code or Copilot CLI, selectable via `--agent copilot` or per-project default.

| # | Item | Status |
|---|------|--------|
| 1 | `core/agent.go` — `AgentProfile` struct, `LookupAgent()`, `ValidAgentNames()`, `ResolveAgentName()` with tests | Done |
| 2 | `Agent` field in `Config`, `AppConfig`, and `applyDefaultFlags` with tests | Done |
| 3 | `BuildAgentArgs()` — agent-aware argument builder, `BuildClaudeArgs()` kept as deprecated alias, `AGENT` in tmux exports, with tests | Done |
| 4 | `--agent` flag parsing with validation in `internal/config` with tests | Done |
| 5 | Wire up in `cmd/daedalus/main.go`, `internal/tui/tui.go`, `internal/web/web.go` — use `BuildAgentArgs`, pass `AGENT` env, update help text and `collectDefaultFlags` | Done |
| 6 | Shell completions for `--agent` in bash, zsh, and fish | Done |
| 7 | `docker-compose.yml` — `AGENT` environment variable | Done |
| 8 | `entrypoint.sh` — agent-aware dispatch (claude/copilot) | Done |
| 9 | `Dockerfile` — `copilot-base` and `copilot-dev` stages with Copilot CLI via gh.io installer | Done |

### Sprint 15: Skill Catalog (v0.10.0)

Goal: shared skill catalog with MCP server for browsing, installing, and publishing skills across projects.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/catalog` package — pure catalog operations (list, read, install, uninstall, create, update, remove) with 21 unit tests | Done |
| 2 | `skill-catalog-mcp` MCP server — 8 tools over stdio using official `github.com/modelcontextprotocol/go-sdk` | Done |
| 3 | Docker integration — skills volume mount in `BuildExtraArgs`, MCP server entry in `claude.json`, binary in Dockerfile | Done |
| 4 | `daedalus skills` CLI subcommand — list, add, remove, show skills from the host | Done |
| 5 | Starter skills — `commit.md` and `review.md` seeded via `go:embed` on first run | Done |
| 6 | Build & install — `build.sh` builds both binaries, `install.sh` includes `skill-catalog-mcp` in runtime files | Done |

### Sprint 14: Display Sharing (v0.9.0)

Delivered 2026-03-21. GUI application rendering from Docker containers on the host screen via X11/Wayland forwarding.

| # | Item | Status |
|---|------|--------|
| 1 | `--display` flag plumbing — Config field, CLI parsing, per-project defaults, help text, shell completions, man page | Done |
| 2 | Display forwarding logic — `DisplayArgs()` in `internal/platform/display.go` for X11 + Wayland, wire into `launchProject()` | Done |
| 3 | First-run prompt — ask during interactive project registration whether to enable display forwarding (default: no) | Done |

### Sprint 13: Platform & Accessibility (v0.8.3)

Delivered 2026-03-20. WSL2 web access, dev releases, browser tab title, code quality improvements.

| # | Item | Status |
|---|------|--------|
| 1 | WSL2 Web UI access — auto-detect WSL2, bind to `0.0.0.0`, print VM IP for Windows browser access | Done |
| 2 | Dev release workflow — rolling `dev` pre-release on push to master with `VERSION-dev+SHA` binaries | Done |
| 3 | Browser tab title — set the Web UI tab title to include the name of the active project | Done |
| 4 | Core package purity — move `PrintBanner()` from `core/banner.go` to `cmd/daedalus/`, keeping `ReadVersion()` in core. Restores the zero-I/O invariant for the `core/` package | Done |
| 5 | Executor test coverage — add `internal/executor/executor_test.go` with tests for `MockExecutor` (call recording, result lookup, `HasCall`/`FindCall`/`FindCalls` queries) | Done |
| 6 | Fix stale test fixture — update 13 hardcoded `"0.8.1"` version strings to `"0.8.2"` in `cmd/generate-manpage/main_test.go` | Done |
| 7 | Refactor `run()` — extract `ensureImageBuilt()`, `launchProject()`, and `resolveProject()` from the 197-line `run()` function in `cmd/daedalus/main.go` to bring it under ~60 lines | Done |

### Sprint 12: Build, Debug & Logging Improvements (v0.8.0)

Goal: improve the build workflow, add diagnostic tooling, and set up release documentation.

| # | Item | Status |
|---|------|--------|
| 1 | Standalone `--build` — allow `daedalus --build` without requiring a project name or path, rebuilding the image for the current directory or all registered projects | Done |
| 2 | Verbose `--debug --build` output — when `--debug` is combined with `--build`, log all environment variables and the resolved paths for Dockerfile and docker-compose.yml | Done |
| 3 | File logging — write runtime logs to a persistent log file (e.g. `~/.local/share/daedalus/daedalus.log` or configurable path) for post-mortem debugging | Done |
| 4 | Release changelog — show a curated changelog / new features summary on the GitHub Release page | Done |
| 5 | Auto-rebuild after install/upgrade — detect when runtime files (Dockerfile, entrypoint, etc.) have changed and rebuild the Docker image on next project start | Done |
| 6 | Install script test harness — run the installer in a chroot or lightweight container to validate install/upgrade/uninstall flows without affecting the host | Done |

### Sprint 33: Project Workflow Improvements (v0.29.0)

Delivered 2026-04-01. Target switching via config --set, GitHub repo URL/shorthand project creation.

| # | Item | Status |
|---|------|--------|
| 1 | Switch target — add `UpdateProjectTarget()` to registry, handle `target=<stage>` in `daedalus config --set`, validate against known targets | Done |
| 2 | GitHub repo projects — detect GitHub URLs in positional args, clone repo, register as project | Done |
| 3 | Documentation — ARCHITECTURE, CHANGELOG, VERSION | Done |

### Sprint 32: Web UI Authentication (v0.28.0)

Delivered 2026-04-01. Token-based auth for Web UI with login page, session cookies, and --auth/--no-auth flags.

| # | Item | Status |
|---|------|--------|
| 1 | Auth token generation — `AuthToken`/`AuthExpiry` in `AppConfig`, token persisted to `config.json` | Done |
| 2 | `--auth` / `--no-auth` flags — default auth enabled for `web` subcommand | Done |
| 3 | Auth middleware — login page, session cookie, exempt paths | Done |
| 4 | WebSocket auth — cookie or `token` query parameter | Done |
| 5 | Documentation — ARCHITECTURE, CHANGELOG, VERSION, README | Done |

### Sprint 31: Web UI Polish & Skill Paths (v0.27.0)

Delivered 2026-04-01. Favicon, Foreman project navigation, directory-per-skill catalog structure.

| # | Item | Status |
|---|------|--------|
| 1 | Favicon — add an SVG favicon to `internal/web/static/`, link in `index.html` `<head>` | Done |
| 2 | Foreman UI project navigation — make project cards in the Foreman view clickable, navigating to the project detail/dashboard view | Done |
| 3 | Skill install path — change catalog install/read/list to use `{name}/SKILL.md` directory structure instead of flat `{name}.md` files. Update starter skills, MCP server, and all tests | Done |
| 4 | Documentation — ARCHITECTURE, CHANGELOG, VERSION | Done |

### Sprint 30: Programme-Level Cascade Orchestration (v0.25.0)

Delivered 2026-04-01. Cascade propagation through programme dependency graphs with configurable strategies.

| # | Item | Status |
|---|------|--------|
| 1 | `internal/foreman/cascade.go` — cascade logic via `DependencyGraph.Downstreams()`, cascade strategies (`auto`, `notify`, `manual`) | Done |
| 2 | `core/programme.go` — add `Strategy` field to `DependencyEdge` | Done |
| 3 | `internal/web/` — cascade event log in Foreman status API response | Done |
| 4 | `daedalus programmes cascade <name> --dry-run` — preview cascade actions | Done |
| 5 | Documentation — ARCHITECTURE, CHANGELOG, VERSION, README | Done |

### Sprint 18: Fix macOS Installation (v0.12.1)

Delivered 2026-03-24. Portable macOS install support for bash 3.2.

| # | Item | Status |
|---|------|--------|
| 1 | Fix `sed -i` in `install.sh` — use cross-platform `sed_inplace` wrapper for BSD/GNU compatibility | Done |
| 2 | Fix `sed -i` in `scripts/test-install.sh` — same `sed_inplace` wrapper for all 9 `sed -i` calls | Done |
| 3 | Add macOS (`macos-latest`) job to CI workflow — run install tests on both Ubuntu and macOS | Done |
| 4 | Fix symlink resolution in `ScriptDir` — `os.Executable()` returns the symlink path on macOS, so `filepath.EvalSymlinks` is needed to find the real binary directory containing Dockerfile and runtime files | Done |
| 5 | Fix empty array expansion in `install.sh` — `"${FORWARD_ARGS[@]}"` fails with `set -u` on macOS bash 3.2 when no flags are passed; use `${FORWARD_ARGS[@]+"${FORWARD_ARGS[@]}"}` | Done |

### Sprint 11: UX & Installer Polish (v1.2.0)

Delivered 2026-03-08. Docker inspect suppression, TUI keybinding change, upgrade-aware installer.

| # | Item | Status |
|---|------|--------|
| 1 | Suppress `docker inspect` output when starting a container from the web interface | Done |
| 2 | Change TUI kill shortcut from `K` to the `Del` key | Done |
| 3 | Upgrade-aware installer — store version in `config.json`, detect existing install, replace binary and migrate config fields as needed | Done |

### Sprint 10: Container Polish (v1.1.0)

Delivered 2026-03-08. Suppress docker command echo on container startup.

| # | Item | Status |
|---|------|--------|
| 1 | Suppress docker compose command and env exports from terminal on container startup | Done |

### Sprint 9: 1.0 Preparation (v1.0.0)

Delivered 2026-03-07. Stability audit, integration tests, CI/CD, man page, final docs.

| # | Item | Status |
|---|------|--------|
| 1 | Stability audit — review and freeze public API surface (CLI, config, registry, env vars) | Done |
| 2 | End-to-end integration test suite — cross-package workflow tests | Done |
| 3 | Binary releases via GitHub Actions (CI + release workflows, Linux/macOS amd64/arm64) | Done |
| 4 | Man page generation — `daedalus(1)` roff man page from CLI help | Done |
| 5 | Final documentation pass — README, CONTRIBUTING, ARCHITECTURE, CHANGELOG, VERSION bump to 1.0.0 | Done |

### Sprint 8: Structure & Distribution (v0.8.0)

Delivered 2026-03-06. Code restructuring, installation improvements, and documentation.

| # | Item | Status |
|---|------|--------|
| 1 | Configurable `.cache` directory location | Done |
| 2 | Code structure cleanup — move `.go` files out of the root into packages | Done |
| 3 | Usage instructions in README | Done |
| 4 | Remove credential linking into the project container | Done |
| 5 | Improve installation script (`--uninstall`, `data-dir` docs, macOS support) | Done |
| 6 | Documentation for MCP servers (configuration, restrictions) | Done |
| 7 | Documentation for sharing skills across projects | Done |

### Sprint 7: Rebrand & Open Source (v0.7.0)

Delivered 2026-03-05. Rename to Daedalus, add license, restructure documentation.

| # | Item | Status |
|---|------|--------|
| 1 | Rename `agentenv` → `Daedalus` across all source, build, and docs | Done |
| 2 | Update copyright to Techdelight BV | Done |
| 3 | Add Apache-2.0 license | Done |
| 4 | Create `ARCHITECTURE.md` | Done |
| 5 | Restructure all documentation per project standards | Done |
| 6 | Application configuration file (`config.json`) | Done |
| 7 | Deployment/installation script | Done |

### Sprint 6: Developer Experience (v0.6.0)

Delivered 2026-03-02. CLI polish: colored output, input validation, error hints, config subcommand, shell completions.

| # | Item | Issue | Status |
|---|------|-------|--------|
| 1 | Colored CLI output + `--no-color` flag | — | Done |
| 2 | Validate `--port` and `--host` values | #21 | Done |
| 3 | Improved error messages with suggested fixes | — | Done |
| 4 | `daedalus config` subcommand | — | Done |
| 5 | Shell completions (bash, zsh, fish) | — | Done |

### Sprint 5: Registry Enhancements (v0.5.0)

Delivered 2026-03-02. Registry schema versioning, session tracking, default flags, remove subcommand.

| # | Item | Issue | Status |
|---|------|-------|--------|
| 1 | DRY refactor: `ComposeRun` calls `ComposeRunCommand` | #20 | Done |
| 2 | Registry schema versioning and migration framework | — | Done |
| 3 | `RemoveProject` cleans up cache directory | #23 | Done |
| 4 | Batch `RemoveProjects` method | #24 | Done |
| 5 | `daedalus remove <name>` subcommand | — | Done |
| 6 | Per-project default flags | — | Done |
| 7 | Session history tracking | — | Done |

### Hotfix v0.4.1: DinD & Prune Fixes (post-Sprint 4)

Delivered 2026-03-02. Fixed critical DinD bug and addressed major review issues from v0.4.0.

| # | Item | Issue | Status |
|---|------|-------|--------|
| 1 | Fix `extraArgs` placement before service name in `ComposeRun`/`ComposeRunCommand` | #15 | Done |
| 2 | Add `claude` user to `docker` group in Dockerfile | #16 | Done |
| 3 | Move `docker.io` install from `utils` to `dev` stage | #17 | Done |
| 4 | Print runtime warning to stderr when `--dind` is used | #18 | Done |
| 5 | Require `--force` flag for headless `prune` (default to dry-run) | #19 | Done |
| 6 | Add unit tests for `pruneProjects` function | #22 | Done |
| 7 | Guard against `-p` + `prune` skipping confirmation | #25 | Done |

### Sprint 4: Hardening & Docker-in-Docker (v0.4.0)

Delivered 2026-03-02. Resolved all 6 remaining code review issues, added DinD and prune.

| # | Item | Status |
|---|------|--------|
| 1 | Fix hardcoded `--debug` flag — make opt-in (#7) | Done |
| 2 | Quote volume paths in docker-compose.yml (#10) | Done |
| 3 | Add container resource limits (`mem_limit`, `cpus`, `pids_limit`) (#11) | Done |
| 4 | Document install script risk in Dockerfile (#12) | Done |
| 5 | Remove dead `ln -sfr` symlink in Dockerfile (#13) | Done |
| 6 | Remove redundant `mkdir -p` in entrypoint.sh (#14) | Done |
| 7 | Docker-in-Docker `--dind` flag | Done |
| 8 | `daedalus prune` subcommand | Done |

### Sprint 1: Foundation (v0.1.0)

Delivered 2026-02-15. Initial Docker-only release.

- Dockerfile with Claude Code CLI, security hardening (dropped capabilities, no-new-privileges)
- `docker-compose.yml` with read-only filesystem and credential mounting
- `entrypoint.sh` launching Claude Code with `--dangerously-skip-permissions`
- Pre-approved tool settings via `.claude/settings.json`

### Sprint 2: Go Migration & Core Features (v0.2.0)

Migrated from 314-line bash script to Go binary. Added project management.

- Complete rewrite: `run.sh` → `daedalus` Go binary
- Project registry (`.cache/projects.json`) with atomic writes
- tmux session wrapping with detach/reattach
- CLI subcommands (`list`, `--help`, positional args)
- Multi-stage Dockerfile (base, utils, dev, godot)
- Resolved 10 code review issues inherited from bash era

### Sprint 3: UI Layer & Architecture (v0.3.0)

Three UI surfaces sharing one core. Clean architecture extraction.

- TUI dashboard (`daedalus tui`) — bubbletea + lipgloss
- Web UI dashboard (`daedalus web`) — REST API + xterm.js terminal via WebSocket/PTY
- `core/` package extraction — pure types and functions, zero I/O imports
- Copyright headers on all source files
- 113 tests total, zero regressions
- Resolved 6 additional code review issues



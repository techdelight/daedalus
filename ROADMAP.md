# Roadmap

## End Goal

Daedalus orchestrates multiple coding agents (Claude Code, Copilot CLI, ...) across a programme of projects through a layered runtime: a uniform runner-adapter shim, a `daedalus-runner` PID-1 process inside each container, a host-side `daedalus-coordinator` daemon that owns session lifecycles, and thin CLI/TUI/Web UIs that discover sessions through the daemon's HTTP-over-UDS API.

## Milestones

### Milestone 1: Autonomous Container Runtime (Done)

Single-command project launch with Docker isolation, tmux session management, and three UI surfaces (CLI, TUI, Web). Claude Code runs with `--dangerously-skip-permissions` inside a hardened container.

### Milestone 2: Programme Topology (Done)

Programme definitions with dependency graphs, MCP-based progress reporting, and agent observability.

### Milestone 3: Terminal Fidelity (Done)

tmux control mode (`-C`) for structured terminal I/O: native scrollback, resize handling, live-capture, history mode. Eliminates raw PTY quirks and enables machine-parseable agent events.

### Milestone 4: Layered Runner/Coordinator Architecture (Done)

Introduce daedalus-runner (in-container PID-1 process wrapping a runner via per-runner adapter), a central coordinator daemon with an API, and thin CLI/TUI/Web clients of that API. Replaces the current pattern where each UI talks to tmux directly.

### Milestone 5: Self-Sustaining Operations (Done)

- Shared Docker volumes (Claude versions, Maven `.m2`) to reduce disk usage
- Persistent per-project tools volume (`/opt/tools`) for runtime-installed tools
- Automatic trust prompt handling
- Mobile WebSocket stability

### Milestone 6: Roadmap Hierarchy, Made Visible (Done)

From any project, the milestone → sprint hierarchy is visible at a glance,
with sprints framed for how the tool actually works — verified batches that
cut a release, not calendar timeboxes.

- The active milestone and its sprints surface in the session sidebar
- Sprints are shown by ship-pipeline state — Building → Ready → Shipped (+ optional Proposed) — not by calendar time
- The verify/ship gate ("Ready": built but not yet released) is first-class; "active milestone, no sprints yet" is a valid, non-empty view

### Milestone 7: Project-Management Tools & File-Derived State (Done)

Give the in-container agent (Claude / Copilot) proper MCP tools to manage the
project's roadmap, and derive the rest of the project's state from its files —
replacing unreliable agent self-reporting with structured reads and writes.
daedalus **offers** these tools; it can't gate the agent, which runs as its own
autonomous CLI (daedalus launches it and provides MCP servers, it is not the
agent's harness). So this is capability, not enforcement.

- **Lifecycle MCP tools (write side)** — `project-mgmt-mcp` gains tools to **add / remove / move** milestones and sprints and **start / finish / pause** them, editing `ROADMAP.md` / `SPRINTS.md` structurally and keeping them internally consistent (the tool validates its own writes — e.g. one milestone In Progress, a current sprint linked to it). Replaces the free-form self-report write tools (`report_progress` / `set_vision` / `set_version`).
- **File-derived state (read side, #52)** — derive vision (`VISION.md`), version (`VERSION`), and progress (the current sprint's item statuses) host-side, so read state never depends on the agent reporting it.
- **A `Paused` lifecycle state** — for a milestone or sprint put on hold, distinct from Done / In Progress / Planned.

### Milestone 8: Onboarding & Adoption (Done)

Make Daedalus approachable for a new user and a new project — from install to first productive session.

- `daedalus docs scaffold` to bootstrap conformant project docs (#54)
- Post-install onboarding / first-run guidance — delivered as `daedalus init` (scaffold + getting-started guide) plus a post-install next-steps stanza (#45)
- Sharpen the value proposition in README + first-run / `--help` messaging (#46)

### Milestone 9: Release Bundling & Safe Upgrades (Done)

Make upgrading Daedalus effortless and reversible: one self-contained release artifact instead of a scatter of files, and the ability to run a new version alongside the current one before committing to it.

- Bundle release assets into a single checksum-verified per-platform archive rather than ~27 individual files (#8)
- Side-by-side versions — versioned install layout + `daedalus version list/use/rollback/prune` for A-B and rollback before committing (#9)

### Milestone 10: Homebrew Distribution (Planned)

`brew install daedalus` for macOS users — a Homebrew tap, a formula generator, and CI automation that publishes and updates the formula on each release, so install and upgrade both run through Homebrew. Builds on the single bundled release archive from M9 (#8), which a formula downloads and checksums. See `docs/homebrew-plan.md`.

- Homebrew tap + formula generator + release CI automation (#11)

### Milestone 11: The Guild Hall, Reforged (Done)

Turn the Web UI's Guild view into a living Secret-of-Mana-style party screen: every project is a distinct pixel-art hero whose animation reflects its real activity — working when the agent is busy, at ease when idle, resting when its container is asleep. A genuinely delightful, at-a-glance status board for a whole programme of projects. The activity signal already exists host-side (`/api/guild` derives busy/idle/sleeping from the in-container `.daedalus/activity.json` hook + container state); this milestone is the visual reforge on top of it.

- Distinct per-project avatar (deterministic hero archetype + palette from the project name), Secret-of-Mana pixel-art aesthetic and UI framing
- Activity-driven animation: busy = working/casting, idle = at ease, sleeping = resting — bound to the existing `/api/guild` activity state (and its `detail`)
- Polish: responsive/mobile layout, `prefers-reduced-motion`, empty/loading states

### Milestone 12: The Guild Master (embedded programme manager) (Done)

An always-present, un-removable project — default name **`guild-master`** (shown as "Guild Master") — that launches and behaves like any other Daedalus project, but whose agent has **read visibility across every registered project's documents**. It is the programme manager for the whole guild: a place to plan, reconcile, and report across projects, grounded in each project's own structured docs (ROADMAP / SPRINTS / VISION / BACKLOG) rather than in anyone's self-report.

**How this compares to the multi-agent orchestration people build online.** The "manager over workers" idea is well-trodden — LangGraph's *supervisor* graph, CrewAI's *hierarchical process* (a manager delegating to a crew), AutoGen's *group-chat manager*, the OpenAI *orchestrator-worker*, and research systems like AgentMesh/MetaGPT (a PM/architect/engineer chain). Those are **control** hierarchies: the manager dispatches tasks, awaits results, and hands off. Daedalus deliberately can't do that — it launches each agent as its own autonomous CLI and *offers* tools; it never gates an agent's turns (see M7). So the Guild Master is not a task-dispatcher. It is a **read-only programme overseer** — the "AI PM that automates cross-project status, planning and consistency" use case — a supervisor by *visibility*, not by command. It sees the whole board and can advise or draft programme-level plans; the individual project agents stay autonomous. This is the honest, achievable shape of "manager" in Daedalus's architecture, and it composes with the existing Guild view (the Guild Master is the guild's leader) and the `programmes` feature (multi-project topology).

- **Embedded, un-removable project (registry).** Auto-ensured on startup; `remove`/`prune`/`rename` refuse it (the "cannot remove built-in" precedent). Its own workspace is a Daedalus-owned dir scaffolded with docs (via `daedalus docs scaffold`) for programme-level planning. Appears in `list`, the TUI, the Web project list, and the Guild view as a distinguished hero.
- **Cross-project document access.** Every registered project's directory is mounted **read-only** into the Guild Master container (only there), and a dedicated `guild-mcp` server exposes tools to enumerate projects and read/parse any project's docs (`list_guild_projects`, `read_project_doc`, `guild_overview` — parsed milestones/sprints/progress per project). Read-only: it can *see* every project, never write another's files.
- **Scope discipline.** No control/dispatch of other agents (impossible by design); the Guild Master advises and plans. Cross-project mounts are resolved at launch (a project added later appears on the next launch) — documented, not hidden.

> **The controlling Guild Master is built as a host-side _control plane_.** After
> two rounds of evaluation (`daedalus-control-plane-report.md` and
> `guild-master-plan-critical-evaluation.md`, both pressure-tested against the
> literature), the arc below adopts a control-plane architecture: the **Guild
> Master has initiative, the control plane has authority** — it *proposes*
> actions; the host-side control plane adjudicates against policy and *executes*
> via the coordinator. Authoritative state (Tasks, Jobs, Artifacts, verification,
> approvals, events) lives host-side in a Daedalus-owned SQLite store — never in an
> agent workspace — and is **reconciled** against reality, not merely stored. The
> unit of orchestration is the **Job** (one attempt in an isolated Git worktree),
> not the session. Orchestration is **Git-native** (a managed project must be a Git
> repo). V1 is **human-CLI-first** — the deterministic reference path — with the
> Guild Master joining as a *gated* client only in V2. Full design (with the graded
> response to the critique) in `docs/guild-master-plan.md`; evidence in
> `docs/guild-master-control.md`. Sequenced **V1 → V2 → V3**.

### Milestone 13: Control Plane Foundation + the deterministic CLI path (V1) (Done)

Stand up the host-side control plane (`daedalus-control`) and its core data model — **Task** (what to accomplish) → **Job** (one attempt) → **Artifact** (a committed result + status) — with authoritative *desired* state in a Daedalus-owned SQLite store. Each Job runs in a **dedicated, isolated Git worktree** checked out clean at `base_sha` (isolation as artifact-provenance, so the captured commit holds only the Job's changes — never a developer's dirty edits); a Job ends at **process exit**, and only a `success` execution promotes its `output_snapshot` to a candidate Artifact (commit-exists ≠ succeeded). The **only client is a human CLI** — `daedalus task create|dispatch|status|cancel|verify` — the deterministic reference path that makes the plane useful at N=1 and isolates bugs before any agent drives it. **Git-native** (a managed project must be a Git repo).

- `daedalus-control` daemon + SQLite (durable desired-state) + Task/Job/Artifact model + `control.sock`
- Isolated Git worktree per Job; headless Job (process-exit boundary); `execution_result` vs `output_snapshot` (only success → candidate)
- **Reconcile-on-boot + periodic loop** with idempotent, deterministically-named side-effects (the dual-write fix — SQLite holds desired state, containers/worktrees are reconstructible), so state survives daemon/agent crashes
- Human `daedalus task …` CLI as the sole client; one active Job per project; **no Guild Master client yet**

### Milestone 14: Independent Verification (V1) (Done)

Make "done" structural, not conversational — the highest-leverage step. The worker may only move a Job `working → candidate` ("I think it's done"); **only the control plane** performs `candidate → verified`, by checking out the Artifact's commit into a **clean verifier container** and running the project's verify policy (build + tests + `daedalus docs lint` + acceptance). Honest scope: this yields an *independently reproducible verification result*, **not** a proof of correctness — frontier agents game tests in 30–100% of adversarial runs, so the acceptance oracle must sit **outside the agent's write scope**.

- `daedalus verify` contract + clean verifier container verifying the committed Artifact independently of the worker's environment; a null-agent floor check
- **Verifier image pinned by `sha256:` digest** (not a mutable tag) + an explicit network/creds/`/opt/tools` policy
- **Frozen `acceptance_policy@base_sha`** (hashed) **plus a test-integrity gate that rejects any Job whose diff touches the frozen test/acceptance files**; the ladder toward control-plane-supplied held-out tests
- The structural `candidate → verified | rejected → retry/replan` transition owned solely by the control plane

### Milestone 15: Governance, Integration & the Guild Master client (V2) (Done)

Turn the control plane into a **governed** orchestrator that an agent can safely drive. It enforces **budgets** (wall-clock/concurrency/max-attempts/review-cycles strongly enforceable; turn/token/cost policy-in-plane) and can **reject** requests (over-budget; stale base). **Integration is a race-safe transaction** (serialize → rebase onto the current tip → re-verify the *merged* result → compare-and-swap the target ref — the merge-queue fix for semantic conflicts), gated by a human `verified → approval_required → approved → integrated` state machine in the Web UI/TUI. **The Guild Master joins here** via `guild-control-mcp`, reusing the CLI capabilities but with **tiered, injection-safe authority**: it reads untrusted project docs, so consequential ops (cancel a Job, raise a budget, request integration) are **human-confirmed proposals**, never direct execution.

- Budget enforcement + request rejection; the integration transaction (rebase → re-verify merged → CAS); human approval state machine + Web/TUI; retry/replan; independent reviewer pass; control-plane-managed event log
- **Guild Master as a gated client** (`guild-control-mcp` over `control.sock`; never `coordinator.sock`; project docs = untrusted; tiered authority breaks the lethal trifecta)
- (Optional add-on) roadmap-transition governance for PM-opt-in projects, reusing the approval machinery

### Milestone 16: Parallel Programme Execution (V3) (Done)

Scale from one Job at a time to a real programme scheduler. The **worktrees already exist from M13**, so this *adds only concurrency and scheduling*: multiple concurrent Jobs, a scheduler with concurrency limits, and **dependency scheduling** across a **cross-project task graph** (composing with the existing `programmes` feature). This is where Daedalus becomes a genuine multi-agent programme-execution platform.

- Concurrent Jobs (each already isolated in its own worktree); a job scheduler with concurrency limits
- Cross-project task graph + dependency scheduling (blocked/ready transitions), integrated with `programmes`

### Milestone 17: Typed Steering (V3, demoted) (Done)

Represent steering as a typed, audited control-plane operation — `steer_job(job, instruction)`, recorded as a `SteeringEvent` with issuer, timestamp, and delivery state, delivered by the runner/hook layer at the next supported boundary — rather than an ad-hoc terminal injection. Round out the coordination surface (task-board views, provenance, cancellation) so the whole orchestration model is uniform and auditable.

Built in Sprint 63 — and the demotion was right. The shipped `CoordinatorRunner` has **no steering boundary**: `SteeringDeliverer` has no implementation anywhere, and `claude --print -p` is a one-shot invocation that takes its prompt from the flag and exits. Every instruction against it is therefore recorded `undeliverable`, and **cancel + redispatch remains the working remedy for short Jobs**. What M17 genuinely bought: an audited record of each instruction and its fate, a refusal an operator can read rather than a silent no-op, a seam ready for a runner that does have a boundary — and, largest of the four, **the verdict itself**: a demotion made in advance and then tested, which is worth more than the feature would have been. Recorded honestly rather than justified retroactively — see "Honest assessment" in `docs/control-plane.md`.

- Typed `steer_job` with provenance / delivery-state / cancellation, delivered at a supported boundary
- Coordination polish: cross-project task-board views over control-plane state; uniform provenance across tasks, jobs, steering, and approvals

### Milestone 18: Control-Plane Hardening (Done)

Close the correctness gaps the post-arc external review of `development` @ `e2139df` found in the shipped M13–M17 control plane (`daedalus-development-branch-review.md`), and make the prose match the code where it drifted. Small and contained by design: three defects with cheap, local fixes, plus the wall-clock claim that overstates what the code does. The review's two large findings — real execution termination, and a durable scheduler in place of retry-driven admission — are deliberately NOT in scope; they are milestone-sized and stay in the backlog until they are chosen.

- Dependency enforcement matches its documented claim — a late-declared edge must not be silently inert
- Steering delivery is bounded against an uncooperative adapter, and supersede-and-replace is atomic
- The wall-clock budget is described as what it is: bookkeeping plus context cancellation, not process death

### Milestone 19: Verification Independence (Done)

Grading an artifact must be separable from producing it. Today a verdict is welded to the Task's lifecycle: `legalTransitions[StateRejected]` offers only `queued`/`planned`/`cancelled`/`expired`, and `VerifyTask` demands `candidate` — so the only way to re-grade an artifact is `retry`, which dispatches a **new Job** and throws the existing work away. When a verdict is wrong for a reason that has nothing to do with the artifact — a broken harness, or a broken oracle — the operator's only remedy is to re-run work that was never in question.

Verification is a pure function of (artifact, policy, environment). The artifact is immutable and content-addressed, and `doReject` already leaves it durable: it removes the worktree directory but never the branch, so `head_sha` stays reachable. `VerifySpec` is fully reconstructible from persisted rows. Everything needed to re-grade is already on disk; only the door is missing.

The milestone is small and deliberately bounded, because the interesting part is not the mechanism but the **trust boundary**. "Let me fix the verifier and re-run" is structurally oracle laundering — precisely what `acceptance_hash` exists to prevent. So re-verification must split on *why* the verdict was wrong: a harness fault (nothing was examined; same policy; a free replay) is categorically different from an amended oracle (a real re-grading under a policy the artifact did not face; a recorded, human-only governance act that must remain visible on the Task forever). A rejection that was a statement about the artifact itself — the integrity gate, the null-agent floor — must stay unappealable.

Prior art surveyed: SWE-bench grades a saved `model_patch` from a prediction file and re-grades via a separate command, never reading the trajectory; Dagster's `FROM_FAILURE` loads a prior run's outputs for downstream steps; Argo's `argo retry --restart-successful` re-runs chosen nodes of the same workflow object; LangGraph names *replay* and *fork* as distinct first-class operations. The common shape is a durable addressable artifact plus a separately invocable grading step. We have the first and not the second.

Measured motivation (2026-08-18): Task T-8 produced a good artifact, was rejected twice by a policy defect (`daedalus docs lint --ci` failing on an advisory warning about the roadmap), and the only offered remedies were to re-run the Job or discard it — having spent 2 of 3 attempts and 2 of 3 review cycles on verdicts that examined the repository rather than the change.

### Milestone 20: Programmes in the Plane & a Reviewer at the Gate (Done)

The control plane's unit of governance is the repository. `Task.Project` is a registry name, the integration target is keyed by canonical repo path, and every authoritative row in `control.db` is organised around a checkout. A programme — the thing that by definition is not a repo — exists today only as documents, and the system's whole purpose is to merge the common interest between projects into programmes and pursue them.

Measured, 2026-08-20: **two unrelated things are called "programme".** `core.Programme` is a name, a description, a list of projects and project→project dependency edges, stored as files under `<data-dir>/programmes` and managed by `daedalus programmes` and the web CRUD. The control plane's `ProgrammeBoard` is not about those at all — it is a cross-project board of *Tasks* grouped by whose move it is, and `internal/control` contains **zero** references to the programme package. Two dependency graphs with different node types (Task→Task in the plane, Project→Project in the programme) and nothing joining them.

That generalises, and the generalisation is the milestone. There are two hierarchies in this system and they never touch: `VISION → ROADMAP (milestones) → SPRINTS`, which is documents, per project; and `Task → Job → Artifact`, which is authoritative state. A Task carries a free-text `Objective` and nothing else — no link to a milestone, a sprint, a programme, or a vision. **So the most important relationship in the system, "why is this work worth doing", is held only in the Guild Master's context window.** For a design whose entire ethos is that important relationships must be structural rather than promised, this is the one place it takes the promise. Ten milestones from now the record will say precisely what happened and be silent on why any of it mattered, which is the wrong way round for a system meant to compound over a life rather than a quarter.

It also sharpens what the Guild Master is *for*. If a programme is common interest **discovered** rather than declared — three projects each growing their own auth, two whose roadmaps have quietly converged, one whose VISION and its last ten sprints have drifted apart — then cross-project read-only sight is not a convenience, it is the instrument. Noticing is curatorial, not managerial, and it is the right job for an agent that proposes and cannot act.

Part one — intent, in the plane:

- A first-class `Programme` in `control.db`, with the file-backed `core.Programme` collapsed into it rather than living beside it — one notion, one store, one graph
- Tasks point at a programme, and the existing Task→Task dependency graph rolls up to it, so "what is this programme waiting on" is answerable from the plane rather than assembled by hand
- A Task carries its **rationale** — what it is in service of — as a recorded field, not an optional approval note
- The Guild Master can *propose* a programme from what it sees across projects; forming one stays a human act, at the existing proposal tier

Part two — judgement, at the gate. An exit code cannot answer "did this deliver what it promised", and it certainly cannot answer "was this worth doing". Measured over the M14 oracle's whole history: of seven verdicts, **one** was a statement about the work being graded; the others were statements about the harness, the image, the check's own formatting, or the repository the Task was handed. The reviewer rung was designed for exactly this question — `ReviewSpec` already carries `Objective` — and ships only as `StubReviewRunner`.

Build it as a **separate agent**: not the worker, reading the diff against the objective and the rationale, and reporting a judgement with its reasoning to the human. That is verification by a second party rather than by a command, and it is the same separation the rest of the design rests on — the party that produced the work is not the party that judges it.

**This is what buys autonomy.** Today a human stands at every gate because the machine gate can only say "a command exited non-zero", which is never enough to decide on. A reviewer that reports in the human's own terms moves the human from *in the loop at every step* to *in the loop at the end*: work can run, be reviewed, and arrive as a report worth reading. The machine gate becomes advisory — which is what it honestly is until the verifier can run a project's real tests (backlog #74).

Part two deliverables:

- A real `ReviewRunner`: a separate agent, given the artifact diff, the objective and the rationale, returning a judgement plus its reasoning
- The review is recorded on the artifact and readable in the Ledger's record — a judgement, attributed, not a boolean
- The machine verify gate becomes advisory rather than authoritative, and says so in the docs; `verified` stops meaning more than "the plane applied what checks it could"
- Findings the reviewer raises are reported, never auto-acted on: an agent that could reject on its own reading is an oracle nobody bounded

One design constraint, and it is not a detail: **the rationale must be the human's words.** A system that guides you is also a system you can end up serving, and the failure mode at this layer is not a poisoned document landing a commit — it is the roadmap slowly becoming the thing that decides what you care about, because it is legible and your actual reasons are not. Making the human's reasoning a first-class recorded artefact is what makes drift visible instead of gradual.

Deliberately out of scope: making the machine verify gate authoritative again (blocked on #74 — the verifier cannot run a project's real build or tests with the network off and no dependency cache); real execution termination (#69); a durable scheduler (#70). If this proves too large for one milestone the split line is part one, then part two — part two reviews against the rationale part one records, so the order is fixed.

### Milestone 21: The Programme, Read by the Person Deciding (Done)

M20 put intent in the plane. Nothing showed it to the human.

Measured, 2026-08-21: `internal/web/static/control.js` contained **no reference to `programme` and none to `rationale`**. The REST routes existed and nothing consumed them, and the approvals payload the page polls (`approvalTask`) carried an id, a project, an objective, a base SHA and a state. Meanwhile `AgentReviewer` is handed the diff, the objective, the **rationale** and the **programme** (`internal/control/review.go`). So the party that only reports was shown more of the intent than the party with the authority to act. That is backwards, and it makes the rationale a field the system collects and never spends.

The approval literature says the same thing from the other side: approvals fail when the reviewer is asked to approve blind, and the evidence pack is the difference between a fifteen-second decision and a fifteen-minute investigation. Here the evidence already exists, recorded, one struct away from the person deciding.

There is a second reason this is a milestone rather than a chore. M20's own verification playbook claimed *"you can see a Task's programme in its entry"* — in a document whose purpose is to catch prose claiming more than the code. Building the surface and correcting the claim belong together.

Deliverables:

- A **programme view in the Ledger**: what it is for, the projects, the work serving it by state, and the edges that leave it — against `/api/control/programmes*`, which already existed and had no consumer
- **Programme and rationale on the Task entry and in the approval queue**, with the rationale's author shown, so an agent-drafted reason does not read as the operator's
- The **same intent in the TUI** approvals queue, under the row the cursor is on
- The **plane-unreachable path designed rather than discovered**: a programme surface that renders blank when the daemon is not running would be worse than one that says so
- Three small things that were too small to be milestones and too real to leave: the Guild Master's missing **amend and dissolve** tools (#85), the **`programme_board` → `task_board`** rename (#86), and the false claim in `docs/m20-verification.md` (#87)

Deliberately out of scope: programme CRUD in the browser. Reading is what was missing. Forming, amending and dissolving stay deliberate acts at a CLI or a confirmed proposal, and a page that could dissolve a programme between two clicks would make the most consequential gesture the easiest one to reach.

### Milestone 22: Two Graphs, and the Distance Between Them (Done)

A programme has project→project edges that order a plan. The plane has Task→Task edges that gate landings. They have never been compared.

**The two graphs stay.** The instinct is to merge them, and it is wrong. Programme management has run on exactly this split for as long as the discipline has existed: MSP's benefits dependency map plans, and the delivery plan gates. Merging them here would be worse than untidy — an agent that can draft a plan would gain the power to gate work, which is the authority the proposal tier exists to withhold. Linear's own argument for a two-level hierarchy is the same one in a different vocabulary: a third edge kind is how a model turns into sprawl.

The defect was never that `Deps` gate nothing. It is that **a programme could declare `web` follows `api` while no Task edge made any landing wait, and nothing in the system would ever mention it.** `add-dep` prints the caveat once, at write time, to whoever already knew. So the declared order was a claim that could not be wrong — which is another way of saying it could not be useful.

Deliverables:

- A **divergence report** in `programmes status`, in the API and in the Ledger: declared edges nothing enforces, and enforced cross-project edges nobody declared
- Each unenforced edge says **why** — work on both sides is a missing declaration; an empty side is work that does not exist yet, and those need different answers
- **`programmes status --suggest-deps`** prints the exact `task depends` commands. It prints them; it never runs one. A dependency edge decides what must happen before a Task is graded, so a tool that added them quietly would be writing the enforcing graph from somebody's plan
- **Per-programme running and queued counts**, so "which shared intent is the machine actually spending itself on" is answerable

Deliberately out of scope, with a precondition rather than a preference: **programme-aware admission** — fair-share or priority across programmes — waits on **#70, a durable scheduler**. Capacity today lives in an in-memory `waiting` map that a restart erases, and fairness policy built over something that forgets is worse than none, because it looks like a guarantee. The numbers this milestone adds are reporting, and every surface that shows them says so.

### Milestone 23: The Chat Interface (Telegram) (In Progress)

A third interface next to the web Ledger and the TUI: the operator's phone, organized as one Telegram forum topic per project. Notifications within seconds of a human-decision moment, read-only queries, and two-tap approvals — requirements and plan approved 2026-11-27 after seventeen review rounds across two PRs on the forge (daedalus-test #7 and #8).

Governing documents: `docs/chat-interface-requirements.md` (R1 notifications, R2 queries, R3 actions, R4 identity/authority, R5 per-project organization) and `docs/chat-interface-plan.md` (Phases 1–4 Telegram, Phase 5 optional Slack; decisions D1–D5). The plan defines what "done" means per phase; sprints here carry the scheduled items.

The daemon-side surface is exactly one new operation: the D4 global events read on `TaskAPI` — human-only, seq-ordered, each row carrying its resolved owning task and project — fanning out mechanically across seven layers. Everything else is the new `internal/chat` process: cursor-tailing notifier, command router, allowlist-before-routing, truthful read-back completion, zero new dependencies through Phase 4.

## Phasing

```
M1..M16 (Done, except M10) ─► M17 Typed Steering (the arc's last milestone)
                            ─► M18 Control-Plane Hardening (Done — the arc's review, acted on)
                            ─► (no milestone in progress; next focus undecided)

The "controlling Guild Master" control-plane arc
(design: docs/guild-master-plan.md; evidence: docs/guild-master-control.md):
  V1  M13 Control-Plane Foundation + CLI path (worktrees · reconcile) ─► M14 Independent Verification
  V2  M15 Governance · Integration txn · Guild Master (gated) client
  V3  M16 Parallel Execution (dependency graph) ─► M17 Typed Steering (demoted; built, delivers nothing on the shipped runner)
Then M18 Control-Plane Hardening (Done) — the correctable findings of the post-arc
external review; NOT the two milestone-sized ones (real termination #69, a durable
scheduler #70), which stay in the backlog until they are chosen.
Above the arc (programmes, and the people reading them):
  M20 Programmes in the Plane & a Reviewer at the Gate (Done)
   ─► M21 The Programme, Read by the Person Deciding (Done — the surface M20 did not build)
   ─► M22 Two Graphs, and the Distance Between Them (Done — the declared order,
          graded against the graph that gates). Programme-aware ADMISSION is not
          here and waits on #70.
Still Planned: M10 Homebrew Distribution.
```

## Current Focus

**No milestone is in progress. Milestones 21 and 22 closed on 2026-08-21 with Sprints 68–71**, and they finish what M20 started: M20 made intent structural, M21 put it in front of the person deciding, and M22 made the declared order something the system checks rather than stores.

**What M21 fixed is worth stating as a defect rather than a feature.** The reviewer agent was handed the objective, the rationale and the programme; the approvals payload handed the human an objective and a base SHA, and the Ledger's JavaScript mentioned neither word. The machine saw more of the "why" than the person with the authority to act on it. The Ledger now has a programme view, the Task entry and both approval queues carry the programme and the rationale with its author, and a task being decided with neither says so in as many words instead of leaving a blank. Three smaller things closed with it: the Guild Master can now amend and dissolve a programme as well as form one (#85), the board tool is `task_board` rather than `programme_board` (#86), and M20's verification playbook no longer claims a surface that did not exist (#87).

**M22 kept both graphs and measured the gap between them.** A programme's project→project edges plan; `task_dependencies` gates. That split is the standard shape and merging it would hand an agent that can draft a plan the power to gate work. What was missing is that nothing ever compared the two, so a declared order was a claim nobody checked. `programmes status` now reports declared edges nothing enforces, enforced cross-project edges nobody declared, and why each unenforced edge is unenforced; `--suggest-deps` prints the commands that would enforce one and runs none of them. Per-programme running and queued counts answer which shared intent is spending the machine. **Programme-aware admission is deliberately absent and waits on #70** — the queue it would have to be fair over does not survive a restart.

**The previous focus statement, kept because it is still true.** Milestone 20 closed with Sprints 66 and 67 — the first milestone that sat *above* the control-plane arc rather than inside it. M13–M19 made the plane trustworthy about one attempt at one repository; M20 asked the two questions no exit code answers.

**Intent is structural now.** A **Programme** is a row in `control.db` rather than a JSON file the plane had never read, a Task points at one by ID, and a Task records its **rationale** with the caller class that authored it — so an agent-drafted reason reads as the agent's rather than silently as the operator's. The two hierarchies that never touched now do: `programmes status` rolls the *existing* Task→Task graph up to the programme and reports the part no per-project view can show, the edges that leave it. The file-backed store was collapsed in rather than left beside the new one; no double-write survived the sprint.

**And there is a second party at the gate.** `AgentReviewer` runs a separate agent over a clean checkout — its own container, its own home, unable to read the Job's transcript — handed the diff, the objective, the rationale and the programme, and it returns a judgement with findings that each say where to look and why it matters. **It reports and does not act**, which is the design rather than a hedge: a verifier runs a frozen human-authored command, but a reviewer is a model reading a diff it did not write, so a verdict that moved plane state would be an oracle nobody bounded and an authoritative PASS would be the lethal trifecta with the parts relabelled. `--ignore-result` now leads somewhere too — a waived Job can actually land, on a recorded waiver rather than on where it happens to be standing.

**One M20 bullet was found undelivered after the close, and is now delivered.** The milestone's part-one list promised that *the Guild Master can propose a programme from what it sees across projects*. It could not: the operations were tiered (`form_programme` = proposal) while `guild-control-mcp` exposed no programme tool and `executeProposal` had no case for them, so a confirmed proposal failed closed. **Tiering reserves authority over something that has to exist** — the recurring defect this repository keeps catching in itself, written this time into a milestone's own description and into its verification playbook. Fixed as **#82** the same day, with the whole path asserted over the real sockets (`verify-guild-control.sh static`, 20/20): the agent lists programmes, forming one comes back as a proposal, no programme appears, a human confirms, and it exists with its description intact.

**The milestone's most useful output may be a sentence rather than a feature.** The docs now say what `verified` is worth, with the tally: of the machine oracle's seven verdicts to date, **one** was a statement about the work being graded. That is not a run of bugs — with the network off and no dependency cache the verifier cannot run a real build or test suite (**#74**), so it falls back to grading documents. Until #74 is closed the gate is advice with a state machine attached, and both `docs/control-plane.md` and `docs/using-daedalus-control.md` say so in those words. **#74 is therefore the precondition for ever making the machine gate authoritative again**, and the standing candidate that most changes what this system can claim.

**What the review left standing**What the review left standing is the next real question, and it is deliberately unchosen.** Its two milestone-sized findings went to the backlog rather than being smuggled into a hardening sprint: **#69 real execution termination** (a persisted execution handle with an idempotent `Stop`/`Kill`, capacity released only on *confirmed* death — the prerequisite for the wall-clock budget ever being a kill) and **#70 a durable scheduler** (persisted queue entries plus a dispatch loop, replacing retry-driven admission and an in-memory `waiting` map that a restart erases). Together they are the review's verdict in one line: *the control plane is more trustworthy than the execution substrate it controls.* **#71** carries the hostile black-box test list. Also Planned: M10 (Homebrew), the one milestone that cannot be verified in this environment.

**The M13–M17 control-plane arc is complete.** **M17 shipped in v0.52.0** (Sprint 63): typed `steer_job` recorded as a `SteeringEvent` with issuer, timestamp and an explicit delivery state, delivered only at a boundary the runner actually supports and recorded **`undeliverable`** when it cannot be — because a steering op that reports success without delivering is worse than one that refuses. Steering changes *what the worker is told*, never *what counts as done*: a steered Job still reaches `candidate` and is still independently verified against the frozen oracle, an invariant that held under injected oracle-corrupting mutations. Plus the **programme board**, a cross-project view over control-plane state reusing the approvals surface, the dependency graph and the agent-facing opaque queue ids. **M17 also validated its own demotion**: the runner Daedalus ships has no steering boundary, so every steer is `undeliverable` today, and the milestone's honest verdict — that it should have stayed in the backlog until a runner with a boundary existed — is recorded in the docs rather than justified retroactively. That verdict, tested with working code, is the milestone's largest deliverable. Also Planned: M10 (Homebrew), the one milestone that cannot be verified in this environment. The arc's guarantees and its standing limits are collected in `docs/control-plane.md`.

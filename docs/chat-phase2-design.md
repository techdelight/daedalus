# Chat interface — Phase 2 design

**Status:** M1 shipped (PR #2: three design rounds, two implementation
rounds); M2 shipped (PR #3: six design rounds, three implementation
rounds); M3 designed, awaiting design review (PR #4).
**Date:** 2026-11-28
**Governing documents:**
[`chat-interface-requirements.md`](chat-interface-requirements.md) (approved),
[`chat-interface-plan.md`](chat-interface-plan.md) §5 (Phase 2, decisions
D2/D3/D5 closed), [`chat-events-inventory.md`](chat-events-inventory.md)
(the notify rule Phase 1 shipped).
**Delivery shape:** Sprint 73, three stacked PRs — each opens with its design
section in this document, gets a design review, then carries its
implementation, then an implementation review; the next milestone's PR is
based on the approved one.

## 1. The shape of Phase 2

Phase 1 ended at a dry-run tailer printing classified rows. Phase 2 puts a
messenger behind it and changes nothing in front of it:

```
store ─ D4 read ─▶ Tailer (cursor) ─▶ Notify (classifier) ─▶ render (R1.3/R4.6)
                                                                  │
                        Telegram ◀─ adapter (M1) ◀─ route (R5.1, registry M2)
```

Three milestones, bounded by what each can be tested against:

- **M1 — the adapter** (`internal/chat/telegram`): the Telegram Bot API wire,
  and nothing of daedalus. No config, no registry, no rendering, no routing.
  Testable entirely against a fake HTTP server, which is what makes it the
  right first PR: everything above it mocks one small interface.
- **M2 — config + the topic registry**: D5 made real. The three
  `config.json` keys, and the project→topic registry with its full lifecycle
  — born empty beside the cursor, create-on-first-send, stale-id recreate,
  the four notices of §3.3. A state machine over two files and two adapter
  calls.
- **M3 — the live notifier**: renderer, router, digest, the `daedalus chat`
  live mode, and the allowlist silence. Wires M1 and M2 to the Phase 1
  tailer; carries the scriptable half of the Phase 2 exit drill and the
  tickable operator checklist for the phone-side steps (§4).

Invariants carried from the plan, restated because every milestone touches
them: zero new dependencies (invariant 5); the bot holds `CallerHuman` via
the human socket and nothing else (R4.2); messages are built from named
fields (R4.6); cursor semantics are untouched — Phase 2 replaces the tailer's
`Out`, not its loop.

## 2. M1 — the Telegram adapter

### 2.1 What it is

One package, `internal/chat/telegram`, holding a typed client over the
Telegram Bot API with exactly the calls Phase 2 CONSUMES — three of the
plan's five-call vocabulary; the other two are deferred to the phase that
consumes them (see 2.3):

```go
type Client struct {
    // BaseURL defaults to https://api.telegram.org and is injectable so the
    // whole package tests against an httptest server. Token is the BotFather
    // credential (R4.3: never logged — see 2.2). HTTP is *http.Client whose
    // Timeout stays ZERO — see the deadlines decision in 2.2; setting it is
    // the obvious implementation and the broken one.
}

func (c *Client) GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]Update, error)
func (c *Client) SendMessage(ctx context.Context, chatID, threadID int64, text string) (Message, error)
func (c *Client) CreateForumTopic(ctx context.Context, chatID int64, name string) (threadID int64, err error)
```

Types (`Update`, `Message`, `Chat`, `User`) carry only the fields the later
milestones read — update id, chat id, thread id, sender id, text. Telegram's
envelope (`ok`, `result`, `error_code`, `description`,
`parameters.retry_after`) is decoded in one place.

### 2.2 Decisions

- **Raw `net/http` + `encoding/json`** (invariant 5). `go.mod` does not
  change in any Phase 2 milestone.
- **`threadID == 0` means General.** `SendMessage` omits
  `message_thread_id` when zero — Telegram's own spelling for the General
  topic, and the same convention D5 already leans on ("a send that omits
  `message_thread_id` lands there"). No separate General-send call.
- **Error taxonomy.** A non-`ok` response decodes to
  `*APIError{Code, Description, RetryAfter}`. Two conditions get first-class
  treatment because callers branch on them:
  - `ErrThreadNotFound`: the D5 recreate trigger. Telegram reports a send
    into a deleted topic as a 400 whose description names the missing
    thread; the detection is a lowercase SUBSTRING match on Telegram's
    phrase (a whole-string match would break on the "Bad Request: " prefix)
    — brittle by nature, so it lives in ONE function (`isThreadNotFound`)
    with its own test and a comment naming the brittleness: when Telegram
    rewords, one match breaks, visibly.
  - **A 429 is reported upward, typed** — `*APIError` with `RetryAfter`
    set — and the CALLER waits, consistent with 2.3's no-retry rule: the
    caller holds the cursor/backoff state that makes waiting safe, and a
    `time.Sleep` inside a one-call-one-request package would be a hidden
    retry. "Not a failure" is a statement about ESCALATION, not control
    flow: a 429 is Telegram's routine rate signal, so the caller waits
    `RetryAfter` and says nothing, where other `*APIError`s are reported to
    the operator. (The first draft said "never an error to report upward,"
    which contradicted 2.3 — both readings produce code, and that one puts
    the sleep in the wrong package.)
- **Long-poll semantics.** `GetUpdates` passes Telegram's `timeout` (the
  long-poll hold, default 50s) and `offset` — the last seen update id plus
  one, the same at-least-once cursor shape as the event tailer, kept by the
  caller (M3), not the adapter. Transport errors surface to the caller;
  the backoff POLICY (exponential from 1s, cap 30s, full jitter, reset on
  success) ships in this package as a small `Backoff` type because M3's poll
  loop and any future retry both need it, but applying it is the caller's
  loop — the adapter stays one-call-one-request.
- **Deadlines come from the per-call `ctx`; `Client.HTTP.Timeout` stays
  zero.** `http.Client.Timeout` is per-client and covers the whole exchange,
  so any value sane for `SendMessage` (anything under 50s) kills every long
  poll with a misleading `context deadline exceeded` against a server that
  is behaving exactly as documented. Instead: `GetUpdates` derives a
  deadline of the Telegram hold PLUS a travel margin (hold is the server's
  wait; the response still has to cross the network), and the other calls
  take short deadlines from their caller. The constructor pins the zero
  Timeout with a test, because `&http.Client{Timeout: 30 * time.Second}` is
  the implementation everyone writes first. And because removing the
  client-wide timeout trades one footgun for its opposite — a caller that
  forgets a deadline gets an unbounded hang, and the failure that produces
  no error is the one that hangs (a black-holed connection, silence in the
  notifier loop, invariant 1 broken by omission) — every call applies a
  **default deadline when the incoming `ctx` carries none**:
  `context.WithTimeout` only if `ctx.Deadline()` is absent, per call, so
  `GetUpdates`'s floor is the hold plus margin and the other two get a
  short one. A FLOOR, not a policy: a caller's own deadline always wins,
  because the floor is applied ONLY when `ctx.Deadline()` is absent —
  unconditional application would shorten a longer caller deadline. Every
  call ends — pinned by test 9. The non-polling default is a `Client`
  field (`CallTimeout`; zero means the shipped default), so test 9 can set
  it to milliseconds while the shipped value is sized for a phone-facing
  network rather than for the suite — 15s shipped; the long-poll floor
  needs no field because it derives from the `timeout` argument plus the
  margin.
- **The token never reaches a log.** Telegram puts the credential in the
  URL PATH (`/bot<token>/<method>`), so any error that stringifies a URL
  leaks it. Every error this package returns carries the METHOD NAME only;
  the one place a URL could escape (`url.Error` from the transport) is
  rewrapped with the path redacted. This is R4.3's posture enforced at the
  only layer that ever sees the URL, and it gets its own test.
- **Plain text only.** No `parse_mode`, no entities. What a message says is
  the renderer's business (M3), and markup escaping is a bug class Phase 2
  does not need.

### 2.3 What M1 deliberately does not do

No reading of `config.json` (M2 owns the keys), no topic bookkeeping (M2),
no message content decisions (M3), no update HANDLING — Phase 2 is outbound
only; M3 drains updates solely to log non-allowlisted senders, and even that
is not the adapter's job. The adapter also does not retry: it reports, the
caller decides, because the caller is the one holding the cursor/backoff
state that makes a retry safe.

**`EditMessageText` and `AnswerCallbackQuery` are deferred to Phase 4**,
although the plan's §5 Work names them in its five-call list. Neither has a
Phase 2 consumer, and the second answers a callback that can only exist if
something sent an inline keyboard — which `SendMessage` here cannot do (no
`reply_markup`). Shipping the answering half of a mechanism whose asking
half does not exist would freeze `SendMessage`'s signature before its real
constraint arrives; instead both calls land in Phase 4 together with
`reply_markup`, carved from their actual consumer — the same reasoning the
plan applies to the Slack adapter boundary. The plan's five-call list reads
as the phase family's VOCABULARY, not M1's build order.

### 2.4 Testing (TDD, red first)

A fake Telegram server (`httptest.Server`) speaking the real envelope,
driven by tests written before the client exists:

1. Each call hits `/bot<token>/<method>` with the documented parameters —
   including that `SendMessage` omits `message_thread_id` when zero and
   carries it otherwise.
2. A non-`ok` envelope becomes `*APIError` with code and description.
3. The thread-not-found description → `ErrThreadNotFound` (and a near-miss
   description does not).
4. 429 with `parameters.retry_after` surfaces `RetryAfter` on the typed
   error — reported, not slept on; no test may observe the adapter waiting.
5. `GetUpdates` long-poll: `offset` and `timeout` travel; a hung server plus
   a cancelled context returns promptly with the context's error.
6. Token redaction: a transport-level failure's error string does not
   contain the token (the test greps the error text).
7. `Backoff`: grows exponentially, never exceeds the cap, jitters within
   bounds, resets on success — table-driven with a seeded source.
8. The zero-value and constructed client carry `HTTP.Timeout == 0`, with
   the long-poll dependency named in the failure message.
9. Every call ends: a non-polling call against a server that never
   responds, given `context.Background()`, returns with a deadline error
   rather than hanging — the default-floor side of the decision test 8
   pins from the other direction.

### 2.5 Checkpoint for this milestone

`go test ./internal/chat/telegram/` green with the suite above; `go.mod`
diff empty; no import of `internal/chat/telegram` from anywhere yet (the
wiring is M3's, and importing early would smuggle design decisions past M2's
review).

## 3. M2 — config + the topic registry

### 3.1 What it is

D5 made real, in two pieces inside `internal/chat` (package `chat`, beside
the tailer — this is daedalus semantics over the adapter, not transport):

- **The three `config.json` keys**, read in the `auth-token` posture
  (entered once, never committed, never logged — R4.3): `chat-bot-token`
  (the BotFather credential), `chat-allowlist` (Telegram user ids,
  requirement R4.1), `chat-forum-group` (the supergroup's chat id, D5). A
  missing key at `daedalus chat` startup is one actionable error naming all
  three keys and where they go — not three successive failures.
- **`Topics`** — the registry state machine. One type owning the registry
  file (`<data-dir>/chat/registry.json`, beside the cursor; format
  `{"bornInLoss": bool, "topics": {"<project>": <threadID>}}`), the forum
  group id, and a two-method `Sender` interface (`SendMessage`,
  `CreateForumTopic` — M1's client satisfies it; tests hand in a script, no
  HTTP):

```go
// Start detects the four file-states (registry × cursor present/absent),
// sends the announcements the state calls for, and then gives EVERY absent
// file its birth: the empty registry when the registry is absent, and a
// cursor at the latest seq (via the LatestSeq seam; same D4 value, same
// galloping search the tailer uses) WHENEVER the cursor is absent — the
// cursor-loss row as well as the fresh-install row, so "one source of
// truth for the initial value" is true for all four rows, not three. The
// component that CLASSIFIES the pair is the component that CREATES the
// pair, so the classification cannot race whoever else might have written
// one of the files first, and live mode's tailer ALWAYS finds a cursor.
// Announce-before-birth is deliberate — see §3.2. Never replays anything.
func (t *Topics) Start(ctx context.Context) error

// Send renders nothing and routes nothing — it delivers text into the
// project's topic, creating or recreating the topic as D5 requires, with
// the right notice in the right case. threadID bookkeeping never escapes.
func (t *Topics) Send(ctx context.Context, project, text string) error

// SendGeneral delivers to the General topic (threadID 0 — the adapter's
// omit-when-zero spelling). Queue/programme rows, announcements, digest.
func (t *Topics) SendGeneral(ctx context.Context, text string) error
```

`Send` is the single seam M3 renders into: resolve-or-create, the
recreate-once on `ErrThreadNotFound`, and every notice live BELOW it, so
the notifier cannot forget one.

`Topics` carries four seams, all interfaces or funcs so its tests run on
scripted fakes and temp files: the two-method `Sender`, the registry/cursor
paths, `LatestSeq func(ctx) (int64, error)` — in live mode a closure over
the control client reusing the tailer's exported galloping search, so there
is exactly one implementation of "what does a fresh cursor say" — and
`persistRegistry func([]byte) error` (nil means the real atomic write),
which exists for exactly one reason: it is the only reliable way to test
the birth ORDERING (test 5e). Every filesystem trick fails — an unwritable
parent breaks the cursor write too, and a directory at the registry path is
UNREADABLE, so the rename-aside rule clears it before the write it was
meant to obstruct. A decision justified by which misclassification a
partial failure produces needs a test that can produce the partial failure.

Beside the seams, `Topics` carries the tailer's `Info io.Writer`, for one
fact: each failed registry persist writes one line naming the error (§3.4
step 5 says why that line is the diagnosis).

**Concurrency contract: single-goroutine, like the tailer's loop it serves.**
`Topics` holds an in-memory map and rewrites a file on create; it is NOT
safe for concurrent use, and says so where M1's `Client` says the opposite.
This sentence exists for M3's digest path, which is exactly where a second
goroutine would otherwise arrive.

### 3.2 The state machine (D5, verbatim, as decisions)

`Start` reads both files and classifies, exactly the four states the plan
documents:

An UNREADABLE registry is renamed aside first — to the first free name in
`registry.json.corrupt`, `.corrupt.1`, `.corrupt.2`, … (a counter, not a
clock: `Topics` has no clock seam and a filename is no reason to add one) —
and then classifies as ABSENT. The counter is what makes "evidence, never
deleted" TRUE on the second corruption: a fixed name would overwrite the
first artefact exactly when an operator most wants both, and the first is
the more valuable one — written by whatever went wrong originally, where
the second may be downstream of it. Unreadable means UNREADABLE: a failed
read (permission denied, a directory at the path — a root-owned file after
a container rebuild reaches it) takes the same rename-aside path as a
failed parse, because refusing on either is the outage this rule exists to
forbid; the only refusal left is a failed RENAME, at which point nothing
can proceed and the error is the honest answer. What the absence
MEANS depends on the cursor, which is why the rename cannot skip the table:

| registry | cursor | meaning | action |
|---|---|---|---|
| present | present | normal | nothing |
| absent (or renamed-aside unreadable) | present | **registry loss** (detectable: the cursor proves a prior run) | enter loss-mode: `bornInLoss: true` in the reborn registry; every topic created against it opens with the orphaned-history notice |
| present | absent | **cursor loss** (detectable: the registry proves a prior run) | send the cursor-lost announcement to General, once; `Start` then births the cursor at the latest seq |
| absent (or renamed-aside unreadable) | absent | fresh install or wiped state — indistinguishable (D5); a damaged file with NO cursor beside it proves nothing, because row 2's justification is the cursor, and there is no prior delivery to have been orphaned | send the cold-start announcement to General, once; `Start` then births BOTH files — cursor first, then the empty registry (`bornInLoss: false`) — which is what makes it once |

Decisions worth naming:

- **The registry is born EMPTY at `Start`, not lazily at first send** — the
  premise of the detection rule (D5: both files share a birth moment; lazy
  creation misreads a quiet-board restart as a loss).
- **A corrupt registry is never a refusal** — the asymmetry with the
  cursor is deliberate and documented: a corrupt CURSOR refuses because
  guessing skips events (Phase 1); a corrupt registry heals forward by
  design (duplicate topics, never lost messages), so refusing would turn a
  recoverable state into an outage. The corrupt file is kept, renamed —
  and whether the resulting ABSENCE means loss (hedged notices) or fresh
  (cold-start announcement) is the cursor's call, per the table: corrupt
  WITH a cursor is a loss; corrupt WITHOUT one carries no evidence of
  prior delivery and classifies as fresh-with-debris.
- **Loss-mode is persisted in the registry file itself** — `"bornInLoss":
  true` beside the topics map — not held as process state. Sticky-for-the-
  process is not enough: row 2's own registry birth flips the pair to
  present/present, so a RESTART would classify "normal" while the loss's
  consequences (one duplicate topic per not-yet-posted project) are still
  in the future — the action taken on the detection would erase the thing
  that made it detectable, the same shape the eager birth fixed one turn
  further out. A topic created against a loss-born registry gets the
  hedged notice however many restarts have passed; the flag describes the
  FILE, which is the right lifetime, and it never clears itself — its only
  effect is a hedged sentence on a topic's first message. Clearing it is
  an operator act: **stop `daedalus chat`, delete the field, restart** —
  the order matters, because `Topics` rewrites the whole file from memory
  on every create, so an edit made while the process runs is silently
  reverted by the next topic (the edit "works", the noise stops, and the
  flag reappears a week later looking unclearable). Re-reading the flag
  before each persist would be the wrong fix — a file read per create to
  avoid one line of instruction.
- **`Start` runs before anything may write the cursor — a requirement of
  the PAIR, not a convention.** The classification reads registry × cursor
  as one snapshot; a tailer that cold-started first would turn a fresh
  install into registry-absent/cursor-present, i.e. loss-mode, and every
  first topic on a brand-new install would open with a false
  orphaned-history notice — the exact misreading the eager birth exists to
  prevent, reborn as a startup-ordering bug. With `Start` birthing every
  ABSENT file — the registry when missing, the cursor in BOTH rows where
  it is missing (loss and fresh alike) — live mode's tailer always FINDS a
  cursor and never cold-starts; the tailer's own cold-start path remains
  only for `--dry-run`, which has no `Topics` and no announcements. M3's
  wiring is Start-then-Run in one goroutine, and §3.5's sequence test
  exercises the ORDER, not just the file states.
- **Within row 4's birth: cursor FIRST, registry second.** Two files mean
  three outcomes, and the orders are not equivalent: registry-first with a
  failed cursor write leaves present/absent, which the next `Start` reads
  as CURSOR LOSS and announces "an unknown number of events … were
  skipped" — a flat false claim on an install where nothing was ever
  delivered (disk full, read-only mount, killed mid-start all reach it).
  Cursor-first degrades the same failure to absent/present — registry
  loss — whose notice is conditional and therefore merely unnecessary,
  never false. Two files cannot be renamed atomically, so ordering, not a
  bigger mechanism, is the honest answer; §3.5 test 5e pins it from the
  failure side.
- **Announce BEFORE birth — the table's order is a decision, not layout.**
  The births are what flip the next start's classification to "normal", so
  they must come last: a failed announcement (Telegram down, a 429, no
  network at boot — all plausible at process start) then leaves the state
  unclassified-as-announced, and the next `Start` re-announces —
  at-least-once with a possible duplicate, the cursor's own posture. The
  "natural" order — local setup, then network call — loses the
  announcement PERMANENTLY: files present, next start reads "normal", and
  the operator never learns why a second set of topics is appearing, which
  is the entire job of that notice. §3.5 test 5c pins it.

### 3.3 The notices, verbatim

Written here so review happens on the words the operator reads:

- cold start (both absent): `starting with no topic registry; if this
  install previously had topics, new ones will be created alongside them`
- cursor lost (registry survives): `the event cursor was lost: an unknown
  number of events between the last delivery and now were skipped.
  Resuming from the present.` — "between the last delivery and now" is
  doing the work: everything up to the cursor's last save WAS delivered,
  and the record of where that was is the thing that vanished, which is
  also why the number is unknowable. The first draft said "events before
  this point were not delivered", which an operator would read as "the
  whole history was missed" and go hunting for approvals that were in fact
  acted on.
- topic recreated after hand-deletion (`ErrThreadNotFound` on send):
  `this topic was recreated — the old topic's history was deleted with it`
- topic created in loss-mode: `this topic was created after a registry
  loss — if this project had a topic before, its earlier history is in an
  older one` — "created", not "recreated", and conditional on purpose: a
  project whose FIRST-EVER event arrives during loss-mode gets a topic
  that was never recreated and has no older history, and nothing can
  distinguish that case (the registry that would know is the thing that
  was lost), so the words carry the uncertainty instead of asserting the
  common case. Dropping "recreated" also keeps it distinguishable from the
  hand-deletion notice, which CAN say recreated truthfully.

The last two differ because the facts differ (D5: deleted vs orphaned), and
each is sent INTO the topic it describes, as its first message.

### 3.4 Send, exactly

1. Look up the project in the in-memory map (loaded at Start). Miss →
   `CreateForumTopic`, persist (atomic temp+rename, same idiom as the
   cursor), send the loss-mode notice first if in loss-mode.
2. Send the text with the topic's thread id.
3. On `ErrThreadNotFound` — the hand-deletion case — recreate ONCE:
   `CreateForumTopic`, persist, send the history-was-lost notice, retry the
   send once. A second failure surfaces; retrying further would be the
   adapter's no-retry rule violated one layer up.
4. Any other error surfaces untouched (429 included — the POLL loop owns
   waiting, M3). Stated plainly because it is a delivery-guarantee gap,
   accepted for Phase 2: **a 429 (or any send failure after the cursor
   advanced) drops that one notification** — R1.2's at-least-once covers
   the event LOG, not Telegram's acceptance of a message, and the next
   event re-states the board. Tightening this (send-before-advance, or a
   send-side retry budget) is a Phase 3+ decision, recorded here so the
   drill reading "a notification was lost" knows it found a documented
   limit, not a bug.
5. A failed registry persist — in create or recreate — does NOT cancel
   what follows: the create has already succeeded at the thing that
   matters (the topic exists on Telegram), and the notice it owes
   describes Telegram's state, not the file's, so the failure falls
   through — the id stays in memory, the registry is marked DIRTY, and
   the notice and the delivery proceed. The next `Send` retries the
   persist first, best-effort, so the file converges the moment the disk
   heals. Keeping the entry is deliberate: delivery keeps working, and
   rolling back would create a duplicate topic on every send while the
   disk is sick. The retry is what makes keeping it safe — without one, a
   single transient write error leaves the id unpersisted for the life of
   the process, and the next restart creates a duplicate topic SILENTLY
   (bornInLoss false, so no notice), the exact outcome D5 exists to
   prevent, deferred far from its cause. Aborting on the failure is no
   better: it loses the notice instead — the map already knows the topic,
   so the create is never run again and the hedged or hand-deletion
   notice is never owed again. "A persist failure is recoverable" means
   one thing everywhere; the only fatal persist is `Start`'s, where
   `started` is still false and nothing has been announced that the files
   would contradict. Because the failure is otherwise invisible — every
   send succeeds, every notice lands — each failed persist writes one line
   to `Info` (the tailer's reporting path) naming the error. A permanently
   sick disk otherwise presents, restart after restart, as recurring
   registry loss: the hedged notices say what happened but point at the
   wrong thing, and "the filesystem is read-only" is the one fact that
   ends that investigation. The error channel keeps meaning one thing
   (delivery); the diagnosis travels on Info, unlimited on purpose — a
   create is rare, and a repeated line naming a read-only filesystem is
   the opposite of noise.

### 3.5 Testing (TDD, red first)

Scripted `Sender` (records calls, programmable failures), real temp files:

1. Four-state table test over `Start`: each state produces exactly the
   announcements of §3.2's table and the right files afterwards.
2. Start twice (no events between): the second start announces NOTHING —
   the eager birth is what makes "one-time" true.
3. `Send` to an unknown project creates, persists, then delivers; to a
   known project delivers without creating; the registry file round-trips.
4. Hand-deletion: scripted `ErrThreadNotFound` → recreate once, notice
   first, send retried once; a second consecutive failure surfaces.
5. Loss-mode: with cursor present and registry absent, a created topic
   opens with the orphaned-history notice — and the SAME scenario with
   both files absent does NOT (that is the cold-start case, announced in
   General instead).
5b. The SEQUENCE, not the file states: on a fresh directory, Start then
   a tailer run classifies cold-start (announcement once, no loss-mode,
   no orphaned-history notice on the first project's topic) — the test
   that fails under the startup-ordering bug, which test 5's direct
   file-state construction cannot catch; plus: after Start, the tailer
   finds a cursor and performs NO cold start of its own (one source of
   truth for the initial value) — asserted for the CURSOR-LOSS row too,
   where Start announces and then births the cursor, so the tailer's
   cold start is unreachable in live mode on every row.
5c. Announce-before-birth: a Start whose announcement send FAILS leaves
   the absent files absent, and the next Start re-announces — the
   assertion that stops someone "tidying" the sequence into
   birth-then-announce, which would lose the notice permanently.
5d. Loss-mode survives restart: enter loss-mode (registry absent, cursor
   present), Start, RESTART (new Topics over the same files), and a
   project's first topic still opens with the hedged notice — the
   bornInLoss flag in the file, not process memory, is what carries it.
5e. Birth order inside row 4: inject a failing `persistRegistry` seam (the
   filesystem offers no reliable lever — see §3.1 on the seam) so a fresh
   Start fails AFTER writing the cursor; the next Start then classifies
   registry loss (hedged), never cursor loss (false) — the test that
   keeps a partial birth from telling the operator events were skipped on
   an install that never delivered any.
5f. The fifth state: an UNREADABLE registry with NO cursor renames the
   damaged file aside and classifies as FRESH (cold-start announcement,
   bornInLoss false) — not as loss, whose justification is the cursor
   that is not there. The renamed-aside file exists afterwards in both
   unreadable rows.
6. Corrupt registry WITH the cursor present: renamed aside, loss-mode
   entered, no refusal (5f is this test's other half, without the
   cursor); a SECOND corruption renames to `.corrupt.1` and the first
   artefact survives.
7. Config: all three keys read; any missing → one error naming all three.
8. Notices match §3.3 verbatim (a table test over the strings — the words
   are the design).
9. A failed persist heals: fail `persistRegistry` on the first send to a
   project (the send still delivers — the failure only marks dirty),
   restore it, send again — the second send delivers without re-creating,
   and a RESTART over the same files finds the entry on disk and creates
   no duplicate. The test that pins §3.4 step 5 from the failure side.
9b. The loss-mode notice survives a failed persist: in loss-mode, fail
   `persistRegistry` on a project's first send — the topic still opens
   with the hedged notice, the event still delivers, and the file heals
   on the next send.
9c. The hand-deletion notice survives a failed persist: fail
   `persistRegistry` on an `ErrThreadNotFound` recreate — the new topic
   still opens with the history-was-deleted notice, the retried send
   still delivers, and a restart finds the recreated id on disk.
10. Unreadable ≠ malformed: a DIRECTORY at the registry path (cursor
   present → loss-mode, per-topic notices, no announcement) and an
   unreadable FILE (no cursor → fresh-with-debris, cold-start
   announcement) are renamed aside and classified by the cursor, same as
   corrupt JSON — never a refusal. Both keep the evidence.
11. A failed persist writes exactly one `Info` line naming the error;
   healthy persists (including the dirty retry that heals) write nothing
   — the line that turns a recurring "registry loss" into "the
   filesystem is read-only".

## 4. M3 — the live notifier

### 4.1 What it is

The milestone that makes `daedalus chat` (bare, no flag) a live bot: four
pieces in `internal/chat`, each one seam wide, plus the command wiring.

- **The renderer** — `RenderEvent(g control.GlobalEvent, look TaskLookup)
  string`: the R1.3 message built from NAMED fields only (R4.6): task id,
  objective, state, the note when the row carries one — the rejected ask
  says "the note above says why", and an ask pointing at a line the form
  never renders would be the design contradicting itself — and the ask. The project is deliberately NOT in the text —
  it travels as the topic (R5.1); a test pins its absence. `TaskLookup
  func(id string) (control.StatusView, error)` exists because the D4 row
  does not carry the objective and R1.3 requires it: one `TaskStatus` read
  per notify-row on the human socket — a read asked for by name, which is
  R4.6's posture, at a rate bounded by human-moment events. A failed
  lookup renders a stated placeholder and still notifies (§4.2).
- **The notifier** — `Notifier{Topics, Lookup, Info}`: the live
  replacement for the tailer's `Out` (§1's invariant: Phase 2 replaces
  `Out`, not the loop). `Deliver(ctx, g)`: ignore-verdict rows do nothing;
  notify rows render and route — `g.Project != ""` into the owning
  project's topic via `Topics.Send`, a row with no project (queue-scoped)
  to General (R5.1).
- **The digest** — at startup, when the backlog is non-empty, ONE
  General message: notify-row counts per project for the backlog
  between the cursor and the log's head (R1.2: no silent loss, no
  flood), plus the tasks awaiting a decision RIGHT NOW, named from one
  `PendingApprovals()` read (§4.2). Backlog events are counted, never
  individually delivered, and create no topics. On a gap boot — where
  the backlog is empty by construction — the still-waiting line is
  `Start`'s to send, with the announcements, not the digest's (§4.2).
- **The drainer** — the Phase 2 slice of R4.1/R4.4: a `GetUpdates` long
  poll that ACKNOWLEDGES every update and answers none. A non-allowlisted
  sender earns one log line naming the allowlist (the drill's step 11
  asserts the line); an allowlisted sender's ordinary text earns silence
  (R4.4 — commands are Phase 3). The drainer sends nothing and touches no
  registry.

The tailer gains one field: `Deliver func(g control.GlobalEvent)` — nil
means `printRow` (dry-run unchanged); set, it replaces the print and
nothing else. Loop, cursor posture, pageSize, Info: untouched.

Two pieces beyond the four seams. The first is outside
`internal/chat`: **`setup.sh`'s upgrade merge carries every user-set
`config.json` key forward**, derived from the old file rather than the
five-key enumeration it has today — the repo's own recurring defect (a
hand-written list that code moved past), and the fix the operator
manual's "entered once" depends on: today an upgrade silently drops
the three chat keys (and `auth-token`, which only escapes notice by
self-regenerating). The instrument is the just-installed binary —
`$VERSION_DIR/daedalus` is on disk (the payload copy) before the
config is written and owns a real JSON parser, where the script's
grep/sed idiom cannot carry `chat-allowlist`, an array. A plumbing
subcommand, added loudly: `daedalus config-carry <old> <new>`,
operating on RAW JSON MAPS and never on `core.AppConfig` — the typed
struct knows all of today's keys and none of tomorrow's, the
enumerated list reborn in Go. The merge rule, stated against the file
the script actually builds: on upgrade the config heredoc shrinks to a
minimal NEW — `version`, plus only the keys this run's CLI flags
explicitly set — and the full default set becomes the fresh-install
branch's alone; `config-carry` then carries every other OLD key
forward verbatim, arrays included. NEW-wins is then exactly the stated
precedence ("CLI flags win over the previous config; otherwise the
prior value is preserved") and nothing else — retiring the greps while
the heredoc still wrote six defaults would have reset the user's five
preserved settings on every upgrade, with the chat-keys assertion
green over the regression, because the chat keys are exactly the keys
that would carry. One backfill survives, delivered THROUGH the merge
rather than around it — `setup.sh` cannot write a key into merged
JSON without the sed-on-JSON idiom this paragraph retires: today's
`OLD_DATA_DIR` grep stays as a PRESENCE PROBE (a read, the one
judgment the script's idiom can make, empty-means-missing semantics
intact), and when it comes back empty the minimal NEW includes
`"data-dir": "$PREFIX/.cache"`, so NEW-wins carries the backfill like
any other key — today's behaviour relocated, not reinvented. Without
it the binary falls back to its own directory's `.cache`, the
per-version cache the layout forbids. `config-carry`'s freedom from
side effects takes TWO mechanisms, named apart because the obvious
one does only half: it joins `help`/`completion` in `run()`'s
registry-free skip list (no `ensureGuildMaster`, no registry work),
AND it takes the `--help` posture in `ParseArgs` — `LogFile` left
empty, no data-dir resolution, the path config.go already documents
as side-effect-free — because `logging.Init` runs BEFORE the skip
list and would otherwise `MkdirAll` the per-version cache this item
exists to prevent, silently, on every upgrade; the skip list alone
cannot stop it. And the carry runs where the heredoc merge sits
today, BEFORE the `current` flip, failing the install LOUDLY on any
error — an unreadable OLD included, because a trailing comma in a
hand-edited config survives today's greps and kills a real parser —
with `current` untouched and the old version still active. That is
the OPPOSITE of `version prune`'s after-the-flip best-effort posture,
said out loud so the script's one precedent for running the installed
binary cannot be borrowed for a correctness-bearing step; on the
error path the minimal NEW must never become the active config,
which is every regression this item exists to prevent arriving at
once. Pre-flip is also the atomicity answer: a torn
`$VERSION_DIR/config.json` sits in a directory nothing resolves yet,
and a rerun rewrites it wholesale, so the registry's temp+rename
idiom is not needed — but only this order earns that. The abort
leaves `versions/<new>` half-built where `daedalus version use` can
see it; the error says to rerun the installer.

The assertion, in `test-install.sh`: an upgrade over a config carrying
the chat keys, a custom `data-dir`, and one key the binary does not
know preserves all three. The harness must run a REAL binary to
assert it — `create_mock_release` fabricates shell fakes that echo
and exit, and the existing "Upgrade preserves settings" test would
fail permanently the day the greps retire — so the install-test CI
job gains a Go build step whose `daedalus` is substituted into the
mock release. "No new host dependency" is the OPERATOR's sentence;
the test-time Go toolchain this adds to that job is named here.

The second piece is inside `internal/chat`, one shipped M2 string
changed red-first: **the three-key refusal in `config.go` names the
file the binary actually reads** — `<prefix>/current/config.json`, the
binary's own resolved directory — instead of "beside the daedalus
install", the ambiguity the manual's §2 spends a paragraph untangling;
the refusal reaches every operator at failure time, the manual only
the one who has it open. "Entered once" stays in it, made true by the
merge above landing in the same milestone. The refusal's location
words get the same table-test pin as the notices.

### 4.2 Decisions

- **Bare `daedalus chat` is live mode.** Phase 1 refused it loudly for
  exactly this moment — the refusal text promised the messenger here.
  `--dry-run` keeps its Phase 1 behaviour byte for byte; `--cursor` and
  `--poll` apply to both modes.
- **The registry lives beside the cursor IN USE** —
  `filepath.Join(filepath.Dir(cursor), "registry.json")`, derived from the
  `--cursor` flag rather than fixed at the default. The pair is what
  `Start` classifies (§3.2); independent paths would let one flag move one
  file and manufacture a false loss state out of configuration.
- **Wiring order is law: config → control client → `Topics.Start` →
  digest → drainer → tailer.** Start-before-tailer is §3.2's
  pair-snapshot requirement (the sequence §3.5 test 5b pins). The digest
  runs after Start because it sends to General through started Topics,
  and before the tailer so backlog rows are counted, not streamed.
- **One goroutine owns Topics.** The tailer's loop (digest included) is
  the ONLY sender; the drainer runs as a second goroutine but sends
  nothing, so §3.1's single-goroutine contract holds without a lock.
  Phase 3's command replies are the first second sender — serializing
  sends is THAT design's problem, named here so it is not discovered as a
  race.
- **A failed task lookup degrades the message, never the delivery.** The
  row is the fact that a human moment happened; the objective is
  decoration on it. The placeholder says what to do instead (open the
  Ledger — R1.3's fallback posture, stated in words in §4.3). Dropping
  the row for a lookup error would make a daemon hiccup eat a decision
  moment.
- **A failed send drops that one notification and advances the cursor** —
  §3.4 step 4's accepted Phase 2 gap, inherited unchanged by live mode.
  The failure is one Info line; the loop keeps its Phase 1 shape
  (persist-after-every-row). A test pins the gap so it stays a decision.
- **Digest-before-cursor, and a failed digest is fatal to startup.** The
  digest is sent FIRST, the cursor persisted at the backlog's end second
  — a kill between the two re-digests on the next start (at-least-once,
  the cursor's own posture; the duplicate names itself as a catch-up). The
  reverse order loses the backlog silently — the flood R1.2 forbids is
  collapsed, but the LOSS it forbids would be real. Failing startup on a
  failed digest matches Start's announce failures: the operator is
  watching a process that just refused to start, which is the cheapest
  possible time to learn Telegram is unreachable.
- **The digest restates outstanding decisions, not just volume — from
  the authoritative read, not a derivation.** Collapsing EVENTS is the
  no-flood rule; the operator's question is STATE — seven backlog events
  may be six settled transitions and one live decision, and a count
  cannot tell them apart. The still-waiting line (§4.3) is ONE
  `PendingApprovals()` call at digest time: "what needs you NOW". A
  derivation from the backlog scan was considered and rejected because
  the backlog only knows about tasks that MOVED during the disconnection
  — a task pending from BEFORE the cursor has no backlog rows and goes
  unnamed, which reopens the compounding case: if its one live
  notification was the one the send-failure gap dropped, the task is
  pending, was never announced, and a derived line keeps it invisible
  for the rest of Phase 2. The read also works when the backlog is empty
  by construction (the restart after a cursor loss — exactly when
  restating open decisions matters most). The line fires exactly when
  this start cannot PROVE the operator saw everything: a non-empty
  backlog, or a cursor BORN this start (cold start, cursor loss — an
  unknown gap either way). The two triggers DELIVER the line by
  different mechanisms, because they fail differently, and each must
  inherit the at-least-once protection that already covers its own
  path. On a gap boot the backlog is empty by construction, so the line
  is the whole catch-up: START sends it, inside the announce-before-
  birth window — after the row's own announcement, before any birth —
  through a second wiring seam beside `LatestSeq` (the same idiom: a
  pending-approvals read handed in by the wiring; a nil seam sends no
  line, which is why §3.5's shipped tests and `--dry-run` are
  untouched). A failed send there fails startup with the files UNBORN,
  so the next start classifies the same gap and re-fires — §3.2's
  existing mechanism, now protecting this line too. Round four's handed
  flag dissolves into this: the born-cursor fact no longer crosses any
  seam, because the component that CLASSIFIES the gap is the component
  that speaks on it — round four was right that the digest cannot
  determine the fact after `Start`, and the stronger conclusion is that
  it never needs to. On an ordinary restart with a backlog, the line
  rides the digest beside the counts — one `PendingApprovals()` call at
  digest time — and a failed digest is fatal with the cursor UNMOVED,
  so the next start re-digests (the bullet above). The split is not
  symmetry for its own sake: had `Start` birthed the cursor and THEN a
  gap-boot digest failed, the next start would read continuity the
  failed boot manufactured, and the line would be gone for good — the
  at-least-once claim would be true of the backlog trigger alone, and
  no ordering of a post-`Start` digest can repair it, because `Start`
  consumes the gap evidence before the digest runs. An ordinary restart
  — cursor present, empty backlog — is proven continuity and stays
  silent however many decisions are open, which keeps the anti-noise
  promise below: a week-old pending approval was announced when it
  happened and does not repeat on every restart; catch-up is what the
  line is for. When the line cannot fire, the read is not performed at
  all: `Start` reads only in its two gap rows, the digest reads only
  when the backlog is non-empty, and an ordinary restart with an empty
  backlog performs ZERO reads. Counts appear only when events were
  missed, and the DIGEST exists only then — gap-boot catch-up is
  `Start`'s speech, not a digest. A failed `PendingApprovals` read
  DEGRADES, never refuses, at both sites: the message still delivers,
  with §4.3's placeholder on the still-waiting line — the renderer's
  posture (a daemon hiccup must not eat the catch-up), not the
  send-failure's fatal one, whose reason is Telegram being down, without
  which this process has no job at all. Scope clause: the operation is
  approval-specific; today
  that equals the waiting set, because `input_required` has no emitter
  (inventory, "missing moments") — the day one lands, the line needs its
  own read for that state or the derivation back.
- **An empty backlog on a proven-continuity boot sends nothing.** A
  fresh cursor is born at the latest seq (D4), so a first start has no
  backlog by construction — but a BORN cursor is an unknown gap, so
  cold-start and cursor-loss boots may still carry the still-waiting
  line, from `Start`, with the announcements (above). The silence
  promise is for the ordinary restart, where
  the cursor's presence and the empty backlog prove nothing was missed —
  no "caught up: 0" noise on every boot.
- **The drainer acknowledges everything, always.** The offset advances
  past every update — allowlisted or not — because an un-acked update
  redelivers forever and would turn one stray message into a log loop.
  Transport errors back off on M1's zero-value `Backoff` policy; a 429
  waits its stated `RetryAfter` (the adapter reports, the caller waits —
  §2.2's division). The drainer holds no state worth persisting — but a
  forgotten offset is NOT "one line": Telegram holds unconfirmed updates
  for up to 24 hours, and the bot is a group admin (D5), exempt from
  privacy mode, receiving EVERY group message — so a cold `getUpdates`
  would replay a day of chatter as a day of refusal lines on every
  restart of what is, after all, a laptop process. Startup therefore
  opens with `GetUpdates(offset: -1)` — Telegram's documented
  discard-the-backlog call — using the returned row for its update id
  only, processing nothing from before the start. The discard call
  holds for ONE SECOND, not the steady-state poll timeout: `GetUpdates`
  long-polls, so on a group with no held updates — the normal restart —
  the configured hold would read as a startup hang with the operator
  watching; one second is M1's never-short-poll floor, which is why it
  is the number and not zero. The offset still is not persisted; what a
  restart loses is only what arrived in the gap, which Phase 2 was
  going to ignore anyway.

### 4.3 The words, verbatim

The message for a task-entity notify row (first line, then one line per
present field; absent fields drop their line rather than render empty):

```
<task id>: <to-state>
objective: <objective>
note: <note>
ask: <ask>
```

The ask, per state — the R1.3 "what is being asked", one sentence each:

- `approval_required`: `approve or reject — daedalus task approve <id> /
  daedalus task reject <id>`
- `input_required`: `the task is waiting on input from you`
- `verified`: `nothing — done and verified; integrate when ready`
- `rejected`: `nothing — rejected; the note above says why`
- `failed`: `nothing — it failed; retry or replan from the Ledger`
- `expired`: `nothing — the approval window lapsed; re-approve from the
  Ledger`

Budget and proposal rows (kind-selected, not state-selected) render:

```
budget: <note>
```
```
proposal: <note>
```

with the task line prefixed when the row carries a task id. The failed
lookup placeholder, on the objective's line:

```
objective: (unavailable: the control plane did not answer — open the Ledger)
```

The digest (one message, General, sent only when the backlog is
non-empty — §4.2's narrowing; counts are notify-rows only):

```
while disconnected: <N> notification(s) — <project> <n>, <project> <n>[, queue <n>]
still waiting: <task id>, <task id>
```

projects in first-seen order, `queue` last for rows with no project; the
counts line always present (a digest EXISTS only on a non-empty
backlog), the second line only when `PendingApprovals()` returns tasks
(in the read's order). When the read fails, the second line is instead:

```
still waiting: (unavailable — the control plane did not answer; open the Ledger)
```

— the objective placeholder's shape, for the renderer's reason.

The gap-boot catch-up — `Start`'s speech, not a digest (§4.2): on a
cold-start or cursor-loss boot, after the row's own announcement and
before any birth, the same form standalone in General:

```
still waiting: <task id>, <task id>
```

sent only when the read returns tasks; a failed read sends the
placeholder line above, alone — same shape at both sites, so the
operator learns one form. The
drainer's refusal line (Info, not Telegram — the drill asserts the LINE):

```
chat: ignoring message from user <id>: not on chat-allowlist
```

### 4.4 Testing (TDD, red first)

Scripted `EventSource`, scripted `Sender`, scripted `TaskLookup`, a
scripted update source for the drainer; real temp files; the fake Telegram
HTTP server only in the drill script.

1. Renderer table over the notify-set: each state's message carries id,
   objective, state, and its §4.3 ask verbatim; budget/proposal render
   their kind-form; the PROJECT STRING APPEARS NOWHERE in any rendered
   text (R5.1: the topic carries it).
2. Lookup failure: the message still delivers, with the §4.3 placeholder
   on the objective line — the moment is never dropped.
3. Routing: a project row lands in that project's topic (created on first
   use, M2's seam doing the work); a no-project row lands in General;
   an ignore-verdict row delivers nothing and performs no lookup.
4. The digest (the backlog trigger): a backlog spanning two projects and
   a queue row collapses to ONE General message matching §4.3 with
   per-project counts in first-seen order; no per-event sends, no topics
   created; the cursor lands at the backlog's end. The still-waiting
   line is the READ's answer, not the scan's: a pending task with NO
   backlog rows (pending from before the cursor — the derivation's
   blind spot) IS named; a task that settled inside the backlog
   (`approval_required` then `verified`, absent from the read) is NOT.
   The anti-noise side: an ORDINARY restart (cursor present, empty
   backlog) with open approvals → no message and the read is NEVER
   CALLED (pinned as zero calls); everything empty → nothing. A failed
   read degrades: the counts still deliver with §4.3's placeholder line
   and startup proceeds. (The gap-boot trigger is `Start`'s and lives in
   test 6.)
5. Digest ordering from the failure side: a failing digest send fails
   startup with the cursor UNMOVED — the next start re-digests; nothing
   was lost, merely repeated (at-least-once for the backlog trigger,
   stated; the gap trigger's at-least-once is test 6's failure
   fixture).
6. The live sequence (§3.5 test 5b, extended to the full wiring), in
   three fixtures. WITH an approval pending: fresh directory → Start
   announces cold-start once, then the still-waiting line NAMES that
   task, both BEFORE any file is born (order asserted — this is the only
   full-wiring test, so it is the one positioned to catch a line
   delivered outside the announce window); no digest; the tailer finds
   the cursor and performs no cold start of its own; a notify event then
   lands in its project's topic. THE FAILURE FIXTURE, this round's red
   test: same pending approval, the still-waiting send FAILS → startup
   fails with NOTHING born (the directory still empty — the cursor in
   particular), and the restart re-fires both the announcement and the
   line — the gap trigger's at-least-once, which a post-`Start` digest
   cannot provide because `Start` would have consumed the gap evidence.
   A third fixture with NOTHING pending pins the silent case:
   cold-start announcement alone, no line, no digest — silence asserted
   against the empty read that produces it, not against the fresh
   directory, which no longer implies it. A FOURTH fixture drives the
   OTHER gap row, which fresh-directory fixtures cannot reach and §4.2
   calls the case that matters most: registry present, cursor absent,
   approval pending → the cursor-lost notice, then the line naming the
   task, the cursor born after both, the registry untouched; and its
   failure half: the line's send fails → the cursor still unborn, the
   registry untouched and UNRENAMED, the next start classifying cursor
   loss again — never registry loss. An implementation that sends the
   line only in the cold-start branch of `Start`'s switch passes the
   first three fixtures and delivers nothing on exactly this boot;
   this fixture is why it cannot. A FIFTH fixture pins row 2's
   SILENCE — the fourth's mirror, one row over: registry absent (the
   rename-aside unreadable variant reaches the same branch), cursor
   PRESENT, approval pending, empty backlog → loss-mode entered as
   §3.2 says, NO still-waiting line, and the pending-approvals seam
   called ZERO times — §4.2's "reads only in its two gap rows" pinned
   as a count, not a sentence. The implementation this kills keys the
   line to "any absent file": it passes every other fixture and buys
   a duplicate line beside every non-empty-backlog digest plus false
   catch-up noise on every loss-mode restart — the anti-noise promise
   broken on proven-continuity boots.
7. Send failure is the documented gap: a failing `Send` on one row writes
   one Info line, the cursor still advances, the next row delivers — the
   test that keeps §3.4 step 4 a decision instead of an accident.
8. The drainer: a non-allowlisted update earns the §4.3 line verbatim and
   no send; an allowlisted ordinary-text update earns silence and no
   send; the offset advances past BOTH; a scripted 429 is waited out and
   the poll resumes. The drainer never calls the Sender at all (asserted:
   zero sends). Startup discards Telegram's held backlog: with several
   scripted pre-start updates, the first call carries offset -1 AND the
   one-second hold — not the steady-state poll timeout — and nothing
   from before the start is logged. (Asserting only the offset would
   pass with the 50-second version, which is the startup hang.)
9. Wiring refusals: missing config keys fail `daedalus chat` with §3.1's
   one error naming all three; `--dry-run` still runs WITHOUT any of the
   three keys present (Phase 1's mode must not acquire Phase 2's
   dependencies).

### 4.5 The exit drill and this milestone's checkpoint

The plan's Phase 2 exit checkpoint is an eleven-step LIVE drill
(chat-interface-plan.md §5), and most of its steps assert Telegram's real
behaviour — deleted topics, General, a real second account — which no fake
server can witness. The split, stated plainly:

- **The scripted half** — `scripts/drill-chat-phase2.sh`, Phase 1's
  assertion-counted style against the fake Telegram server and a real
  control plane: the request shapes (topic create on first send, thread id
  routing, the digest's one-message form, the refusal line), the registry
  lifecycle (steps 4–9's file states, which are OURS, not Telegram's), and
  kill/restart cursor behaviour. The script's header says what it does NOT
  prove: Telegram's acceptance of any request, real topic deletion
  semantics, real General behaviour.
- **The operator checklist** — the eleven live steps, verbatim from the
  plan, as `- [ ]` boxes in `docs/chat-phase2-drill.md`, each with its one
  assertion spelled out. Only the operator holds the bot token and the
  forum supergroup, so only the operator can tick them. **The sprint
  closes on the TICKED boxes, not the written page** — a drill made
  one-assertion-per-step so a skipped step cannot read as green must not
  be closable by a document, which would be eleven skipped steps reading
  as green in a new costume.

M3's PR is complete when the scripted half is green in CI and the
checklist document exists; Sprint 73 closes when the boxes are ticked.

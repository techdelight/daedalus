# Chat interface — Phase 2 design

**Status:** M1 designed, awaiting design review; M2 and M3 are sketched here
and get their design sections when their PRs open.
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
  the three notices. A state machine over two files and two adapter calls.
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

## 3. M2 — config + the topic registry (sketch; designed in its own PR)

The three `config.json` keys (`chat-bot-token`, `chat-allowlist`,
`chat-forum-group`) read the way `auth-token` is read; the registry file
beside the cursor implementing D5 verbatim — born empty at first start,
create-on-first-send via M1's `CreateForumTopic`, stale-id recreate on
`ErrThreadNotFound` with the history-was-lost notice, the orphaned-history
notice when the registry alone is missing, the one-time cold-start
announcement when both files are absent. Pure functions over two files and
two adapter calls; every notice and both detection rules get table tests.

## 4. M3 — the live notifier (sketch; designed in its own PR)

The renderer (R1.3 fields from R4.6's allowlist — task id, project,
objective, state, the ask; project travels as the TOPIC, not text), the
R5.1 router over M2's registry, the per-project reconnect digest into
General, `daedalus chat` live mode beside `--dry-run`, update-draining that
logs non-allowlisted senders and answers nothing, and the Phase 2 exit
drill: steps that need no phone scripted against the fake server — which
exercises request-building and the registry, NOT Telegram's real behaviour
on deleted topics and General, and says so — and the live steps as an
operator CHECKLIST in the acceptance list's `- [ ]` form. The sprint closes
on the TICKED boxes, not the written page: a drill made
one-assertion-per-step so a skipped step cannot read as green must not be
closable by a document, which would be eleven skipped steps reading as
green in a new costume. The checklist needs a real bot token and forum
supergroup, which only the operator holds.

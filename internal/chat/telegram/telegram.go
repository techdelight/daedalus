// Copyright (C) 2026 Techdelight BV

// Package telegram is the chat interface's one messenger adapter
// (chat-phase2-design.md §2): a typed client over the Telegram Bot API,
// raw net/http and encoding/json (plan invariant 5), holding exactly the
// calls Phase 2 consumes. EditMessageText and AnswerCallbackQuery arrive in
// Phase 4 together with reply_markup, carved from their actual consumer —
// design §2.3.
//
// The adapter is one-call-one-request: no retry, no sleep, no backoff
// APPLIED (the Backoff type ships here as policy; the caller's loop applies
// it, because the caller holds the cursor state that makes a retry safe).
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is Telegram's production endpoint; tests inject an
// httptest server instead.
const DefaultBaseURL = "https://api.telegram.org"

// DefaultCallTimeout is the floor applied to a NON-POLLING call whose caller
// context carries no deadline (design §2.2): sized for a phone-facing
// network, not for the test suite — tests set Client.CallTimeout to
// milliseconds instead of shrinking this.
const DefaultCallTimeout = 15 * time.Second

// longPollMargin is added to the Telegram hold when deriving GetUpdates'
// deadline floor: the hold is the SERVER's wait, and the response still has
// to cross the network.
const longPollMargin = 10 * time.Second

// maxUpdatesPerPage bounds a getUpdates page AT THE SOURCE (Telegram's own
// limit parameter), so responseLimit below is arithmetic rather than hope.
// 100 is Telegram's documented maximum.
const maxUpdatesPerPage = 100

// responseLimit caps how much of a response body this client reads. The
// derivation: a getUpdates page is at most maxUpdatesPerPage updates, each
// message up to 4096 characters which multi-byte text makes ~12 KiB, so the
// worst page is ~1.2 MiB plus envelope — 4 MiB is >3x headroom. Truncation
// is DETECTED, never hidden: call() reads one byte past this and returns an
// error naming OUR cap, because "undecodable response" would blame the
// server for an answer we cut in half — and, on getUpdates, would retry the
// same oversize page forever.
const responseLimit = 4 << 20

// Client talks to the Bot API. The zero value plus Token works; BaseURL and
// HTTP default. Safe for concurrent use.
type Client struct {
	// BaseURL defaults to DefaultBaseURL; injectable for tests.
	BaseURL string
	// Token is the BotFather credential. It travels in the URL PATH
	// (Telegram's scheme), so it must never reach a log — every error this
	// package returns is scrubbed (design §2.2) and a test greps for leaks.
	Token string
	// HTTP defaults to a client whose Timeout is ZERO, deliberately: a
	// client-wide timeout under the 50s long-poll hold kills every
	// GetUpdates with a misleading deadline error. Deadlines are per-call —
	// see CallTimeout and the floors in each method.
	HTTP *http.Client
	// CallTimeout is the non-polling deadline FLOOR, applied only when the
	// caller's context has no deadline of its own (a caller's deadline
	// always wins). Zero means DefaultCallTimeout; it is a field so tests
	// can floor at milliseconds.
	CallTimeout time.Duration
}

// NewClient returns a Client for the production endpoint. The explicit
// zero-Timeout http.Client is the point — see the HTTP field.
func NewClient(token string) *Client {
	return &Client{BaseURL: DefaultBaseURL, Token: token, HTTP: &http.Client{}}
}

// Update is one getUpdates row, carrying only the fields later milestones
// read (design §2.1).
type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

// Message is the slice of Telegram's message object the chat interface uses.
type Message struct {
	MessageID       int64  `json:"message_id"`
	Chat            Chat   `json:"chat"`
	MessageThreadID int64  `json:"message_thread_id"`
	From            *User  `json:"from"`
	Text            string `json:"text"`
}

// Chat identifies the conversation; the forum supergroup in Phase 2.
type Chat struct {
	ID int64 `json:"id"`
}

// User identifies a sender — what the allowlist checks (R4.1).
type User struct {
	ID int64 `json:"id"`
}

// APIError is Telegram's ok:false envelope, typed. RetryAfter is non-zero on
// a 429 — Telegram's routine rate signal: the CALLER waits it out and says
// nothing (escalation), while every other APIError is report-worthy. The
// adapter itself never sleeps on one (design §2.2).
type APIError struct {
	Code        int
	Description string
	RetryAfter  time.Duration
}

// Error renders without the package prefix: every *APIError that reaches a
// log is wrapped by call(), which already supplies "telegram: <method>:" —
// keeping a prefix here made every operator-facing error stutter.
func (e *APIError) Error() string {
	return fmt.Sprintf("api error %d: %s", e.Code, e.Description)
}

// ErrThreadNotFound is the D5 recreate trigger: a send into a topic that was
// deleted by hand. Match via errors.Is.
var ErrThreadNotFound = errors.New("telegram: message thread not found")

// Is makes errors.Is(err, ErrThreadNotFound) true exactly when the
// description names the missing thread — see isThreadNotFound.
func (e *APIError) Is(target error) bool {
	return target == ErrThreadNotFound && isThreadNotFound(e.Description)
}

// isThreadNotFound is the ONE place the thread-not-found description is
// matched. The match is brittle by nature — it is Telegram's human-readable
// text, not a code — so it is exact, isolated, and tested: when Telegram
// rewords, this one line breaks, visibly, instead of a scattered contains()
// going quietly wrong (design §2.2).
func isThreadNotFound(description string) bool {
	return strings.Contains(strings.ToLower(description), "message thread not found")
}

// GetUpdates long-polls for updates after offset, holding up to timeout on
// the server side. The offset cursor (last update id + 1) is the CALLER's to
// keep — same at-least-once shape as the event tailer's cursor. The deadline
// floor is the hold plus a travel margin; a caller deadline, if present,
// wins.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]Update, error) {
	// Long polling is measured in whole seconds, and this adapter never
	// short-polls: a truncated-to-zero timeout would return immediately,
	// spin the caller's loop, and run straight into the 429s the design
	// took care over — so a sub-second (or zero) hold rounds UP to 1s.
	seconds := int(timeout / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	params := url.Values{}
	params.Set("offset", strconv.FormatInt(offset, 10))
	params.Set("timeout", strconv.Itoa(seconds))
	params.Set("limit", strconv.Itoa(maxUpdatesPerPage))
	ctx, cancel := c.withFloor(ctx, timeout+longPollMargin)
	defer cancel()
	var updates []Update
	if err := c.call(ctx, "getUpdates", params, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

// SendMessage sends plain text into chatID. threadID zero means the General
// topic — the parameter is OMITTED, Telegram's own spelling for General and
// the convention D5 already leans on. Non-zero routes into that forum topic.
func (c *Client) SendMessage(ctx context.Context, chatID, threadID int64, text string) (Message, error) {
	params := url.Values{}
	params.Set("chat_id", strconv.FormatInt(chatID, 10))
	params.Set("text", text)
	if threadID != 0 {
		params.Set("message_thread_id", strconv.FormatInt(threadID, 10))
	}
	ctx, cancel := c.withFloor(ctx, c.callTimeout())
	defer cancel()
	var msg Message
	if err := c.call(ctx, "sendMessage", params, &msg); err != nil {
		return Message{}, err
	}
	return msg, nil
}

// CreateForumTopic creates a topic in the forum supergroup and returns its
// thread id — the D5 registry's create-on-first-send call. Requires the bot
// to be a group admin with can_manage_topics (requirements R5.5/D5).
func (c *Client) CreateForumTopic(ctx context.Context, chatID int64, name string) (int64, error) {
	params := url.Values{}
	params.Set("chat_id", strconv.FormatInt(chatID, 10))
	params.Set("name", name)
	ctx, cancel := c.withFloor(ctx, c.callTimeout())
	defer cancel()
	var topic struct {
		MessageThreadID int64 `json:"message_thread_id"`
	}
	if err := c.call(ctx, "createForumTopic", params, &topic); err != nil {
		return 0, err
	}
	return topic.MessageThreadID, nil
}

func (c *Client) callTimeout() time.Duration {
	if c.CallTimeout > 0 {
		return c.CallTimeout
	}
	return DefaultCallTimeout
}

// withFloor applies the default deadline ONLY when the caller brought none —
// the conditional is load-bearing, not defensive: applied unconditionally it
// would SHORTEN a caller's longer deadline, and "a caller's deadline always
// wins" would stop being true (design §2.2).
func (c *Client) withFloor(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, has := ctx.Deadline(); has {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// envelope is the Bot API response wrapper, decoded in exactly one place.
type envelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// call performs one POST to /bot<token>/<method> and decodes the envelope
// into result. One call, one request: errors are reported, never retried or
// slept on here. Every returned error carries the METHOD name and never the
// URL — the token lives in the URL path, and scrub() enforces R4.3's
// never-in-a-log posture at the one layer that sees the URL.
func (c *Client) call(ctx context.Context, method string, params url.Values, result any) error {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{} // Timeout zero, like NewClient's — the long poll depends on it
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		base+"/bot"+c.Token+"/"+method, strings.NewReader(params.Encode()))
	if err != nil {
		return fmt.Errorf("telegram: %s: %w", method, c.scrub(err))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("telegram: %s: %w", method, c.scrub(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return fmt.Errorf("telegram: %s: reading response: %w", method, c.scrub(err))
	}
	if len(body) > responseLimit {
		// OUR cap, not a server fault — see responseLimit's derivation. Naming
		// it makes the report actionable; "undecodable response" would not be.
		return fmt.Errorf("telegram: %s: response exceeded this client's %d MiB read cap",
			method, responseLimit>>20)
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("telegram: %s: undecodable response (%d bytes, status %d)", method, len(body), resp.StatusCode)
	}
	if !env.OK {
		// Wrapped with %w so the error names WHICH call failed (a sendMessage
		// 400 and a createForumTopic 400 are different operator problems)
		// while errors.As(*APIError) and errors.Is(ErrThreadNotFound) both
		// keep working — Is unwraps and then hits (*APIError).Is, which is
		// D5's recreate trigger; a %v here would silently kill it.
		return fmt.Errorf("telegram: %s: %w", method, &APIError{
			Code:        env.ErrorCode,
			Description: env.Description,
			RetryAfter:  time.Duration(env.Parameters.RetryAfter) * time.Second,
		})
	}
	if result != nil {
		if err := json.Unmarshal(env.Result, result); err != nil {
			return fmt.Errorf("telegram: %s: undecodable result: %w", method, err)
		}
	}
	return nil
}

// scrub rewraps an error so the token cannot leak: transport errors
// (url.Error in particular) stringify the full request URL, whose PATH is
// /bot<token>/. Context errors pass through unwrapped so errors.Is keeps
// working; everything else has the token excised from its text.
func (c *Client) scrub(err error) error {
	if err == nil {
		return nil
	}
	// Keep the sentinel identity: callers branch on context cancellation and
	// deadline via errors.Is, and those errors carry no URL.
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	msg := err.Error()
	if c.Token != "" {
		msg = strings.ReplaceAll(msg, c.Token, "REDACTED")
	}
	return errors.New(msg)
}

// Backoff is the reconnect policy for the caller's poll loop (design §2.2):
// exponential from Base, capped at Cap, FULL jitter — each delay is uniform
// in [0, min(Cap, Base<<attempt)) — reset on success. It ships here because
// M3's loop and any future retry share it; APPLYING it is the caller's job.
type Backoff struct {
	Base time.Duration
	Cap  time.Duration
	// Rand returns a float64 in [0,1); nil means math/rand's default source.
	// A field so tests seed it.
	Rand func() float64

	attempt int
}

// Next returns the next delay and advances the attempt counter. Zero Base
// and Cap mean the design's policy values (1s, 30s), so the zero value is
// the shipped policy and tests configure explicitly.
func (b *Backoff) Next() time.Duration {
	base, maxDelay := b.Base, b.Cap
	if base <= 0 {
		base = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 30 * time.Second
	}
	ceil := base << b.attempt
	if ceil > maxDelay || ceil <= 0 { // <=0 guards shift overflow
		ceil = maxDelay
	}
	if b.attempt < 62 { // cap the counter so the shift never overflows
		b.attempt++
	}
	r := b.Rand
	if r == nil {
		r = rand.Float64
	}
	return time.Duration(r() * float64(ceil))
}

// Reset returns the policy to the base window — call it on success.
func (b *Backoff) Reset() { b.attempt = 0 }

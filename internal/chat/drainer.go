// Copyright (C) 2026 Techdelight BV

package chat

// The drainer is Phase 2's slice of R4.1/R4.4 (design §4.1): a GetUpdates
// long poll that ACKNOWLEDGES every update and answers none. It exists so
// one stray message cannot become a redelivery loop, and so step 11 of the
// exit drill has a log line to assert. It sends nothing, touches no
// registry, and holds no state worth persisting.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/techdelight/daedalus/internal/chat/telegram"
)

// UpdateSource is the one adapter call the drainer consumes —
// telegram.Client satisfies it; tests hand in a script.
type UpdateSource interface {
	GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]telegram.Update, error)
}

var _ UpdateSource = (*telegram.Client)(nil)

const (
	// DefaultHold is the steady-state long-poll hold.
	DefaultHold = 50 * time.Second
	// discardHold is the startup discard's hold: ONE SECOND — M1's
	// never-short-poll floor, not the steady-state hold, because on a group
	// with no held updates (the normal restart) the configured hold would
	// read as a startup hang with the operator watching (§4.2).
	discardHold = time.Second
)

// Drainer acknowledges every update and answers none. A non-allowlisted
// sender earns one Info line naming the allowlist; an allowlisted sender's
// ordinary text earns silence (R4.4 — commands are Phase 3).
type Drainer struct {
	Source UpdateSource
	// Allowed is the R4.1 check — Config.Allowed in live wiring.
	Allowed func(userID int64) bool
	Info    io.Writer
	// Hold is the steady-state long-poll hold; zero means DefaultHold.
	Hold time.Duration
	// Backoff paces transport-error retries; the zero value IS the 1s/30s
	// policy (M1). A 429 instead waits its stated RetryAfter — the adapter
	// reports, this caller waits (§2.2's division).
	Backoff telegram.Backoff
}

// Run drains until ctx is cancelled. Startup opens with the offset -1
// discard — Telegram's documented discard-the-backlog call — using the
// returned row for its update id ONLY: Telegram holds unconfirmed updates
// for up to 24 hours and an admin bot receives every group message, so a
// cold getUpdates would replay a day of chatter as a day of refusal lines
// (§4.2). Nothing from before the start is processed.
func (d *Drainer) Run(ctx context.Context) error {
	hold := d.Hold
	if hold <= 0 {
		hold = DefaultHold
	}
	var offset int64
	for { // the discard retries on error — falling through at offset 0 would BE the replay
		rows, err := d.Source.GetUpdates(ctx, -1, discardHold)
		if err == nil {
			if len(rows) > 0 {
				offset = rows[len(rows)-1].UpdateID + 1
			}
			break
		}
		if !d.wait(ctx, d.pause(err)) {
			return nil
		}
	}
	for {
		rows, err := d.Source.GetUpdates(ctx, offset, hold)
		if err != nil {
			if !d.wait(ctx, d.pause(err)) {
				return nil
			}
			continue
		}
		d.Backoff.Reset()
		for _, u := range rows {
			// The offset advances past EVERY update — allowlisted or not,
			// message or service row — because an un-acked update redelivers
			// forever (§4.2: the drainer acknowledges everything, always).
			offset = u.UpdateID + 1
			d.classify(u)
		}
		if ctx.Err() != nil {
			return nil
		}
	}
}

// classify writes the one line a non-allowlisted sender earns — the §4.3
// refusal line, which drill step 11 asserts — and nothing for anyone else.
func (d *Drainer) classify(u telegram.Update) {
	if u.Message == nil || u.Message.From == nil {
		return // service rows: acked by the offset, nothing to say
	}
	if d.Allowed != nil && d.Allowed(u.Message.From.ID) {
		return // ordinary group text from an allowlisted account: silence (R4.4)
	}
	if d.Info != nil {
		fmt.Fprintf(d.Info, "chat: ignoring message from user %d: not on chat-allowlist\n", u.Message.From.ID)
	}
}

// pause picks the wait a failed poll earns: a 429's stated RetryAfter
// (typed by the adapter, waited here, never slept on there), else the
// backoff policy's next step.
func (d *Drainer) pause(err error) time.Duration {
	var apiErr *telegram.APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	return d.Backoff.Next()
}

// wait sleeps or returns false when ctx ends first.
func (d *Drainer) wait(ctx context.Context, dur time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(dur):
		return true
	}
}

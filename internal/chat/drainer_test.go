// Copyright (C) 2026 Techdelight BV

package chat

// §4.4 test 8: the drainer acknowledges everything and answers none. The
// startup discard is pinned from BOTH sides — offset -1 AND the one-second
// hold, because offset alone passes with the steady-state hold, which is
// the startup hang (§4.2). The Drainer type admits no Sender at all: "zero
// sends" is enforced by the shape, not asserted by a counter.

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/techdelight/daedalus/internal/chat/telegram"
)

type updCall struct {
	offset  int64
	timeout time.Duration
	at      time.Time
}

type updResp struct {
	rows []telegram.Update
	err  error
}

// scriptedUpdates feeds one response per call and blocks like a quiet long
// poll once the script runs out, until ctx ends.
type scriptedUpdates struct {
	mu       sync.Mutex
	calls    []updCall
	script   []updResp
	done     chan struct{} // closed when the script is exhausted
	doneOnce sync.Once
}

func newScriptedUpdates(script ...updResp) *scriptedUpdates {
	return &scriptedUpdates{script: script, done: make(chan struct{})}
}

func (s *scriptedUpdates) GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]telegram.Update, error) {
	s.mu.Lock()
	s.calls = append(s.calls, updCall{offset, timeout, time.Now()})
	if len(s.script) == 0 {
		s.mu.Unlock()
		s.doneOnce.Do(func() { close(s.done) })
		<-ctx.Done()
		return nil, ctx.Err()
	}
	next := s.script[0]
	s.script = s.script[1:]
	s.mu.Unlock()
	return next.rows, next.err
}

func msgFrom(updateID, userID int64, text string) telegram.Update {
	return telegram.Update{UpdateID: updateID, Message: &telegram.Message{
		Chat: telegram.Chat{ID: -100777}, From: &telegram.User{ID: userID}, Text: text}}
}

func TestDrainer_AcksEverythingAnswersNone(t *testing.T) {
	rate := fmt.Errorf("telegram: getUpdates: %w",
		&telegram.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 30 * time.Millisecond})
	src := newScriptedUpdates(
		// The startup discard: held chatter from before the start. Its row
		// supplies the offset ONLY — the sender must never be classified.
		updResp{rows: []telegram.Update{msgFrom(8, 999, "pre-start chatter")}},
		// A non-allowlisted sender: the one log line, then ack.
		updResp{rows: []telegram.Update{msgFrom(9, 999, "hello bot")}},
		// An allowlisted sender's ordinary text: silence, still acked.
		updResp{rows: []telegram.Update{msgFrom(10, 111, "ordinary chatter")}},
		// A 429: waited out (its stated RetryAfter), the poll resumes.
		updResp{err: rate},
		// A service row (no message): acked, nothing to say.
		updResp{rows: []telegram.Update{{UpdateID: 11}}},
	)
	info := &bytes.Buffer{}
	d := &Drainer{Source: src, Allowed: func(id int64) bool { return id == 111 },
		Info: info, Backoff: telegram.Backoff{Base: time.Millisecond, Cap: 2 * time.Millisecond}}

	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan error, 1)
	go func() { ran <- d.Run(ctx) }()
	select {
	case <-src.done:
	case <-time.After(5 * time.Second):
		t.Fatal("drainer never exhausted the script")
	}
	cancel()
	if err := <-ran; err != nil {
		t.Fatalf("Run: %v", err)
	}

	src.mu.Lock()
	calls := src.calls
	src.mu.Unlock()
	if len(calls) < 6 {
		t.Fatalf("want ≥6 calls, got %d: %+v", len(calls), calls)
	}
	// The discard, pinned from both sides.
	if calls[0].offset != -1 {
		t.Errorf("first call offset %d, want -1 (the documented discard)", calls[0].offset)
	}
	if calls[0].timeout != time.Second {
		t.Errorf("discard hold %v, want 1s — the steady-state hold is the startup hang", calls[0].timeout)
	}
	// The offset advances past EVERY update: discarded, refused, allowed,
	// and the service row alike.
	wantOffsets := []int64{9, 10, 11, 11, 12}
	for i, want := range wantOffsets {
		if calls[i+1].offset != want {
			t.Errorf("call %d offset %d, want %d", i+1, calls[i+1].offset, want)
		}
	}
	// The 429 was waited out — the poll after it resumed no sooner than the
	// stated RetryAfter.
	if gap := calls[4].at.Sub(calls[3].at); gap < 30*time.Millisecond {
		t.Errorf("the 429's RetryAfter was not waited: %v", gap)
	}
	// One refusal line, exactly — the §4.3 words, naming the allowlist. The
	// discarded pre-start row from the same sender earned NOTHING.
	lines := strings.Count(info.String(), "chat: ignoring message from user")
	if lines != 1 {
		t.Errorf("want exactly one refusal line, got %d in %q", lines, info.String())
	}
	if !strings.Contains(info.String(), "chat: ignoring message from user 999: not on chat-allowlist") {
		t.Errorf("the refusal line is not §4.3's: %q", info.String())
	}
}

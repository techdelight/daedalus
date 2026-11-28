// Copyright (C) 2026 Techdelight BV

package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/techdelight/daedalus/internal/control"
)

// scriptedSource is an EventSource over a fixed slice, honouring the D4
// contract the real store implements: strictly-after since, ascending, limit.
type scriptedSource struct {
	mu     sync.Mutex
	events []control.GlobalEvent
}

func (s *scriptedSource) GlobalEvents(since int64, limit int) ([]control.GlobalEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit == 0 {
		return nil, nil // the contract: explicit zero means zero rows
	}
	var out []control.GlobalEvent
	for _, g := range s.events {
		if g.Seq > since {
			out = append(out, g)
			if limit > 0 && len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (s *scriptedSource) append(g control.GlobalEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, g)
}

func taskEvent(seq int64, kind string, to control.State) control.GlobalEvent {
	g := control.GlobalEvent{TaskID: "T-1", Project: "app"}
	g.Seq = seq
	g.EntityType = "task"
	g.EntityID = "T-1"
	g.Kind = kind
	g.To = to
	return g
}

// runTailer runs t until the output holds wantLines lines (or the deadline),
// then cancels and returns stdout. The tailer's loop is infinite by design,
// so every test drives it this way.
func runTailer(t *testing.T, tl *Tailer, wantLines int) string {
	t.Helper()
	var mu sync.Mutex
	var out strings.Builder
	tl.Out = syncWriter{&mu, &out}
	var info strings.Builder
	tl.Info = syncWriter{&mu, &info}
	tl.Poll = time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tl.Run(ctx) }()
	// Wait for the wanted lines AND the cursor file: the cold start writes the
	// cursor before printing anything, and cancelling before that write would
	// make a zero-line expectation pass vacuously.
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		lines := strings.Count(out.String(), "\n")
		mu.Unlock()
		_, statErr := os.Stat(tl.CursorPath)
		if (lines >= wantLines && statErr == nil) || time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	// Grace: several poll cycles after the condition holds, so "prints
	// nothing" assertions are about behaviour, not about a cancel that
	// outran the first poll.
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	return out.String()
}

type syncWriter struct {
	mu *sync.Mutex
	b  *strings.Builder
}

func (w syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func readCursor(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading cursor: %v", err)
	}
	return strings.TrimSpace(string(raw))
}

// TestNotify_AppliesTheInventoryRule pins the classification against the
// rows the inventory derived it from — including the two cases a naive kind
// table gets wrong: the waiver road into approval_required, and reconcile's
// plain-kind terminal transition.
func TestNotify_AppliesTheInventoryRule(t *testing.T) {
	jobFailed := control.GlobalEvent{TaskID: "T-1", Project: "app"}
	jobFailed.EntityType = "job"
	jobFailed.EntityID = "J-1"
	jobFailed.Kind = control.EventRejection
	jobFailed.To = control.StateFailed

	queueRow := control.GlobalEvent{}
	queueRow.EntityType = "queue"
	queueRow.EntityID = "q-1"
	queueRow.Kind = control.EventGovernance

	cases := []struct {
		name string
		g    control.GlobalEvent
		want bool
	}{
		{"awaiting approval (approval kind)", taskEvent(1, control.EventApproval, control.StateApprovalRequired), true},
		{"awaiting approval via waiver", taskEvent(2, control.EventWaiver, control.StateApprovalRequired), true},
		{"input_required notifies the day its emitter exists", taskEvent(11, control.EventTransition, control.StateInputRequired), true},
		{"expired, same promise", taskEvent(12, control.EventTransition, control.StateExpired), true},
		{"verified", taskEvent(3, control.EventVerification, control.StateVerified), true},
		{"rejected after failed run", taskEvent(4, control.EventRejection, control.StateRejected), true},
		{"reconcile terminal, plain kind", taskEvent(5, control.EventTransition, control.StateFailed), true},
		{"budget refusal", taskEvent(6, control.EventBudget, ""), true},
		{"proposal pending", taskEvent(7, control.EventProposal, ""), true},
		{"dispatch plumbing", taskEvent(8, control.EventTransition, control.StateQueued), false},
		{"candidate is not a human moment", taskEvent(9, control.EventTransition, control.StateCandidate), false},
		{"the job row is the task row's duplicate", jobFailed, false},
		{"queue bookkeeping", queueRow, false},
		{"operator's own approval", taskEvent(10, control.EventApproval, control.StateApproved), false},
	}
	for _, tc := range cases {
		if got := Notify(tc.g); got != tc.want {
			t.Errorf("%s: Notify = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestTailer_ColdStartBeginsAtLatest is D4's initial-value rule: a fresh
// cursor starts at the latest seq, prints nothing for history, and persists
// that position.
func TestTailer_ColdStartBeginsAtLatest(t *testing.T) {
	src := &scriptedSource{}
	for i := int64(1); i <= 3; i++ {
		src.append(taskEvent(i, control.EventTransition, control.StateQueued))
	}
	cursor := filepath.Join(t.TempDir(), "cursor")
	tl := &Tailer{Source: src, CursorPath: cursor}

	out := runTailer(t, tl, 0)
	if out != "" {
		t.Errorf("cold start printed history:\n%s", out)
	}
	if got := readCursor(t, cursor); got != "3" {
		t.Errorf("cursor after cold start = %q, want 3 (the latest seq)", got)
	}
}

// TestTailer_ObservesNewEventsExactlyOnceAndResumes drives the core loop: a
// cursor at seq 1 sees 2 and 3 exactly once, the cursor lands on the last
// seq, and a second run from the persisted cursor re-prints nothing.
func TestTailer_ObservesNewEventsExactlyOnceAndResumes(t *testing.T) {
	src := &scriptedSource{}
	src.append(taskEvent(1, control.EventTransition, control.StateQueued))
	src.append(taskEvent(2, control.EventApproval, control.StateApprovalRequired))
	src.append(taskEvent(3, control.EventVerification, control.StateVerified))

	cursor := filepath.Join(t.TempDir(), "cursor")
	if err := os.WriteFile(cursor, []byte("1\n"), 0o644); err != nil {
		t.Fatalf("seeding cursor: %v", err)
	}
	tl := &Tailer{Source: src, CursorPath: cursor}
	out := runTailer(t, tl, 2)

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("observed %d lines, want 2 (seqs 2 and 3):\n%s", len(lines), out)
	}
	if !strings.HasPrefix(lines[0], "2\tnotify\t") || !strings.HasPrefix(lines[1], "3\tnotify\t") {
		t.Errorf("lines = %q, want seqs 2 and 3 with notify verdicts", lines)
	}
	if got := readCursor(t, cursor); got != "3" {
		t.Errorf("cursor = %q, want 3", got)
	}

	// Restart: resumes, never replays.
	tl2 := &Tailer{Source: src, CursorPath: cursor}
	if out2 := runTailer(t, tl2, 0); out2 != "" {
		t.Errorf("restart replayed:\n%s", out2)
	}

	// And an event arriving after the restart is picked up by the poll.
	src.append(taskEvent(4, control.EventBudget, ""))
	tl3 := &Tailer{Source: src, CursorPath: cursor}
	out3 := runTailer(t, tl3, 1)
	if !strings.HasPrefix(out3, "4\tnotify\t") {
		t.Errorf("post-restart event line = %q, want seq 4 notify", out3)
	}
}

// countingSource wraps scriptedSource and counts reads, so a test can pin
// that the cold-start search is logarithmic rather than a full-log page-through.
type countingSource struct {
	scriptedSource
	calls int
}

func (c *countingSource) GlobalEvents(since int64, limit int) ([]control.GlobalEvent, error) {
	c.calls++
	return c.scriptedSource.GlobalEvents(since, limit)
}

// TestLatestSeq_FindsTheMaxInLogarithmicReads drives the galloping binary
// search directly: the answer must be exact (including on sparse seqs — no
// density assumption), and the read count must stay O(log max), which is the
// whole reason the full-log scan was replaced.
func TestLatestSeq_FindsTheMaxInLogarithmicReads(t *testing.T) {
	cases := []struct {
		name string
		seqs []int64
	}{
		{"empty log", nil},
		{"one event", []int64{1}},
		{"dense", func() []int64 {
			out := make([]int64, 2500)
			for i := range out {
				out[i] = int64(i + 1)
			}
			return out
		}()},
		{"sparse with gaps", []int64{5, 9, 10, 400, 401, 7919}},
	}
	for _, tc := range cases {
		src := &countingSource{}
		var want int64
		for _, s := range tc.seqs {
			src.append(taskEvent(s, control.EventTransition, control.StateQueued))
			want = s
		}
		tl := &Tailer{Source: src}
		got, err := tl.latestSeq(context.Background())
		if err != nil {
			t.Fatalf("%s: latestSeq: %v", tc.name, err)
		}
		if got != want {
			t.Errorf("%s: latestSeq = %d, want %d", tc.name, got, want)
		}
		if src.calls > 40 {
			t.Errorf("%s: latestSeq used %d reads — that is a scan, not a search", tc.name, src.calls)
		}
	}
}

// TestTailer_RefusesACorruptCursor: a present-but-garbled cursor is an error,
// not a cold start — treating corruption as "new install" would silently skip
// everything since the real position.
func TestTailer_RefusesACorruptCursor(t *testing.T) {
	cursor := filepath.Join(t.TempDir(), "cursor")
	if err := os.WriteFile(cursor, []byte("not-a-number\n"), 0o644); err != nil {
		t.Fatalf("seeding cursor: %v", err)
	}
	tl := &Tailer{Source: &scriptedSource{}, CursorPath: cursor, Out: os.Stdout, Info: os.Stderr}
	err := tl.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("Run with corrupt cursor = %v, want an unreadable-cursor error", err)
	}
}

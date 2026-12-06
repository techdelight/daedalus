// Copyright (C) 2026 Techdelight BV

// Package chat is the operator's phone interface to the control plane
// (docs/chat-interface-requirements.md). Phase 1 ships only the notifier's
// foundation: a cursor-tailing loop over the D4 global events read, with the
// notify/ignore classification from docs/chat-events-inventory.md, printed to
// stdout (`daedalus chat --dry-run`). No messenger code exists yet — that is
// Phase 2's boundary, and the tailer is deliberately blind to it.
package chat

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/techdelight/daedalus/internal/control"
)

// EventSource is the ONE control-plane operation the notifier needs — the D4
// global events read. control.TaskAPI satisfies it; tests hand in a script.
// Narrowing to one method here is the package's statement that it holds no
// authority beyond reading the log (requirements R4.2: human socket, nothing
// else).
//
// Limit follows the TaskAPI contract: negative means unlimited, zero means
// zero rows, positive caps the page. The tailer only ever passes positives.
//
// Rows MUST arrive seq-ascending (the store's ListEventsSince guarantees it;
// an implementation of this interface is bound by it too): latestSeq reads
// rows[0] as "the first seq after since", and drain tracks the cursor off the
// last element rather than computing a maximum — out-of-order rows would move
// the cursor backwards with no error anywhere.
type EventSource interface {
	GlobalEvents(sinceSeq int64, limit int) ([]control.GlobalEvent, error)
}

// pageSize bounds one read against the store. The D4 query is a rowid range
// scan, so the bound is about wire payloads, not query cost.
const pageSize = 1000

// DefaultPoll is the tailer's cadence, chosen against the single-connection
// store (Sprint 72 item 6) and recorded here so it is not re-litigated later
// as a mystery: the requirement is "within seconds" of a human-decision
// moment (plan §1), each poll is one bounded rowid range scan that holds the
// store's single connection for microseconds against the seconds a dispatch
// or verification holds it, and when the connection is busy the poll simply
// queues behind it. Two seconds keeps worst-case notification latency at
// roughly the poll itself while adding half a query per second to a
// connection whose real contention is measured in whole operations.
const DefaultPoll = 2 * time.Second

// Notify applies the inventory rule (docs/chat-events-inventory.md): a
// task-entity row entering a human-moment state — whatever its kind, which is
// what catches the waiver road into approval_required and reconcile's
// plain-kind terminal rows — plus every budget and proposal row. The rule is
// derived, not enumerated per emitter, so a new road into an existing moment
// notifies without anyone editing this function.
func Notify(g control.GlobalEvent) bool {
	if g.Kind == control.EventBudget || g.Kind == control.EventProposal {
		return true
	}
	if g.EntityType != "task" {
		// Every job-side moment that matters has a task-side mirror written in
		// the same call (failJobRejectTask, terminate, verification settles
		// both) — notifying task rows only is complete and deduplicated.
		return false
	}
	switch g.To {
	case control.StateApprovalRequired, control.StateInputRequired, control.StateVerified,
		control.StateRejected, control.StateFailed, control.StateExpired:
		// input_required and expired have no emitters today (inventory,
		// "missing moments") — they are in the set NOW so that the day an
		// emitter lands the moment notifies without anyone editing this
		// function, which is the promise the stated rule makes.
		return true
	}
	return false
}

// Tailer follows the global event log through a persisted cursor and writes
// one line per observed event. It is the notifier minus the messenger: Phase
// 2 replaces Out with topic-routed sends and leaves everything else alone.
type Tailer struct {
	Source     EventSource
	CursorPath string
	// Poll is the steady-state cadence; zero means DefaultPoll.
	Poll time.Duration
	// Out receives one line per observed event (the dry-run surface).
	Out io.Writer
	// Deliver, when set, replaces printRow with the live notifier (§4.1's
	// invariant: Phase 2 replaces Out, not the loop) — nil means printRow,
	// which is dry-run unchanged. Loop, cursor posture, pageSize: untouched.
	Deliver func(g control.GlobalEvent)
	// Info receives startup announcements and transient-error notes — kept
	// apart from Out so a drill can assert on observed events alone.
	Info io.Writer
}

// Run tails the log until ctx is cancelled. Delivery is at-least-once with
// Event.Seq dedup available to any consumer (invariant 4): the cursor is
// persisted after each printed row, so a kill can at worst re-print the row
// it died on, and can never skip one — the cursor never moves ahead of what
// was printed.
func (t *Tailer) Run(ctx context.Context) error {
	poll := t.Poll
	if poll <= 0 {
		poll = DefaultPoll
	}
	cur, ok, err := t.loadCursor()
	if err != nil {
		return err
	}
	if !ok {
		// D4's initial-value rule: no cursor file means start from the LATEST
		// seq, never zero — a cold start has no claim to history it never saw,
		// and zero on a mature board would replay everything (and, in Phase 2,
		// materialize a topic for every project that ever emitted an event).
		cur, err = t.latestSeq(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil // interrupted during cold start — nothing persisted, next start redoes it
			}
			return fmt.Errorf("chat: finding the latest seq for a fresh cursor: %w", err)
		}
		if err := t.saveCursor(cur); err != nil {
			return err
		}
		fmt.Fprintf(t.Info, "chat: no cursor file; starting at the latest seq (%d), not zero (plan D4)\n", cur)
	}
	for {
		cur, err = t.drain(ctx, cur)
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}

// drain reads pages until the log is caught up or ctx ends, printing and
// persisting as it goes. A read error is transient by assumption — the
// daemon restarting is a pause, not a loss (requirement N2) — so it is noted
// on Info and retried on the next poll with the cursor unmoved.
func (t *Tailer) drain(ctx context.Context, cur int64) (int64, error) {
	for {
		events, err := t.Source.GlobalEvents(cur, pageSize)
		if err != nil {
			fmt.Fprintf(t.Info, "chat: reading events after seq %d: %v (will retry)\n", cur, err)
			return cur, nil
		}
		for _, g := range events {
			select {
			case <-ctx.Done():
				return cur, nil
			default:
			}
			if t.Deliver != nil {
				t.Deliver(g)
			} else {
				t.printRow(g)
			}
			cur = g.Seq
			// Persisting after EVERY row is a recorded trade, not an accident:
			// R1.2's at-least-once-with-seq-dedup would permit saving once per
			// page (same never-skip property, far fewer file operations), at
			// the price of up to pageSize duplicate rows after a kill. Phase 1
			// buys minimal duplicates with a temp-file-plus-rename per event;
			// if backlog-drain throughput ever matters, per-page is the lever,
			// and the drill's exactly-once assertion is what has to be renegotiated.
			if err := t.saveCursor(cur); err != nil {
				return cur, err
			}
		}
		if len(events) < pageSize {
			return cur, nil
		}
	}
}

// printRow writes the dry-run line: tab-separated, seq first, so a drill can
// assert exactly-once by the first column. Fields are named by the renderer
// (R4.6's allowlist habit, applied early): seq, verdict, kind, entity,
// to-state, owning task, owning project, note.
func (t *Tailer) printRow(g control.GlobalEvent) {
	verdict := "ignore"
	if Notify(g) {
		verdict = "notify"
	}
	note := strings.ReplaceAll(g.Note, "\t", " ")
	fmt.Fprintf(t.Out, "%d\t%s\t%s\t%s:%s\t%s\t%s\t%s\t%s\n",
		g.Seq, verdict, g.Kind, g.EntityType, g.EntityID, g.To, g.TaskID, g.Project, note)
}

// latestSeq delegates to LatestSeq — kept as a method so Run reads naturally.
func (t *Tailer) latestSeq(ctx context.Context) (int64, error) {
	return LatestSeq(ctx, t.Source)
}

// LatestSeq finds max(seq) without reading the log: a galloping probe then a
// binary search over `since` with limit=1 — O(log max) single-row reads, each
// one index seek against the store, instead of paging the whole history.
// That matters twice over on a cold start: it runs against the store's single
// connection (the one DefaultPoll's budget reasons about), and the cold-start
// path is also the post-state-loss path (D5) — exactly when an operator is
// watching. Nothing here is observed as output, so D4's never-replay holds.
//
// Package-level and EXPORTED because it is the one implementation of "what
// does a fresh cursor say": the dry-run tailer's cold start uses it, and in
// live mode Topics.Start uses it to birth the cursor (design §3.1/§3.2).
func LatestSeq(ctx context.Context, source EventSource) (int64, error) {
	// probe returns the first seq strictly after s, or 0 if none exists.
	probe := func(s int64) (int64, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		rows, err := source.GlobalEvents(s, 1)
		if err != nil || len(rows) == 0 {
			return 0, err
		}
		return rows[0].Seq, nil
	}
	known, err := probe(0)
	if err != nil || known == 0 {
		return 0, err // empty log, or error
	}
	// Gallop: double the jump until a window with no rows past it is found.
	gap := int64(1)
	for {
		next, err := probe(known + gap)
		if err != nil {
			return 0, err
		}
		if next == 0 {
			break // max is in [known, known+gap] — known itself is a real seq
		}
		known, gap = next, gap*2
	}
	// Binary search [known, known+gap]: the interval is CLOSED on the left —
	// max can be known itself (a one-row log gallops once, probes empty, and
	// the answer is the row it started on) — which is why lo begins at a real
	// seq. No row exists past hi.
	lo, hi := known, known+gap
	for lo < hi {
		mid := (lo + hi) / 2 // lo <= mid < hi
		next, err := probe(mid)
		if err != nil {
			return 0, err
		}
		if next == 0 {
			hi = mid
		} else {
			lo = next
		}
	}
	return lo, nil
}

// loadCursor reads the persisted cursor. (value, false, nil) means no cursor
// file — the cold-start state D4's initial-value rule exists for. A present
// but unreadable file is an error, not a cold start: treating corruption as
// "new install" is exactly the misreading D5 warns about one file over.
func (t *Tailer) loadCursor() (int64, bool, error) {
	raw, err := os.ReadFile(t.CursorPath)
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("chat: reading cursor %s: %w", t.CursorPath, err)
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("chat: cursor %s is unreadable (%q): %w — refusing to guess; "+
			"remove the file to restart from the latest seq", t.CursorPath, strings.TrimSpace(string(raw)), err)
	}
	return v, true, nil
}

// saveCursor persists the cursor atomically — shared with Topics.Start,
// which births the cursor in live mode.
func (t *Tailer) saveCursor(seq int64) error {
	return writeCursorFile(t.CursorPath, seq)
}

// writeCursorFile persists a cursor atomically (temp + rename), so a kill
// mid-write leaves the previous cursor rather than a torn file. One writer
// implementation for the two writers (tailer cold start in dry-run,
// Topics.Start in live mode).
func writeCursorFile(path string, seq int64) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("chat: creating cursor dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".cursor-*")
	if err != nil {
		return fmt.Errorf("chat: writing cursor: %w", err)
	}
	if _, err := tmp.WriteString(strconv.FormatInt(seq, 10) + "\n"); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing cursor: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing cursor: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing cursor: %w", err)
	}
	return nil
}

// Copyright (C) 2026 Techdelight BV

package chat

// M3 of Phase 2 (chat-phase2-design.md §4): the live notifier. The renderer
// builds R1.3 messages from NAMED fields only (R4.6); the Notifier routes
// them per R5.1 — the project travels as the topic, never as text; the
// digest collapses a backlog to one General message. The still-waiting line
// has two delivery sites with two failure postures (§4.2): the digest here
// (backlog trigger, cursor-unmoved re-digest) and Topics.Start (gap-boot
// trigger, announce-window re-fire) — stillWaitingLine is the one
// implementation of the words both sites send.

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/techdelight/daedalus/internal/control"
)

// The two placeholders, verbatim to §4.3 — the same shape at both reads
// (objective lookup, pending-approvals read), for the renderer's reason: a
// daemon hiccup degrades the message, never the delivery.
const (
	objectivePlaceholder    = "objective: (unavailable: the control plane did not answer — open the Ledger)"
	stillWaitingPlaceholder = "still waiting: (unavailable — the control plane did not answer; open the Ledger)"
)

// TaskLookup fetches the one read the renderer needs beyond the event row:
// the objective (R1.3). control.TaskAPI's TaskStatus satisfies it.
type TaskLookup func(id string) (control.StatusView, error)

// PendingReader is §4.2's authoritative read — "what needs you NOW" — shared
// by the digest and Topics.Start's gap-boot line. The wiring closes it over
// control.TaskAPI.PendingApprovals.
type PendingReader func(ctx context.Context) ([]control.Task, error)

// ask renders the §4.3 "what is being asked" sentence for a human-moment
// state. The <id> in the approval form is substituted — the sentence is a
// command the operator copies, not a template they fill in.
func ask(to control.State, id string) (string, bool) {
	switch to {
	case control.StateApprovalRequired:
		return fmt.Sprintf("approve or reject — daedalus task approve %s / daedalus task reject %s", id, id), true
	case control.StateInputRequired:
		return "the task is waiting on input from you", true
	case control.StateVerified:
		return "nothing — done and verified; integrate when ready", true
	case control.StateRejected:
		return "nothing — rejected; the note above says why", true
	case control.StateFailed:
		return "nothing — it failed; retry or replan from the Ledger", true
	case control.StateExpired:
		return "nothing — the approval window lapsed; re-approve from the Ledger", true
	}
	return "", false
}

// RenderEvent builds the message for one notify row from named fields only
// (R4.6): id, state, objective, note, ask — the PROJECT STRING APPEARS
// NOWHERE, it travels as the topic (R5.1; a test pins the absence). Absent
// fields drop their line rather than render empty; a failed lookup renders
// the stated placeholder and still notifies (§4.2).
func RenderEvent(g control.GlobalEvent, look TaskLookup) string {
	if g.Kind == control.EventBudget || g.Kind == control.EventProposal {
		return kindForm(g)
	}
	lines := []string{fmt.Sprintf("%s: %s", g.TaskID, g.To)}
	if look != nil && g.TaskID != "" {
		sv, err := look(g.TaskID)
		switch {
		case err != nil:
			lines = append(lines, objectivePlaceholder)
		case sv.Task.Objective != "":
			lines = append(lines, "objective: "+sv.Task.Objective)
		}
	}
	// The note renders when present — rejected's ask says "the note above
	// says why", and an ask that references a line the message dropped
	// would be pointing at nothing.
	if g.Note != "" {
		lines = append(lines, "note: "+g.Note)
	}
	if a, ok := ask(g.To, g.TaskID); ok {
		lines = append(lines, "ask: "+a)
	}
	return strings.Join(lines, "\n")
}

// kindForm renders budget and proposal rows (kind-selected, not
// state-selected): `<kind>: <note>`, with the task line prefixed when the
// row carries a task id. These rows carry no to-state (they are decisions
// logged against a task, not transitions), so the prefix is the id alone.
func kindForm(g control.GlobalEvent) string {
	line := g.Kind + ": " + g.Note
	if g.TaskID == "" {
		return line
	}
	head := g.TaskID
	if g.To != "" {
		head = fmt.Sprintf("%s: %s", g.TaskID, g.To)
	}
	return head + "\n" + line
}

// Notifier is the live replacement for the tailer's Out (§4.1): Deliver
// renders and routes one event. It is handed to the tailer as the Deliver
// field, so the loop, cursor posture and pageSize stay Phase 1's.
type Notifier struct {
	Topics *Topics
	Lookup TaskLookup
	// Info receives the one line a failed send earns — §3.4 step 4's
	// documented Phase 2 gap: the cursor advances (the tailer's business),
	// the next row delivers, and the drop is stated rather than silent.
	Info io.Writer
}

// Deliver applies the inventory verdict, renders, and routes: a row with a
// project lands in that project's topic (created on first use — M2's seam
// doing the work); a row with none lands in General (R5.1). Ignore-verdict
// rows do nothing and perform no lookup.
func (n *Notifier) Deliver(ctx context.Context, g control.GlobalEvent) {
	if !Notify(g) {
		return
	}
	text := RenderEvent(g, n.Lookup)
	var err error
	if g.Project != "" {
		err = n.Topics.Send(ctx, g.Project, text)
	} else {
		err = n.Topics.SendGeneral(ctx, text)
	}
	if err != nil && n.Info != nil {
		fmt.Fprintf(n.Info, "chat: delivering event %d: %v (dropped — the documented Phase 2 gap, design §3.4 step 4)\n", g.Seq, err)
	}
}

// RunDigest scans the backlog between the cursor and the log's head
// (§4.2). A backlog with notify rows collapses to ONE General message —
// counts per project in first-seen order, queue last, plus the
// still-waiting line from one PendingReader call — sent BEFORE the cursor
// is persisted at the backlog's end: a failed send is fatal with the
// cursor UNMOVED, so the next start re-digests (at-least-once for the
// backlog trigger; the duplicate names itself as a catch-up by its own
// form). A backlog of only ignore rows advances the cursor silently —
// nothing notify-worthy was missed, so there is no digest and no read. An
// empty backlog does nothing at all. The gap-boot still-waiting line is
// NOT this function's: it is Start's speech (§4.2), sent in the announce
// window — by the time the digest runs on a gap boot, the backlog is empty
// by construction and this function returns without reading anything.
func RunDigest(ctx context.Context, src EventSource, topics *Topics, pending PendingReader, cursorPath string) error {
	t := &Tailer{CursorPath: cursorPath}
	cur, ok, err := t.loadCursor()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("chat: digest before a cursor exists — Topics.Start births the cursor and must run first (design §4.2 wiring order)")
	}

	type projCount struct {
		name string
		n    int
	}
	var counts []projCount
	index := map[string]int{}
	total := 0
	queue := 0
	end := cur
	for {
		events, err := src.GlobalEvents(end, pageSize)
		if err != nil {
			return fmt.Errorf("chat: reading the backlog for the digest: %w", err)
		}
		for _, g := range events {
			end = g.Seq
			if !Notify(g) {
				continue
			}
			total++
			if g.Project == "" {
				queue++
				continue
			}
			i, seen := index[g.Project]
			if !seen {
				index[g.Project] = len(counts)
				counts = append(counts, projCount{name: g.Project, n: 1})
				continue
			}
			counts[i].n++
		}
		if len(events) < pageSize {
			break
		}
	}
	if end == cur {
		return nil // empty backlog: no digest, no read, no cursor write
	}
	if total == 0 {
		// Ignore rows only: nothing was missed in the notify sense, so no
		// message and no read — but the cursor still advances, or every
		// restart rescans the same settled rows.
		return writeCursorFile(cursorPath, end)
	}

	parts := make([]string, 0, len(counts)+1)
	for _, c := range counts {
		parts = append(parts, fmt.Sprintf("%s %d", c.name, c.n))
	}
	if queue > 0 {
		parts = append(parts, fmt.Sprintf("queue %d", queue))
	}
	lines := []string{fmt.Sprintf("while disconnected: %d notification(s) — %s", total, strings.Join(parts, ", "))}
	tasks, rerr := pending(ctx)
	switch {
	case rerr != nil:
		lines = append(lines, stillWaitingPlaceholder) // degrade, never refuse (§4.2)
	case len(tasks) > 0:
		lines = append(lines, stillWaitingLine(tasks))
	}
	if err := topics.SendGeneral(ctx, strings.Join(lines, "\n")); err != nil {
		return fmt.Errorf("chat: sending the digest (cursor unmoved; the next start re-digests): %w", err)
	}
	return writeCursorFile(cursorPath, end)
}

// stillWaitingLine renders §4.3's form — one implementation for its two
// delivery sites, so the operator learns one shape.
func stillWaitingLine(tasks []control.Task) string {
	ids := make([]string, len(tasks))
	for i, tk := range tasks {
		ids[i] = tk.ID
	}
	return "still waiting: " + strings.Join(ids, ", ")
}

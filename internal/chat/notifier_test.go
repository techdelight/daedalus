// Copyright (C) 2026 Techdelight BV

package chat

// The M3 test plan of chat-phase2-design.md §4.4, tests 1–7, written
// RED-FIRST: the renderer table over the notify-set, the degraded lookup,
// R5.1 routing, the backlog-trigger digest with the still-waiting read, the
// digest's failure ordering, the live sequence in five fixtures (the
// gap-boot line in the announce window, its failure half, the silent case,
// the cursor-loss row, and row 2's zero-call silence), and the documented
// send-failure gap. Scripted Sender, scripted EventSource, scripted
// TaskLookup; real temp files.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/techdelight/daedalus/internal/control"
)

// markerProject is a string that must NEVER appear in rendered text: R5.1
// says the project travels as the topic, and R4.6's named-fields rule is
// what keeps it out. Distinctive on purpose, so a contains() cannot miss.
const markerProject = "PROJECT-STRING-MUST-NOT-RENDER"

func taskRow(seq int64, id string, to control.State, note string) control.GlobalEvent {
	return control.GlobalEvent{
		Event:   control.Event{Seq: seq, EntityType: "task", EntityID: id, Kind: control.EventTransition, To: to, Note: note},
		TaskID:  id,
		Project: markerProject,
	}
}

func lookupReturning(objective string) TaskLookup {
	return func(id string) (control.StatusView, error) {
		return control.StatusView{Task: control.Task{ID: id, Objective: objective}}, nil
	}
}

// Test 1 — the renderer table: id, objective, state and the §4.3 ask
// verbatim; budget/proposal in their kind-form; the project string nowhere.
func TestRenderEvent_TableOverTheNotifySet(t *testing.T) {
	asks := map[control.State]string{
		control.StateApprovalRequired: "approve or reject — daedalus task approve T-9 / daedalus task reject T-9",
		control.StateInputRequired:    "the task is waiting on input from you",
		control.StateVerified:         "nothing — done and verified; integrate when ready",
		control.StateRejected:         "nothing — rejected; the note above says why",
		control.StateFailed:           "nothing — it failed; retry or replan from the Ledger",
		control.StateExpired:          "nothing — the approval window lapsed; re-approve from the Ledger",
	}
	for state, wantAsk := range asks {
		g := taskRow(1, "T-9", state, "because of reasons")
		got := RenderEvent(g, lookupReturning("ship the thing"))
		wantLines := []string{
			"T-9: " + string(state),
			"objective: ship the thing",
			"note: because of reasons",
			"ask: " + wantAsk,
		}
		if got != strings.Join(wantLines, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", state, got, strings.Join(wantLines, "\n"))
		}
		if strings.Contains(got, markerProject) {
			t.Errorf("%s: the project string rendered — R5.1 says it travels as the topic only", state)
		}
	}

	t.Run("absent fields drop their line", func(t *testing.T) {
		g := taskRow(2, "T-9", control.StateVerified, "")
		got := RenderEvent(g, lookupReturning(""))
		want := "T-9: verified\nask: nothing — done and verified; integrate when ready"
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	})

	t.Run("budget renders its kind-form with the task line prefixed", func(t *testing.T) {
		g := control.GlobalEvent{
			Event:   control.Event{Seq: 3, EntityType: "task", EntityID: "T-9", Kind: control.EventBudget, Note: "attempts spent, 3 of 3"},
			TaskID:  "T-9",
			Project: markerProject,
		}
		got := RenderEvent(g, lookupReturning("irrelevant"))
		if got != "T-9\nbudget: attempts spent, 3 of 3" {
			t.Errorf("budget form: got %q", got)
		}
	})

	t.Run("proposal with no task id is the bare kind-form", func(t *testing.T) {
		g := control.GlobalEvent{Event: control.Event{Seq: 4, EntityType: "project", EntityID: "p", Kind: control.EventProposal, Note: "adopt the thing"}}
		if got := RenderEvent(g, nil); got != "proposal: adopt the thing" {
			t.Errorf("proposal form: got %q", got)
		}
	})
}

// Test 2 — a failed lookup degrades the message, never the delivery: the
// §4.3 placeholder on the objective line, and the send still happens.
func TestDeliver_LookupFailureDegradesAndStillDelivers(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	topics := startedTopics(t, dir, s)
	n := &Notifier{
		Topics: topics,
		Lookup: func(string) (control.StatusView, error) { return control.StatusView{}, errors.New("daemon hiccup") },
	}
	n.Deliver(context.Background(), taskRow(1, "T-2", control.StateApprovalRequired, ""))
	if len(s.sends) != 1 {
		t.Fatalf("want 1 send, got %d", len(s.sends))
	}
	if !strings.Contains(s.sends[0].text, objectivePlaceholder) {
		t.Errorf("message lacks the placeholder: %q", s.sends[0].text)
	}
}

// Test 3 — routing per R5.1: a project row lands in that project's topic
// (created on first use, M2's seam doing the work); a no-project row lands
// in General; an ignore row delivers nothing and performs no lookup.
func TestDeliver_RoutesPerR51(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	topics := startedTopics(t, dir, s)
	lookups := 0
	n := &Notifier{Topics: topics, Lookup: func(id string) (control.StatusView, error) {
		lookups++
		return control.StatusView{Task: control.Task{ID: id, Objective: "o"}}, nil
	}}
	ctx := context.Background()

	n.Deliver(ctx, taskRow(1, "T-1", control.StateVerified, ""))
	if len(s.created) != 1 || s.created[0] != markerProject {
		t.Fatalf("project topic not created on first send: %v", s.created)
	}
	if len(s.sends) != 1 || s.sends[0].threadID == 0 {
		t.Fatalf("project row did not land in its topic: %+v", s.sends)
	}

	queueRow := control.GlobalEvent{Event: control.Event{Seq: 2, EntityType: "task", EntityID: "T-4", Kind: control.EventBudget, Note: "n"}, TaskID: "T-4"}
	n.Deliver(ctx, queueRow)
	if len(s.sends) != 2 || s.sends[1].threadID != 0 {
		t.Fatalf("no-project row did not land in General: %+v", s.sends)
	}

	before := len(s.sends)
	lookupsBefore := lookups
	ignore := control.GlobalEvent{Event: control.Event{Seq: 3, EntityType: "task", EntityID: "T-1", Kind: control.EventTransition, To: control.State("running")}, TaskID: "T-1", Project: markerProject}
	n.Deliver(ctx, ignore)
	if len(s.sends) != before || lookups != lookupsBefore {
		t.Fatalf("ignore row delivered or looked up: sends %d→%d lookups %d→%d", before, len(s.sends), lookupsBefore, lookups)
	}
}

// Test 4 — the digest, backlog trigger: one General message, counts in
// first-seen order with queue last, the still-waiting line from the READ
// (not the scan), the anti-noise zero-call pin, and the degraded read.
func TestRunDigest_BacklogTrigger(t *testing.T) {
	ctx := context.Background()

	t.Run("collapses to one message with the read's answer", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		topics := startedTopics(t, dir, s)
		writeCursor(t, dir, 10)
		src := &scriptedSource{events: []control.GlobalEvent{
			prjRow(11, "alpha", control.StateApprovalRequired),
			prjRow(12, "beta", control.StateVerified),
			{Event: control.Event{Seq: 13, EntityType: "task", EntityID: "T-5", Kind: control.EventTransition, To: control.State("running")}, TaskID: "T-5", Project: "alpha"}, // ignore row
			prjRow(14, "alpha", control.StateRejected),
			{Event: control.Event{Seq: 15, EntityType: "task", EntityID: "T-6", Kind: control.EventBudget, Note: "n"}, TaskID: "T-6"}, // queue row
		}}
		// T-7 is pending from BEFORE the cursor — no backlog rows at all: the
		// derivation's blind spot, which only the read can name. T-5 settled
		// inside the backlog and the read no longer returns it.
		reads := 0
		pending := func(context.Context) ([]control.Task, error) {
			reads++
			return []control.Task{{ID: "T-7"}}, nil
		}
		if err := RunDigest(ctx, src, topics, pending, filepath.Join(dir, "cursor")); err != nil {
			t.Fatalf("RunDigest: %v", err)
		}
		if len(s.sends) != 1 || s.sends[0].threadID != 0 {
			t.Fatalf("want exactly one General send, got %+v", s.sends)
		}
		want := "while disconnected: 4 notification(s) — alpha 2, beta 1, queue 1\nstill waiting: T-7"
		if s.sends[0].text != want {
			t.Errorf("digest:\n got %q\nwant %q", s.sends[0].text, want)
		}
		if len(s.created) != 0 {
			t.Errorf("digest created topics: %v", s.created)
		}
		if reads != 1 {
			t.Errorf("want exactly one PendingApprovals read, got %d", reads)
		}
		if got := cursorSeq(t, dir); got != 15 {
			t.Errorf("cursor at %d, want the backlog's end 15", got)
		}
	})

	t.Run("ordinary restart with empty backlog: no message, the read never called", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		topics := startedTopics(t, dir, s)
		writeCursor(t, dir, 10)
		reads := 0
		pending := func(context.Context) ([]control.Task, error) {
			reads++
			return []control.Task{{ID: "T-7"}}, nil
		}
		if err := RunDigest(ctx, &scriptedSource{}, topics, pending, filepath.Join(dir, "cursor")); err != nil {
			t.Fatalf("RunDigest: %v", err)
		}
		if len(s.sends) != 0 || reads != 0 {
			t.Errorf("anti-noise broken: sends %d, reads %d — want zero of both", len(s.sends), reads)
		}
	})

	t.Run("a failed read degrades: counts plus the placeholder, startup proceeds", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		topics := startedTopics(t, dir, s)
		writeCursor(t, dir, 10)
		src := &scriptedSource{events: []control.GlobalEvent{prjRow(11, "alpha", control.StateVerified)}}
		pending := func(context.Context) ([]control.Task, error) { return nil, errors.New("hiccup") }
		if err := RunDigest(ctx, src, topics, pending, filepath.Join(dir, "cursor")); err != nil {
			t.Fatalf("a failed read must not fail startup: %v", err)
		}
		want := "while disconnected: 1 notification(s) — alpha 1\n" + stillWaitingPlaceholder
		if len(s.sends) != 1 || s.sends[0].text != want {
			t.Errorf("degraded digest: got %+v want %q", s.sends, want)
		}
	})
}

// Test 5 — digest ordering from the failure side: a failing send fails
// startup with the cursor UNMOVED; the next start re-digests. At-least-once
// for the backlog trigger (the gap trigger's is test 6's failure fixture).
func TestRunDigest_FailedSendLeavesCursorUnmoved(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := &scriptedSender{sendErrs: []error{errors.New("telegram down")}}
	topics := startedTopics(t, dir, s)
	writeCursor(t, dir, 10)
	src := &scriptedSource{events: []control.GlobalEvent{prjRow(11, "alpha", control.StateVerified)}}
	pending := func(context.Context) ([]control.Task, error) { return nil, nil }

	if err := RunDigest(ctx, src, topics, pending, filepath.Join(dir, "cursor")); err == nil {
		t.Fatal("a failed digest send must fail startup")
	}
	if got := cursorSeq(t, dir); got != 10 {
		t.Fatalf("cursor moved to %d on a failed digest — the backlog is lost", got)
	}
	// The next start re-digests: nothing was lost, merely repeated.
	if err := RunDigest(ctx, src, topics, pending, filepath.Join(dir, "cursor")); err != nil {
		t.Fatalf("re-digest: %v", err)
	}
	if len(s.sends) != 1 || !strings.Contains(s.sends[0].text, "alpha 1") {
		t.Fatalf("re-digest did not deliver: %+v", s.sends)
	}
	if got := cursorSeq(t, dir); got != 11 {
		t.Errorf("cursor at %d after re-digest, want 11", got)
	}
}

// Test 6 — the live sequence (§3.5 test 5b extended to the full wiring),
// five fixtures: the gap-boot line in the announce window, its failure
// half, the silent case, the cursor-loss row, and row 2's silence.
func TestLiveSequence(t *testing.T) {
	ctx := context.Background()
	pendingT3 := func(context.Context) ([]control.Task, error) {
		return []control.Task{{ID: "T-3"}}, nil
	}

	t.Run("cold start with an approval pending", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		src := &scriptedSource{events: []control.GlobalEvent{prjRow(5, "alpha", control.StateVerified)}}
		topics := liveTopics(t, dir, s, src, pendingT3)

		if err := topics.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		// The announcement, then the line, both in General, in that order.
		wantSends := []string{NoticeColdStart, "still waiting: T-3"}
		assertGeneralSends(t, s, wantSends)
		// No digest: the cursor was born at the latest seq, the backlog is
		// empty by construction.
		if err := RunDigest(ctx, src, topics, pendingT3, filepath.Join(dir, "cursor")); err != nil {
			t.Fatalf("RunDigest: %v", err)
		}
		assertGeneralSends(t, s, wantSends) // unchanged: no third send
		// The tailer finds the cursor and performs no cold start of its own;
		// a notify event then lands in its project's topic.
		info := &bytes.Buffer{}
		n := &Notifier{Topics: topics, Lookup: lookupReturning("o"), Info: info}
		tailer := &Tailer{Source: src, CursorPath: filepath.Join(dir, "cursor"), Info: info,
			Deliver: func(g control.GlobalEvent) { n.Deliver(ctx, g) }}
		src.append(prjRow(6, "alpha", control.StateApprovalRequired))
		cur, _, err := tailer.loadCursor()
		if err != nil {
			t.Fatalf("loadCursor: %v", err)
		}
		if cur != 5 {
			t.Fatalf("tailer found cursor %d, want the born 5 — a cold start of its own?", cur)
		}
		if _, err := tailer.drain(ctx, cur); err != nil {
			t.Fatalf("drain: %v", err)
		}
		if len(s.created) != 1 || s.created[0] != "alpha" {
			t.Fatalf("notify event did not create its project topic: %v", s.created)
		}
		last := s.sends[len(s.sends)-1]
		if last.threadID == 0 || !strings.Contains(last.text, "T-6: approval_required") {
			t.Fatalf("notify event did not land in the topic: %+v", last)
		}
	})

	t.Run("failure half: the line's send fails, nothing is born, the restart re-fires", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{sendErrs: []error{nil, errors.New("telegram blinked")}}
		src := &scriptedSource{events: []control.GlobalEvent{prjRow(5, "alpha", control.StateVerified)}}
		topics := liveTopics(t, dir, s, src, pendingT3)

		if err := topics.Start(ctx); err == nil {
			t.Fatal("Start must fail when the still-waiting send fails")
		}
		if _, err := os.Stat(filepath.Join(dir, "cursor")); !os.IsNotExist(err) {
			t.Fatal("cursor born despite the failed line — the gap evidence is consumed")
		}
		if _, err := os.Stat(filepath.Join(dir, "registry.json")); !os.IsNotExist(err) {
			t.Fatal("registry born despite the failed line")
		}
		// The restart classifies the same gap and re-fires both.
		s2 := &scriptedSender{}
		topics2 := liveTopics(t, dir, s2, src, pendingT3)
		if err := topics2.Start(ctx); err != nil {
			t.Fatalf("restart: %v", err)
		}
		assertGeneralSends(t, s2, []string{NoticeColdStart, "still waiting: T-3"})
	})

	t.Run("nothing pending: the announcement alone, silence from the empty read", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		src := &scriptedSource{}
		topics := liveTopics(t, dir, s, src, func(context.Context) ([]control.Task, error) { return nil, nil })
		if err := topics.Start(ctx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		assertGeneralSends(t, s, []string{NoticeColdStart})
	})

	t.Run("the cursor-loss row: notice, line, cursor born after both, registry untouched", func(t *testing.T) {
		dir := t.TempDir()
		regPath := filepath.Join(dir, "registry.json")
		regBytes := []byte(`{"bornInLoss":false,"topics":{"alpha":7}}`)
		if err := os.WriteFile(regPath, regBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		src := &scriptedSource{events: []control.GlobalEvent{prjRow(9, "alpha", control.StateVerified)}}

		// Failure half first: the line fails, the cursor stays unborn, the
		// registry is byte-identical and UNRENAMED, and the next start
		// classifies cursor loss again — never registry loss.
		s := &scriptedSender{sendErrs: []error{nil, errors.New("blink")}}
		topics := liveTopics(t, dir, s, src, pendingT3)
		if err := topics.Start(ctx); err == nil {
			t.Fatal("Start must fail when the line fails")
		}
		if _, err := os.Stat(filepath.Join(dir, "cursor")); !os.IsNotExist(err) {
			t.Fatal("cursor born despite the failed line")
		}
		after, err := os.ReadFile(regPath)
		if err != nil || !bytes.Equal(after, regBytes) {
			t.Fatalf("registry touched on the failure path: %v %q", err, after)
		}
		if asides, _ := filepath.Glob(regPath + ".corrupt*"); len(asides) != 0 {
			t.Fatalf("registry renamed aside on the failure path: %v", asides)
		}

		s2 := &scriptedSender{}
		topics2 := liveTopics(t, dir, s2, src, pendingT3)
		if err := topics2.Start(ctx); err != nil {
			t.Fatalf("restart: %v", err)
		}
		assertGeneralSends(t, s2, []string{NoticeCursorLost, "still waiting: T-3"})
		if _, err := os.Stat(filepath.Join(dir, "cursor")); err != nil {
			t.Fatal("cursor not born after the delivered line")
		}
		if after, _ := os.ReadFile(regPath); !bytes.Equal(after, regBytes) {
			t.Fatalf("registry rewritten on the cursor-loss row: %q", after)
		}
	})

	t.Run("row 2's silence: loss-mode, no line, the seam called zero times", func(t *testing.T) {
		for name, corrupt := range map[string]bool{"registry absent": false, "registry unreadable (rename-aside)": true} {
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				writeCursor(t, dir, 42)
				if corrupt {
					if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte("{not json"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				s := &scriptedSender{}
				calls := 0
				topics := liveTopics(t, dir, s, &scriptedSource{}, func(context.Context) ([]control.Task, error) {
					calls++
					return []control.Task{{ID: "T-3"}}, nil
				})
				if err := topics.Start(ctx); err != nil {
					t.Fatalf("Start: %v", err)
				}
				if len(s.sends) != 0 {
					t.Fatalf("row 2 sent %+v — false catch-up noise on a proven-continuity boot", s.sends)
				}
				if calls != 0 {
					t.Fatalf("the seam was read %d times on row 2 — 'reads only in its two gap rows' broken", calls)
				}
				if !topics.bornInLoss {
					t.Fatal("loss-mode not entered")
				}
			})
		}
	})
}

// Test 7 — a failed send is the documented gap: one Info line, the cursor
// still advances, the next row delivers (§3.4 step 4 kept a decision).
func TestDeliver_SendFailureIsTheDocumentedGap(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// First topic create succeeds; the SEND into it fails; the next row's
	// send succeeds.
	s := &scriptedSender{sendErrs: []error{errors.New("telegram blinked")}}
	topics := startedTopics(t, dir, s)
	info := &bytes.Buffer{}
	n := &Notifier{Topics: topics, Lookup: lookupReturning("o"), Info: info}
	tailer := &Tailer{Source: &scriptedSource{events: []control.GlobalEvent{
		prjRow(1, "alpha", control.StateVerified),
		prjRow(2, "alpha", control.StateRejected),
	}}, CursorPath: filepath.Join(dir, "cursor"), Info: info,
		Deliver: func(g control.GlobalEvent) { n.Deliver(ctx, g) }}

	cur, err := tailer.drain(ctx, 0)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if cur != 2 {
		t.Fatalf("cursor at %d — a failed send must not stall the loop", cur)
	}
	if !strings.Contains(info.String(), "chat: delivering event 1:") {
		t.Errorf("the gap earned no Info line: %q", info.String())
	}
	if len(s.sends) != 1 || !strings.Contains(s.sends[0].text, "T-2: rejected") {
		t.Fatalf("the next row did not deliver: %+v", s.sends)
	}
}

// --- helpers ---------------------------------------------------------------

// prjRow is a notify-worthy task row in the named project.
func prjRow(seq int64, project string, to control.State) control.GlobalEvent {
	id := "T-" + string(rune('0'+seq%10))
	return control.GlobalEvent{
		Event:   control.Event{Seq: seq, EntityType: "task", EntityID: id, Kind: control.EventTransition, To: to},
		TaskID:  id,
		Project: project,
	}
}

// startedTopics is a Topics in the normal row: registry and cursor both
// present, Start already run, no gap to announce.
func startedTopics(t *testing.T, dir string, s *scriptedSender) *Topics {
	t.Helper()
	writeCursor(t, dir, 0)
	if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte(`{"bornInLoss":false,"topics":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	topics := &Topics{Group: 777, RegistryPath: filepath.Join(dir, "registry.json"),
		CursorPath: filepath.Join(dir, "cursor"), Sender: s,
		LatestSeq: func(context.Context) (int64, error) { return 0, nil }}
	if err := topics.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(s.sends) != 0 {
		t.Fatalf("the normal row announced: %+v", s.sends)
	}
	return topics
}

// liveTopics wires Topics the way runLiveChat does: LatestSeq over the
// scripted source, the pending-approvals seam live.
func liveTopics(t *testing.T, dir string, s *scriptedSender, src *scriptedSource, pending PendingReader) *Topics {
	t.Helper()
	return &Topics{Group: 777, RegistryPath: filepath.Join(dir, "registry.json"),
		CursorPath: filepath.Join(dir, "cursor"), Sender: s,
		LatestSeq:        func(ctx context.Context) (int64, error) { return LatestSeq(ctx, src) },
		PendingApprovals: pending}
}

func assertGeneralSends(t *testing.T, s *scriptedSender, want []string) {
	t.Helper()
	if len(s.sends) != len(want) {
		t.Fatalf("sends: got %d (%+v), want %d (%v)", len(s.sends), s.sends, len(want), want)
	}
	for i, w := range want {
		if s.sends[i].threadID != 0 || s.sends[i].text != w {
			t.Fatalf("send %d: got thread %d %q, want General %q", i, s.sends[i].threadID, s.sends[i].text, w)
		}
	}
}

func writeCursor(t *testing.T, dir string, seq int64) {
	t.Helper()
	if err := writeCursorFile(filepath.Join(dir, "cursor"), seq); err != nil {
		t.Fatal(err)
	}
}

func cursorSeq(t *testing.T, dir string) int64 {
	t.Helper()
	tl := &Tailer{CursorPath: filepath.Join(dir, "cursor")}
	v, ok, err := tl.loadCursor()
	if err != nil || !ok {
		t.Fatalf("reading cursor: ok=%v err=%v", ok, err)
	}
	return v
}

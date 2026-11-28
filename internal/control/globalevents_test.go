// Copyright (C) 2026 Techdelight BV

package control

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The global events read (chat-interface plan D4): read-only, seq-ordered,
// since-seq + limit, each row carrying its resolved owning task and project.
// These tests cover the store projection, the cursor bounds, and the
// human-only refusal — the authority decision that makes this the interface's
// first human-only read.

// TestGlobalEvents_ResolvesOwningTaskAndProjectPerEntityType drives one event
// of EVERY entity type the schema names through the projection and checks the
// resolution rule for each. The trailing seen-check keeps the loop honest: a
// fixture that stopped producing one of the types would otherwise turn its
// case into dead code that proves nothing.
func TestGlobalEvents_ResolvesOwningTaskAndProjectPerEntityType(t *testing.T) {
	s := openTestStore(t)

	task, err := s.CreateTask(NewTask{Project: "proj-a", Objective: "o", AcceptanceRef: "r",
		BaseSHA: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}, StatePlanned)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	job, err := s.CreateJob(task.ID, task.BaseSHA, "claude", 3600, StateQueued)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := s.CreateArtifact(job.ID, task.BaseSHA, "headsha123", "daedalus/T-1/J-1"); err != nil {
		t.Fatalf("CreateArtifact: %v", err)
	}
	// Project- and queue-scoped rows, written the way the service writes them
	// (refusals and scheduler admissions log straight to those entity types).
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := s.logEvent(tx, "project", "proj-b", "", "",
		EventMeta{Kind: EventBudget, Reason: ReasonOverBudget}, ActorPlane, "refused"); err != nil {
		t.Fatalf("logEvent project: %v", err)
	}
	if err := s.logEvent(tx, "queue", "q-1", "", "",
		EventMeta{Kind: EventSchedule}, ActorPlane, "waiting for capacity"); err != nil {
		t.Fatalf("logEvent queue: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	// A task-less proposal is the one way a 'proposal' entity row is written:
	// CreateProposal logs against the TASK when it names one.
	if _, err := s.CreateProposal(OpAdopt, "", "proj-a", CallerAgent); err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	rows, err := s.ListEventsSince(0, -1)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	seen := map[string]bool{}
	for _, g := range rows {
		seen[g.EntityType] = true
		switch g.EntityType {
		case "task", "job", "artifact":
			if g.TaskID != task.ID || g.Project != "proj-a" {
				t.Errorf("%s event seq %d resolved to (task %q, project %q), want (%q, proj-a)",
					g.EntityType, g.Seq, g.TaskID, g.Project, task.ID)
			}
		case "project":
			if g.TaskID != "" || g.Project != "proj-b" {
				t.Errorf("project event resolved to (task %q, project %q), want (\"\", proj-b)",
					g.TaskID, g.Project)
			}
		case "queue":
			if g.TaskID != "" || g.Project != "" {
				t.Errorf("queue event resolved to (task %q, project %q), want both empty",
					g.TaskID, g.Project)
			}
		case "proposal":
			if g.TaskID != "" || g.Project != "" {
				t.Errorf("task-less proposal event resolved to (task %q, project %q), want both empty",
					g.TaskID, g.Project)
			}
		default:
			t.Errorf("unexpected entity type %q in the fixture", g.EntityType)
		}
	}
	for _, et := range []string{"task", "job", "artifact", "project", "queue", "proposal"} {
		if !seen[et] {
			t.Errorf("fixture produced no %q event — its case above is proving nothing", et)
		}
	}
}

// TestGlobalEvents_SinceAndLimitBoundTheScan pins the cursor contract the
// notifier tails on: strictly-after since, ascending seq, limit rows at most,
// and an up-to-date cursor reads empty rather than re-reading the tail.
func TestGlobalEvents_SinceAndLimitBoundTheScan(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.CreateTask(NewTask{Project: "proj-a", Objective: "o", AcceptanceRef: "r",
		BaseSHA: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}, StatePlanned); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := s.TransitionTask("T-1", StateCancelled, false, "n"); err != nil {
		t.Fatalf("transition: %v", err)
	}
	all, err := s.ListEventsSince(0, -1)
	if err != nil {
		t.Fatalf("ListEventsSince(0,-1): %v", err)
	}
	if len(all) < 2 {
		t.Fatalf("fixture produced %d events, need at least 2", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].Seq <= all[i-1].Seq {
			t.Fatalf("rows not ascending: seq %d after %d", all[i].Seq, all[i-1].Seq)
		}
	}

	// since is strict: a cursor AT a row never re-reads it.
	after, err := s.ListEventsSince(all[0].Seq, -1)
	if err != nil {
		t.Fatalf("ListEventsSince(first,-1): %v", err)
	}
	if len(after) != len(all)-1 || after[0].Seq != all[1].Seq {
		t.Errorf("since=first row returned %d rows starting at seq %d, want %d starting at %d",
			len(after), after[0].Seq, len(all)-1, all[1].Seq)
	}

	// limit truncates from the front, preserving order.
	one, err := s.ListEventsSince(0, 1)
	if err != nil {
		t.Fatalf("ListEventsSince(0,1): %v", err)
	}
	if len(one) != 1 || one[0].Seq != all[0].Seq {
		t.Errorf("limit=1 returned %+v, want exactly the first row (seq %d)", one, all[0].Seq)
	}

	// A caught-up cursor reads empty — the poll loop's steady state.
	tail, err := s.ListEventsSince(all[len(all)-1].Seq, -1)
	if err != nil {
		t.Fatalf("ListEventsSince(last,-1): %v", err)
	}
	if len(tail) != 0 {
		t.Errorf("caught-up cursor read %d rows, want 0", len(tail))
	}
}

// TestGlobalEvents_AgentSocketIsRefused is the authority half of D4: the first
// human-only READ on the interface, enforced with the same ReasonForbidden
// idiom the human-only writes use (waiver, budget amendment) — refused
// outright, never recorded as a proposal.
func TestGlobalEvents_AgentSocketIsRefused(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.CreateTask(NewTask{Project: "proj-a", Objective: "o", AcceptanceRef: "r",
		BaseSHA: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"}, StatePlanned); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	svc := &Service{store: s}

	// limit 0 ON PURPOSE: a handler-level zero short-circuit once answered an
	// agent 200 before the authority check ran — the refusal must not depend
	// on any parameter value.
	_, err := svc.WithCaller(Agent()).GlobalEvents(0, 0)
	var rej *RejectionError
	if !asRejection(err, &rej) {
		t.Fatalf("agent GlobalEvents error = %v, want a *RejectionError", err)
	}
	if rej.Reason != ReasonForbidden {
		t.Errorf("reason = %q, want %q", rej.Reason, ReasonForbidden)
	}
	if !strings.Contains(rej.Message, "human") {
		t.Errorf("refusal message %q should say who may call this", rej.Message)
	}
	// Refused, not proposed: the whole-board history must not be obtainable by
	// queueing a proposal for a human to wave through.
	proposals, err := s.ListProposals(ProposalPending)
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if len(proposals) != 0 {
		t.Errorf("the refusal recorded %d proposal(s); a forbidden operation must record none", len(proposals))
	}

	// And the same scope passes a human straight through — and an explicit
	// zero limit is zero rows WITHOUT an error, below the authority check.
	zero, err := svc.WithCaller(Human()).GlobalEvents(0, 0)
	if err != nil || len(zero) != 0 {
		t.Errorf("human GlobalEvents(0, 0) = %d rows, %v; want zero rows, no error", len(zero), err)
	}
	events, err := svc.WithCaller(Human()).GlobalEvents(0, -1)
	if err != nil {
		t.Fatalf("human GlobalEvents: %v", err)
	}
	if len(events) == 0 {
		t.Error("human caller read no events from a store that has them")
	}
}

// TestGlobalEvents_WireRoundTripAndAgentSocketRefusal covers the remaining
// fan-out layers at once: the daemon route, the client method, and the fact
// that the authority decision is a property of the LISTENER — the same
// service, served to an agent socket, answers the same request with the same
// typed refusal the in-process scope raises.
func TestGlobalEvents_WireRoundTripAndAgentSocketRefusal(t *testing.T) {
	repo := gitRepo(t)
	svc, _, _ := newService(t, mapResolver{"app": repo}, StubRunner{}, nil)
	task, err := svc.CreateTask(CreateTaskRequest{Project: "app", Objective: "x"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	human := serveUDS(t, svc)
	rows, err := human.GlobalEvents(0, -1)
	if err != nil {
		t.Fatalf("human GlobalEvents over the wire: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows over the wire from a board with a task")
	}
	// The service logs more than the task's own creation (targets, scheduling),
	// so find the task's row rather than assuming its position.
	found := false
	for _, g := range rows {
		if g.EntityType == "task" && g.EntityID == task.ID {
			found = true
			if g.TaskID != task.ID || g.Project != "app" {
				t.Errorf("projection did not survive the wire: got (task %q, project %q), want (%q, app)",
					g.TaskID, g.Project, task.ID)
			}
		}
	}
	if !found {
		t.Fatalf("no event for %s in %d wire rows", task.ID, len(rows))
	}
	// The cursor contract holds over the wire too: caught up means empty.
	tail, err := human.GlobalEvents(rows[len(rows)-1].Seq, -1)
	if err != nil {
		t.Fatalf("caught-up read: %v", err)
	}
	if len(tail) != 0 {
		t.Errorf("caught-up cursor read %d rows over the wire, want 0", len(tail))
	}

	agent := serveUDSHandler(t, NewServerForCaller(svc, Agent()).Handler())
	// The client spells this limit=0 on the wire — the exact request that once
	// short-circuited to 200 ahead of the caller scope. It must be refused.
	_, err = agent.GlobalEvents(0, 0)
	var rej *RejectionError
	if !asRejection(err, &rej) || rej.Reason != ReasonForbidden {
		t.Fatalf("agent-socket GlobalEvents = %v, want a ReasonForbidden RejectionError surviving the wire", err)
	}

	// A garbled cursor is a 400, not a silent zero — a tailer that mistyped its
	// cursor must hear so rather than re-receive the whole log as if new.
	handler := NewServer(svc).Handler()
	// An EXPLICIT limit=0 asks for zero rows and gets zero rows (200, empty
	// array) — only an absent limit means unlimited. A caller computing
	// pageSize-alreadyShown and landing on 0 must not receive the whole log.
	rec0 := httptest.NewRecorder()
	handler.ServeHTTP(rec0, httptest.NewRequest(http.MethodGet, "/events?limit=0", nil))
	if rec0.Code != http.StatusOK || strings.TrimSpace(rec0.Body.String()) != "[]" {
		t.Errorf("GET /events?limit=0 = %d %q, want 200 with an empty array", rec0.Code, rec0.Body.String())
	}
	for _, q := range []string{"since=notanumber", "limit=-5", "since=-1"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/events?"+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET /events?%s = %d, want 400 — garbled includes negative, "+
				"which the store would silently read as unlimited/from-the-start", q, rec.Code)
		}
	}
	// And the log takes no writes here either (§6), same as /tasks/{id}/events.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, "/events", nil))
		if rec.Code < 400 {
			t.Errorf("%s /events = %d, want a 4xx — the log takes no writes", method, rec.Code)
		}
	}
}

// TestStoreSerializesWritesForTheEventCursor pins the single-connection pool
// the notifier's no-skip guarantee rests on (plan D4): seq is allocated at
// insert but visible at commit, so a reader polling between two out-of-order
// commits would advance past the unseen row — an interleaving only a widened
// pool can produce, which is exactly why no drill of the tailer can catch it
// and a test must. If you are here because you widened the pool: the chat
// notifier's cursor breaks, silently.
func TestStoreSerializesWritesForTheEventCursor(t *testing.T) {
	s := openTestStore(t)
	if got := s.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1 — the since-seq cursor's no-skip "+
			"guarantee rests on serialized writes (see Open, store.go)", got)
	}
}

// Copyright (C) 2026 Techdelight BV

package chat

// The M2 test plan of chat-phase2-design.md §3.5, written RED-FIRST: the
// four-state Start table, announcement once-ness, Send's create/recreate
// paths, loss-mode vs cold-start, corruption-as-evidence, the config keys,
// and the notices verbatim. The scripted Sender keeps everything HTTP-free.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/techdelight/daedalus/core"
	"github.com/techdelight/daedalus/internal/chat/telegram"
)

// scriptedSender records sends and topic creations; failures are programmed
// per call via queues.
type scriptedSender struct {
	sends      []sent
	created    []string
	nextThread int64
	// sendErrs is consumed one per SendMessage call; nil entries succeed.
	sendErrs []error
	// createErr fails every CreateForumTopic when set.
	createErr error
}

type sent struct {
	chatID, threadID int64
	text             string
}

func (s *scriptedSender) SendMessage(_ context.Context, chatID, threadID int64, text string) (telegram.Message, error) {
	var err error
	if len(s.sendErrs) > 0 {
		err = s.sendErrs[0]
		s.sendErrs = s.sendErrs[1:]
	}
	if err != nil {
		return telegram.Message{}, err
	}
	s.sends = append(s.sends, sent{chatID, threadID, text})
	return telegram.Message{MessageID: int64(len(s.sends)), Chat: telegram.Chat{ID: chatID}, MessageThreadID: threadID}, nil
}

func (s *scriptedSender) CreateForumTopic(_ context.Context, chatID int64, name string) (int64, error) {
	if s.createErr != nil {
		return 0, s.createErr
	}
	s.nextThread++
	s.created = append(s.created, name)
	return s.nextThread, nil
}

// threadNotFound is the wire-shaped error the adapter produces for a send
// into a hand-deleted topic — wrapped exactly as telegram.call wraps it, so
// the test exercises the same errors.Is chain Topics relies on.
func threadNotFound() error {
	return fmt.Errorf("telegram: sendMessage: %w",
		&telegram.APIError{Code: 400, Description: "Bad Request: message thread not found"})
}

func newTopics(t *testing.T, dir string, s *scriptedSender) *Topics {
	t.Helper()
	return &Topics{
		Group:        777,
		RegistryPath: filepath.Join(dir, "registry.json"),
		CursorPath:   filepath.Join(dir, "cursor"),
		Sender:       s,
		LatestSeq:    func(context.Context) (int64, error) { return 42, nil },
	}
}

func mustStart(t *testing.T, tp *Topics) {
	t.Helper()
	if err := tp.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
}

func generalTexts(s *scriptedSender) []string {
	var out []string
	for _, m := range s.sends {
		if m.threadID == 0 {
			out = append(out, m.text)
		}
	}
	return out
}

// --- §3.5 test 1: the four-state table over Start -----------------------------

func TestStart_ClassifiesTheFourStates(t *testing.T) {
	t.Run("fresh install: announce, then birth both, cursor at latest", func(t *testing.T) {
		dir := t.TempDir()
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		gen := generalTexts(s)
		if len(gen) != 1 || gen[0] != NoticeColdStart {
			t.Fatalf("general sends = %q, want exactly the cold-start notice", gen)
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "cursor")); err != nil || strings.TrimSpace(string(raw)) != "42" {
			t.Errorf("cursor = %q, %v — want 42 (LatestSeq's answer)", raw, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "registry.json")); err != nil {
			t.Errorf("registry not born: %v", err)
		}
	})
	t.Run("registry loss: no announcement, loss-mode registry born", func(t *testing.T) {
		dir := t.TempDir()
		if err := writeCursorFile(filepath.Join(dir, "cursor"), 7); err != nil {
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		if len(s.sends) != 0 {
			t.Errorf("registry loss announced %q; its notices are per-topic, not General", s.sends)
		}
		if _, err := os.Stat(filepath.Join(dir, "registry.json")); err != nil {
			t.Errorf("loss-mode registry not born: %v", err)
		}
	})
	t.Run("cursor loss: announce, then birth the cursor", func(t *testing.T) {
		dir := t.TempDir()
		tp0 := newTopics(t, dir, &scriptedSender{})
		if err := tp0.persist(); err != nil { // a present, empty, non-loss registry
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		gen := generalTexts(s)
		if len(gen) != 1 || gen[0] != NoticeCursorLost {
			t.Fatalf("general sends = %q, want exactly the cursor-lost notice", gen)
		}
		if raw, _ := os.ReadFile(filepath.Join(dir, "cursor")); strings.TrimSpace(string(raw)) != "42" {
			t.Errorf("cursor = %q, want 42 — Start births it so the tailer never cold-starts in live mode", raw)
		}
	})
	t.Run("normal: nothing", func(t *testing.T) {
		dir := t.TempDir()
		s0 := &scriptedSender{}
		mustStart(t, newTopics(t, dir, s0)) // fresh start creates both
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		if len(s.sends) != 0 {
			t.Errorf("a normal start sent %q, want silence", s.sends)
		}
	})
}

// --- §3.5 test 2: announcements are one-time because the births are eager ----

func TestStart_AnnouncesOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	mustStart(t, newTopics(t, dir, s))
	s2 := &scriptedSender{}
	mustStart(t, newTopics(t, dir, s2))
	if len(s2.sends) != 0 {
		t.Fatalf("second start announced %q — the eager births are what make one-time true", s2.sends)
	}
}

// --- §3.5 test 3: Send creates, persists, delivers; round-trips ---------------

func TestSend_CreatesOncePersistsAndDelivers(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp)

	if err := tp.Send(context.Background(), "payments", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(s.created) != 1 || s.created[0] != "payments" {
		t.Fatalf("created topics = %q, want [payments]", s.created)
	}
	last := s.sends[len(s.sends)-1]
	if last.threadID != 1 || last.text != "hello" {
		t.Errorf("delivery = %+v, want hello into thread 1", last)
	}

	if err := tp.Send(context.Background(), "payments", "again"); err != nil {
		t.Fatalf("Send 2: %v", err)
	}
	if len(s.created) != 1 {
		t.Errorf("a known project re-created its topic")
	}

	// The registry round-trips: a NEW Topics over the same files knows the id.
	s2 := &scriptedSender{nextThread: 50}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	if err := tp2.Send(context.Background(), "payments", "after restart"); err != nil {
		t.Fatalf("Send after restart: %v", err)
	}
	if len(s2.created) != 0 {
		t.Errorf("restart re-created an existing topic — the registry did not round-trip")
	}
	if got := s2.sends[len(s2.sends)-1].threadID; got != 1 {
		t.Errorf("post-restart delivery went to thread %d, want the persisted 1", got)
	}
}

// --- §3.5 test 4: hand-deletion — recreate ONCE, notice first, retry once -----

func TestSend_RecreatesOnceOnThreadNotFound(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp)
	if err := tp.Send(context.Background(), "payments", "first"); err != nil {
		t.Fatalf("seed send: %v", err)
	}

	s.sendErrs = []error{threadNotFound()} // the next send fails once
	if err := tp.Send(context.Background(), "payments", "second"); err != nil {
		t.Fatalf("Send over a deleted topic should recover: %v", err)
	}
	if len(s.created) != 2 {
		t.Fatalf("created %d topics, want 2 (the recreate)", len(s.created))
	}
	// Notice first, into the NEW topic, then the retried text.
	n := len(s.sends)
	if s.sends[n-2].text != NoticeHandDeleted || s.sends[n-2].threadID != 2 {
		t.Errorf("penultimate send = %+v, want the hand-deletion notice into thread 2", s.sends[n-2])
	}
	if s.sends[n-1].text != "second" || s.sends[n-1].threadID != 2 {
		t.Errorf("last send = %+v, want the retried text into thread 2", s.sends[n-1])
	}

	// Two consecutive thread-not-found: the second failure surfaces.
	s.sendErrs = []error{threadNotFound(), nil, threadNotFound()}
	if err := tp.Send(context.Background(), "payments", "third"); err == nil {
		t.Fatal("a second consecutive thread-not-found must surface, not loop")
	}
}

// --- §3.5 test 5 + 5d: loss-mode notices, persisted across restart ------------

func TestLossMode_HedgedNoticeAndRestartSurvival(t *testing.T) {
	dir := t.TempDir()
	if err := writeCursorFile(filepath.Join(dir, "cursor"), 7); err != nil {
		t.Fatal(err)
	}
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp) // registry absent + cursor present = loss

	if err := tp.Send(context.Background(), "payments", "x"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if s.sends[0].text != NoticeLossMode || s.sends[0].threadID != 1 {
		t.Fatalf("first message into a loss-mode topic = %+v, want the hedged notice", s.sends[0])
	}

	// 5d: a RESTART (new Topics, same files) still hedges — bornInLoss lives
	// in the file, not in process memory.
	s2 := &scriptedSender{}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	if err := tp2.Send(context.Background(), "ledger", "y"); err != nil {
		t.Fatalf("Send after restart: %v", err)
	}
	if s2.sends[0].text != NoticeLossMode {
		t.Errorf("post-restart first topic message = %q, want the hedged notice — the flag must survive in the file", s2.sends[0].text)
	}

	// And the cold-start case does NOT hedge (the distinguishing half).
	dir2 := t.TempDir()
	s3 := &scriptedSender{}
	tp3 := newTopics(t, dir2, s3)
	mustStart(t, tp3)
	if err := tp3.Send(context.Background(), "payments", "z"); err != nil {
		t.Fatal(err)
	}
	for _, m := range s3.sends {
		if m.text == NoticeLossMode {
			t.Errorf("a cold-start install hedged a topic; that case is announced in General instead")
		}
	}
}

// --- §3.5 test 5b: the SEQUENCE — Start then the tailer, no double cold start -

func TestStartThenTailer_NoLossModeAndOneCursorAuthor(t *testing.T) {
	dir := t.TempDir()
	src := &scriptedSource{}
	src.append(taskEvent(1, "transition", "queued"))
	src.append(taskEvent(2, "transition", "queued"))

	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	tp.LatestSeq = func(ctx context.Context) (int64, error) { return LatestSeq(ctx, src) }
	mustStart(t, tp)
	if gen := generalTexts(s); len(gen) != 1 || gen[0] != NoticeColdStart {
		t.Fatalf("fresh sequence announced %q, want the cold-start notice once", gen)
	}

	tl := &Tailer{Source: src, CursorPath: filepath.Join(dir, "cursor")}
	out := runTailer(t, tl, 0)
	if out != "" {
		t.Errorf("the tailer replayed after Start birthed the cursor:\n%s", out)
	}
	if got := readCursor(t, filepath.Join(dir, "cursor")); got != "2" {
		t.Errorf("cursor = %q, want 2 (the latest seq Start computed)", got)
	}

	// The cursor-loss row too: remove the cursor, re-Start, cursor reborn.
	if err := os.Remove(filepath.Join(dir, "cursor")); err != nil {
		t.Fatal(err)
	}
	s2 := &scriptedSender{}
	tp2 := newTopics(t, dir, s2)
	tp2.LatestSeq = func(ctx context.Context) (int64, error) { return LatestSeq(ctx, src) }
	mustStart(t, tp2)
	if gen := generalTexts(s2); len(gen) != 1 || gen[0] != NoticeCursorLost {
		t.Fatalf("cursor-loss sequence announced %q, want the cursor-lost notice once", gen)
	}
	if got := readCursor(t, filepath.Join(dir, "cursor")); got != "2" {
		t.Errorf("reborn cursor = %q, want 2", got)
	}
}

// --- §3.5 test 5c: announce BEFORE birth — a failed announcement re-fires -----

func TestStart_FailedAnnouncementReannounces(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{sendErrs: []error{errors.New("telegram is down")}}
	tp := newTopics(t, dir, s)
	if err := tp.Start(context.Background()); err == nil {
		t.Fatal("a failed cold-start announcement must surface")
	}
	if _, err := os.Stat(filepath.Join(dir, "registry.json")); !os.IsNotExist(err) {
		t.Fatalf("the registry was born despite the failed announcement — the notice is now lost forever")
	}
	if _, err := os.Stat(filepath.Join(dir, "cursor")); !os.IsNotExist(err) {
		t.Fatalf("the cursor was born despite the failed announcement")
	}
	// Next Start re-announces.
	s2 := &scriptedSender{}
	mustStart(t, newTopics(t, dir, s2))
	if gen := generalTexts(s2); len(gen) != 1 || gen[0] != NoticeColdStart {
		t.Errorf("the retry announced %q, want the cold-start notice again", gen)
	}
}

// --- §3.5 test 5e: birth order inside row 4, via the persistRegistry seam -----

func TestStart_PartialBirthDegradesToLossNeverCursorLoss(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	tp.persistRegistry = func([]byte) error { return errors.New("disk full") }
	if err := tp.Start(context.Background()); err == nil {
		t.Fatal("a failed registry birth must surface")
	}
	// The cursor was written FIRST, so the partial state is absent/present…
	if _, err := os.Stat(filepath.Join(dir, "cursor")); err != nil {
		t.Fatalf("cursor missing after partial birth — the order must be cursor first: %v", err)
	}
	// …which the next Start reads as REGISTRY loss (hedged), never cursor
	// loss (whose notice asserts events were skipped — false on this install).
	s2 := &scriptedSender{}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	for _, m := range s2.sends {
		if m.text == NoticeCursorLost {
			t.Fatalf("partial birth misclassified as cursor loss — the one notice that asserts a fact, falsely here")
		}
	}
	if err := tp2.Send(context.Background(), "payments", "x"); err != nil {
		t.Fatal(err)
	}
	if s2.sends[len(s2.sends)-2].text != NoticeLossMode {
		t.Errorf("recovery topic lacked the hedged loss notice")
	}
}

// --- §3.5 tests 6 + 5f: corruption — evidence kept, cursor decides meaning ----

func TestCorruptRegistry_EvidenceKeptAndCursorDecides(t *testing.T) {
	t.Run("with a cursor: loss, renamed aside, second corruption keeps the first", func(t *testing.T) {
		dir := t.TempDir()
		if err := writeCursorFile(filepath.Join(dir, "cursor"), 7); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp) // no refusal
		if raw, err := os.ReadFile(filepath.Join(dir, "registry.json.corrupt")); err != nil || string(raw) != "{not json" {
			t.Fatalf("first corruption not kept aside: %q, %v", raw, err)
		}
		if err := tp.Send(context.Background(), "payments", "x"); err != nil {
			t.Fatal(err)
		}
		if s.sends[0].text != NoticeLossMode {
			t.Errorf("corrupt-with-cursor did not enter loss-mode")
		}

		// Second corruption: the first artefact survives under .corrupt.
		if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte("{second}"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustStart(t, newTopics(t, dir, &scriptedSender{}))
		if raw, _ := os.ReadFile(filepath.Join(dir, "registry.json.corrupt")); string(raw) != "{not json" {
			t.Errorf("the second corruption overwrote the first's evidence")
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "registry.json.corrupt.1")); err != nil || string(raw) != "{second}" {
			t.Errorf("second corruption not kept as .corrupt.1: %q, %v", raw, err)
		}
	})
	t.Run("without a cursor (5f): fresh-with-debris, not loss", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		if gen := generalTexts(s); len(gen) != 1 || gen[0] != NoticeColdStart {
			t.Fatalf("unreadable+no-cursor announced %q, want the cold-start notice — no cursor means no evidence of prior delivery", gen)
		}
		if _, err := os.Stat(filepath.Join(dir, "registry.json.corrupt")); err != nil {
			t.Errorf("the damaged file was not kept aside: %v", err)
		}
		if err := tp.Send(context.Background(), "payments", "x"); err != nil {
			t.Fatal(err)
		}
		for _, m := range s.sends {
			if m.text == NoticeLossMode {
				t.Errorf("fresh-with-debris hedged a topic — bornInLoss must be false here")
			}
		}
	})
}

// --- §3.5 test 7: the config keys, one error naming all three -----------------

func TestConfigFromApp(t *testing.T) {
	tok, group := "123:secret", int64(777)
	full := core.AppConfig{ChatBotToken: &tok, ChatAllowlist: []int64{1, 2}, ChatForumGroup: &group}
	cfg, err := ConfigFromApp(full)
	if err != nil {
		t.Fatalf("ConfigFromApp: %v", err)
	}
	if cfg.BotToken != tok || cfg.ForumGroup != group || len(cfg.Allowlist) != 2 {
		t.Errorf("config = %+v, want the three values through", cfg)
	}

	_, err = ConfigFromApp(core.AppConfig{})
	if err == nil {
		t.Fatal("an empty config must fail")
	}
	for _, key := range []string{"chat-bot-token", "chat-allowlist", "chat-forum-group"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("the one error %q does not name %s — it must name all three, not fail three times", err, key)
		}
	}
	// The location words, pinned like the notices (design §4.1): the refusal
	// reaches every operator at failure time, and it must name the file the
	// binary actually READS — the active version's, through the installer's
	// `current` symlink — not the ambiguous "beside the daedalus install"
	// that sent operators to a prefix-root file nothing reads.
	if !strings.Contains(err.Error(), "<prefix>/current/config.json") {
		t.Errorf("the refusal does not name the active version's config: %q", err)
	}
	if strings.Contains(err.Error(), "beside the daedalus install") {
		t.Errorf("the refusal still carries the stale location phrase: %q", err)
	}
	if !strings.Contains(err.Error(), "entered once, never committed") {
		t.Errorf("the refusal dropped the posture sentence: %q", err)
	}
}

// --- §3.5 test 8: the notices, verbatim to the design --------------------------

func TestNotices_MatchTheDesignVerbatim(t *testing.T) {
	want := map[string]string{
		"cold start":    "starting with no topic registry; if this install previously had topics, new ones will be created alongside them",
		"cursor lost":   "the event cursor was lost: an unknown number of events between the last delivery and now were skipped. Resuming from the present.",
		"hand deletion": "this topic was recreated — the old topic's history was deleted with it",
		"loss mode":     "this topic was created after a registry loss — if this project had a topic before, its earlier history is in an older one",
	}
	got := map[string]string{
		"cold start":    NoticeColdStart,
		"cursor lost":   NoticeCursorLost,
		"hand deletion": NoticeHandDeleted,
		"loss mode":     NoticeLossMode,
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s notice drifted from the design:\n got %q\nwant %q", name, got[name], w)
		}
	}
}

// --- §3.5 test 9: a failed persist heals on the next Send ----------------------

func TestSend_FailedPersistHealsOnNextSend(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp)

	tp.persistRegistry = func([]byte) error { return errors.New("disk full") }
	if err := tp.Send(context.Background(), "payments", "first"); err != nil {
		t.Fatalf("a failing persist must not block delivery — the topic exists on Telegram: %v", err)
	}
	if last := s.sends[len(s.sends)-1]; last.text != "first" || last.threadID != 1 {
		t.Errorf("delivery = %+v, want first into thread 1", last)
	}

	tp.persistRegistry = nil // the disk heals
	if err := tp.Send(context.Background(), "payments", "second"); err != nil {
		t.Fatalf("Send after the disk healed: %v", err)
	}
	last := s.sends[len(s.sends)-1]
	if last.text != "second" || last.threadID != 1 {
		t.Errorf("delivery = %+v, want second into thread 1 (no re-create)", last)
	}
	if len(s.created) != 1 {
		t.Errorf("created %d topics, want 1 — the in-memory entry must survive the failed persist", len(s.created))
	}

	// The entry reached disk: a restart must NOT create a duplicate topic.
	s2 := &scriptedSender{nextThread: 50}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	if err := tp2.Send(context.Background(), "payments", "after restart"); err != nil {
		t.Fatalf("Send after restart: %v", err)
	}
	if len(s2.created) != 0 {
		t.Errorf("restart re-created the topic — the failed persist was never retried, the silent-duplicate bug")
	}
	if got := s2.sends[len(s2.sends)-1].threadID; got != 1 {
		t.Errorf("post-restart delivery went to thread %d, want the healed 1", got)
	}
}

// --- §3.5 test 10: unreadable means unreadable, never a refusal ----------------

func TestUnreadableRegistry_RenamedAsideNeverARefusal(t *testing.T) {
	t.Run("a directory at the path, cursor present: loss-mode", func(t *testing.T) {
		dir := t.TempDir()
		regPath := filepath.Join(dir, "registry.json")
		if err := os.MkdirAll(regPath, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeCursorFile(filepath.Join(dir, "cursor"), 7); err != nil {
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp) // a refusal here is the outage the design forbids
		if _, err := os.Stat(regPath + ".corrupt"); err != nil {
			t.Errorf("the unreadable registry was not kept as evidence: %v", err)
		}
		if got := generalTexts(s); len(got) != 0 {
			t.Errorf("registry loss announced %q in General, want per-topic notices only", got)
		}
		if err := tp.Send(context.Background(), "payments", "x"); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if first := s.sends[len(s.sends)-2]; first.text != NoticeLossMode {
			t.Errorf("topic opened with %q, want the loss-mode notice — the cursor decides the meaning", first.text)
		}
	})
	t.Run("an unreadable file, no cursor: fresh with debris", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads mode-000 files")
		}
		dir := t.TempDir()
		regPath := filepath.Join(dir, "registry.json")
		if err := os.WriteFile(regPath, []byte(`{"topics":{"payments":1}}`), 0o000); err != nil {
			t.Fatal(err)
		}
		s := &scriptedSender{}
		tp := newTopics(t, dir, s)
		mustStart(t, tp)
		if _, err := os.Stat(regPath + ".corrupt"); err != nil {
			t.Errorf("the unreadable registry was not kept as evidence: %v", err)
		}
		if got := generalTexts(s); len(got) != 1 || got[0] != NoticeColdStart {
			t.Errorf("general sends = %q, want exactly the cold-start notice (no cursor, no loss)", got)
		}
		if err := tp.Send(context.Background(), "payments", "x"); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if first := s.sends[len(s.sends)-2]; first.text == NoticeLossMode {
			t.Error("fresh-with-debris opened a topic with the loss-mode notice — loss needs the cursor")
		}
	})
}

// --- §3.5 tests 9b/9c: the notices survive a failed persist --------------------

func TestSend_NoticeSurvivesFailedPersist_LossMode(t *testing.T) {
	dir := t.TempDir()
	if err := writeCursorFile(filepath.Join(dir, "cursor"), 7); err != nil {
		t.Fatal(err)
	}
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp) // registry absent, cursor present: loss-mode

	tp.persistRegistry = func([]byte) error { return errors.New("disk full") }
	if err := tp.Send(context.Background(), "payments", "first event"); err != nil {
		t.Fatalf("Send during a sick disk must still deliver: %v", err)
	}
	n := len(s.sends)
	if s.sends[n-2].text != NoticeLossMode || s.sends[n-2].threadID != 1 {
		t.Errorf("topic's first message = %+v, want the loss-mode notice into thread 1 — the notice is about Telegram's state, not the file's", s.sends[n-2])
	}
	if s.sends[n-1].text != "first event" || s.sends[n-1].threadID != 1 {
		t.Errorf("delivery = %+v, want the event after the notice", s.sends[n-1])
	}

	tp.persistRegistry = nil // the disk heals; the next Send converges the file
	if err := tp.Send(context.Background(), "payments", "second event"); err != nil {
		t.Fatalf("Send after the disk healed: %v", err)
	}
	s2 := &scriptedSender{nextThread: 50}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	if err := tp2.Send(context.Background(), "payments", "after restart"); err != nil {
		t.Fatalf("Send after restart: %v", err)
	}
	if len(s2.created) != 0 {
		t.Errorf("restart re-created the topic — the dirty retry did not heal the file")
	}
}

func TestSend_NoticeSurvivesFailedPersist_HandDeletion(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	mustStart(t, tp)
	if err := tp.Send(context.Background(), "payments", "first"); err != nil {
		t.Fatalf("seed send: %v", err)
	}

	s.sendErrs = []error{threadNotFound()}
	tp.persistRegistry = func([]byte) error { return errors.New("disk full") }
	if err := tp.Send(context.Background(), "payments", "second"); err != nil {
		t.Fatalf("recreate during a sick disk must still deliver: %v", err)
	}
	if len(s.created) != 2 {
		t.Fatalf("created %d topics, want 2 (the recreate)", len(s.created))
	}
	n := len(s.sends)
	if s.sends[n-2].text != NoticeHandDeleted || s.sends[n-2].threadID != 2 {
		t.Errorf("new topic's first message = %+v, want the hand-deletion notice into thread 2", s.sends[n-2])
	}
	if s.sends[n-1].text != "second" || s.sends[n-1].threadID != 2 {
		t.Errorf("delivery = %+v, want the retried text into thread 2", s.sends[n-1])
	}

	tp.persistRegistry = nil
	if err := tp.Send(context.Background(), "payments", "third"); err != nil {
		t.Fatalf("Send after the disk healed: %v", err)
	}
	s2 := &scriptedSender{nextThread: 50}
	tp2 := newTopics(t, dir, s2)
	mustStart(t, tp2)
	if err := tp2.Send(context.Background(), "payments", "after restart"); err != nil {
		t.Fatalf("Send after restart: %v", err)
	}
	if len(s2.created) != 0 {
		t.Errorf("restart re-created the topic — the recreated id never reached disk")
	}
	if got := s2.sends[len(s2.sends)-1].threadID; got != 2 {
		t.Errorf("post-restart delivery went to thread %d, want the healed 2", got)
	}
}

// --- §3.5 test 11: a failed persist is diagnosable, not silent -----------------

func TestFailedPersist_WritesOneInfoLine(t *testing.T) {
	dir := t.TempDir()
	s := &scriptedSender{}
	tp := newTopics(t, dir, s)
	var info bytes.Buffer
	tp.Info = &info
	mustStart(t, tp)
	if info.Len() != 0 {
		t.Fatalf("a healthy start wrote %q to Info, want silence", info.String())
	}

	tp.persistRegistry = func([]byte) error { return errors.New("read-only file system") }
	if err := tp.Send(context.Background(), "payments", "x"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := info.String()
	if !strings.Contains(got, "read-only file system") || !strings.Contains(got, "registry") {
		t.Errorf("info = %q, want a line naming the registry and the error — the fact that ends the investigation", got)
	}
	failedLines := strings.Count(got, "\n")
	if failedLines != 1 {
		t.Errorf("one failed persist wrote %d lines, want exactly 1", failedLines)
	}

	tp.persistRegistry = nil // the disk heals; the dirty retry runs on the next Send
	if err := tp.Send(context.Background(), "payments", "y"); err != nil {
		t.Fatalf("Send after heal: %v", err)
	}
	if n := strings.Count(info.String(), "\n"); n != failedLines {
		t.Errorf("a healthy persist wrote to Info (%d lines, want %d)", n, failedLines)
	}
}

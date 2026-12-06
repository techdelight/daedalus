// Copyright (C) 2026 Techdelight BV

package chat

// Topics is M2 of Phase 2 (chat-phase2-design.md §3): the D5 topic registry
// as a state machine over two files and two adapter calls. Start classifies
// the registry×cursor pair, announces what the state calls for, and births
// every absent file; Send is the single seam M3 renders into — resolve or
// create, recreate-once on a hand-deleted topic, with every notice living
// below it so the notifier cannot forget one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/techdelight/daedalus/internal/chat/telegram"
)

// The four notices, verbatim to design §3.3 — the words are the design, and
// a table test pins them against it. Each says only what is provable in its
// state; in particular the loss-mode notice is conditional ("created", not
// "recreated") because a first-ever project during loss-mode has no older
// history and nothing can tell.
const (
	NoticeColdStart   = "starting with no topic registry; if this install previously had topics, new ones will be created alongside them"
	NoticeCursorLost  = "the event cursor was lost: an unknown number of events between the last delivery and now were skipped. Resuming from the present."
	NoticeHandDeleted = "this topic was recreated — the old topic's history was deleted with it"
	NoticeLossMode    = "this topic was created after a registry loss — if this project had a topic before, its earlier history is in an older one"
)

// Sender is the two-method slice of the Telegram adapter Topics needs —
// telegram.Client satisfies it (asserted below); tests hand in a script, no
// HTTP.
type Sender interface {
	SendMessage(ctx context.Context, chatID, threadID int64, text string) (telegram.Message, error)
	CreateForumTopic(ctx context.Context, chatID int64, name string) (int64, error)
}

// compile-forced: the real adapter is a Sender, so M3's wiring cannot drift.
var _ Sender = (*telegram.Client)(nil)

// registryFile is the on-disk shape: {"bornInLoss": bool, "topics": {...}}.
// bornInLoss persists IN the file because its consequences outlive the
// process that detected the loss (design §3.2): a restart must not silently
// drop the hedged notice for projects that have not posted yet. Clearing it
// is an operator act: stop daedalus chat, delete the field, restart — the
// running process rewrites this file from memory on every create.
type registryFile struct {
	BornInLoss bool             `json:"bornInLoss"`
	TopicsMap  map[string]int64 `json:"topics"`
}

// Topics owns the registry. NOT safe for concurrent use — single-goroutine,
// like the tailer's loop it serves; this sentence is aimed at M3's digest
// path, which is where a second goroutine would otherwise arrive.
type Topics struct {
	// Group is the forum supergroup's chat id (config key chat-forum-group).
	Group int64
	// RegistryPath and CursorPath sit beside each other under <data-dir>/chat;
	// the PAIR is what Start classifies, which is why Start must run before
	// anything else writes either file.
	RegistryPath string
	CursorPath   string
	Sender       Sender
	// LatestSeq answers "what does a fresh cursor say" — in live mode a
	// closure over the control client reusing the tailer's exported galloping
	// search, so there is exactly ONE implementation of the initial value.
	LatestSeq func(ctx context.Context) (int64, error)
	// PendingApprovals is the wiring's second seam beside LatestSeq (design
	// §4.2): in the two gap rows — the only rows that birth a cursor — Start
	// sends the still-waiting line after the row's own announcement and
	// BEFORE any birth, so a failed send leaves the files unborn and the
	// next start classifies the same gap and re-fires (§3.2's announce-
	// before-birth mechanism, protecting this line too). nil sends no line,
	// which is dry-run and every shipped §3.5 test.
	PendingApprovals PendingReader
	// Info is the tailer's reporting path, carried here for one fact: each
	// failed registry persist writes one line naming the error (§3.4 step 5).
	// Delivery succeeds and the notices land either way, so without this
	// line a permanently sick disk is invisible until restarts start reading
	// as recurring registry loss. nil discards; live wiring sets it.
	Info io.Writer

	// persistRegistry exists for exactly one reason: it is the only reliable
	// way to test the birth ORDERING (design test 5e) — every filesystem
	// lever either breaks the cursor write too or is cleared by the
	// rename-aside rule before it can obstruct. nil means the real atomic
	// write. A decision justified by which misclassification a partial
	// failure produces needs a test that can produce the partial failure.
	persistRegistry func([]byte) error

	topics     map[string]int64
	bornInLoss bool
	started    bool
	// dirty: the registry on disk is behind memory (a persist failed). The
	// in-memory entry stays — delivery keeps working — and the next Send
	// retries the write, so the file converges the moment the disk heals;
	// without the retry, one transient write error means a silent duplicate
	// topic on the next restart (design §3.4).
	dirty bool
}

// Start reads the registry×cursor pair as one snapshot, classifies it per
// design §3.2's table, sends the announcements the state calls for, and then
// births every absent file — announce BEFORE birth (a failed announcement
// re-fires next start; the reverse order loses it permanently), and within a
// birth the CURSOR before the registry (a partial failure then degrades to
// the hedged registry-loss reading, never to a false "events were skipped").
func (t *Topics) Start(ctx context.Context) error {
	reg, regPresent, err := t.loadRegistry()
	if err != nil {
		return err
	}
	_, statErr := os.Stat(t.CursorPath)
	curPresent := statErr == nil

	switch {
	case regPresent && curPresent: // normal
		t.topics, t.bornInLoss = reg.TopicsMap, reg.BornInLoss

	case !regPresent && curPresent: // registry loss — notices are per-topic, no announcement
		t.topics, t.bornInLoss = map[string]int64{}, true
		if err := t.persist(); err != nil {
			return err
		}

	case regPresent && !curPresent: // cursor loss — announce, the line, then birth the cursor
		if _, err := t.Sender.SendMessage(ctx, t.Group, 0, NoticeCursorLost); err != nil {
			return fmt.Errorf("chat: announcing the cursor loss: %w", err)
		}
		if err := t.stillWaiting(ctx); err != nil {
			return err
		}
		if err := t.birthCursor(ctx); err != nil {
			return err
		}
		t.topics, t.bornInLoss = reg.TopicsMap, reg.BornInLoss

	default: // fresh install or wiped state — announce, the line, then birth both, cursor first
		if _, err := t.Sender.SendMessage(ctx, t.Group, 0, NoticeColdStart); err != nil {
			return fmt.Errorf("chat: announcing the cold start: %w", err)
		}
		if err := t.stillWaiting(ctx); err != nil {
			return err
		}
		if err := t.birthCursor(ctx); err != nil {
			return err
		}
		t.topics, t.bornInLoss = map[string]int64{}, false
		if err := t.persist(); err != nil {
			return err
		}
	}
	t.started = true
	return nil
}

// Send delivers text into the project's topic, creating or recreating it as
// D5 requires. All notices live HERE, below the seam M3 renders into.
func (t *Topics) Send(ctx context.Context, project, text string) error {
	if !t.started {
		return errors.New("chat: Topics.Send before Start — Start classifies the registry×cursor pair and must run first")
	}
	if t.dirty {
		// Best-effort heal: the failure already surfaced on the send that hit
		// it, and this retry's own failure must not block a deliverable send.
		_ = t.persist()
	}
	threadID, known := t.topics[project]
	if !known {
		var err error
		threadID, err = t.createTopic(ctx, project)
		if err != nil {
			return err
		}
	}
	_, err := t.Sender.SendMessage(ctx, t.Group, threadID, text)
	if errors.Is(err, telegram.ErrThreadNotFound) {
		// The hand-deletion case: recreate ONCE, say what happened, retry the
		// send once. A second failure surfaces — retrying further would be
		// the adapter's no-retry rule violated one layer up (design §3.4).
		newID, cerr := t.Sender.CreateForumTopic(ctx, t.Group, project)
		if cerr != nil {
			return cerr
		}
		t.topics[project] = newID
		_ = t.persist() // records dirty; the notice and the retry still land (§3.4 step 5)
		if _, nerr := t.Sender.SendMessage(ctx, t.Group, newID, NoticeHandDeleted); nerr != nil {
			return nerr
		}
		_, err = t.Sender.SendMessage(ctx, t.Group, newID, text)
	}
	return err
}

// SendGeneral delivers to the General topic (threadID 0 — the adapter's
// omit-when-zero spelling): queue/programme rows, the digest, announcements.
func (t *Topics) SendGeneral(ctx context.Context, text string) error {
	if !t.started {
		return errors.New("chat: Topics.SendGeneral before Start")
	}
	_, err := t.Sender.SendMessage(ctx, t.Group, 0, text)
	return err
}

// createTopic creates, persists, and — in loss-mode — opens the topic with
// the hedged notice before anything else lands in it.
func (t *Topics) createTopic(ctx context.Context, project string) (int64, error) {
	threadID, err := t.Sender.CreateForumTopic(ctx, t.Group, project)
	if err != nil {
		return 0, err
	}
	t.topics[project] = threadID
	// A write failure must not cancel what follows: the create has already
	// succeeded where it matters (the topic exists on Telegram), and the
	// notice it owes describes Telegram's state, not the file's. persist has
	// recorded dirty; the next Send retries the file (§3.4 step 5).
	_ = t.persist()
	if t.bornInLoss {
		if _, err := t.Sender.SendMessage(ctx, t.Group, threadID, NoticeLossMode); err != nil {
			return 0, err
		}
	}
	return threadID, nil
}

// stillWaiting sends §4.3's gap-boot catch-up: the still-waiting line,
// standalone in General, inside the announce-before-birth window. A failed
// READ degrades to the placeholder line — the renderer's posture, a daemon
// hiccup must not eat the catch-up. A failed SEND propagates, files unborn:
// the gap trigger's at-least-once, which a post-Start digest cannot provide
// because Start consumes the gap evidence (§4.2). This runs ONLY from the
// two gap rows — the proven-continuity rows never read the seam at all.
func (t *Topics) stillWaiting(ctx context.Context) error {
	if t.PendingApprovals == nil {
		return nil
	}
	var line string
	tasks, err := t.PendingApprovals(ctx)
	switch {
	case err != nil:
		line = stillWaitingPlaceholder
	case len(tasks) > 0:
		line = stillWaitingLine(tasks)
	default:
		return nil // nothing pending: silence, asserted against the empty read
	}
	if _, err := t.Sender.SendMessage(ctx, t.Group, 0, line); err != nil {
		return fmt.Errorf("chat: sending the still-waiting line: %w", err)
	}
	return nil
}

// birthCursor writes the initial cursor at the latest seq — D4's rule, via
// the one shared implementation.
func (t *Topics) birthCursor(ctx context.Context) error {
	seq, err := t.LatestSeq(ctx)
	if err != nil {
		return fmt.Errorf("chat: finding the latest seq to birth the cursor: %w", err)
	}
	return writeCursorFile(t.CursorPath, seq)
}

// loadRegistry reads and classifies the registry file. An UNREADABLE file is
// renamed aside — evidence, never deleted, to the first free name in
// .corrupt, .corrupt.1, … (a counter, not a clock: a fixed name would
// overwrite the FIRST artefact on the second corruption, exactly when an
// operator wants both, and the first is the one written by whatever went
// wrong originally) — and then reported as absent: what the absence MEANS is
// the caller's table to decide, on the cursor.
func (t *Topics) loadRegistry() (registryFile, bool, error) {
	raw, err := os.ReadFile(t.RegistryPath)
	if os.IsNotExist(err) {
		return registryFile{}, false, nil
	}
	if err == nil {
		var reg registryFile
		if jerr := json.Unmarshal(raw, &reg); jerr == nil {
			if reg.TopicsMap == nil {
				reg.TopicsMap = map[string]int64{}
			}
			return reg, true, nil
		}
	}
	// Unreadable means unreadable: a failed READ (permission denied, a
	// directory at the path) takes the same path as a failed parse —
	// refusing here is the outage the design forbids. The only refusal left
	// is a failed rename, at which point nothing can proceed.
	aside := firstFreeCorruptName(t.RegistryPath)
	if rerr := os.Rename(t.RegistryPath, aside); rerr != nil {
		return registryFile{}, false, fmt.Errorf("chat: setting the unreadable registry aside: %w", rerr)
	}
	return registryFile{}, false, nil
}

// firstFreeCorruptName returns path+".corrupt", then ".corrupt.1", … — the
// first name nothing occupies.
func firstFreeCorruptName(path string) string {
	name := path + ".corrupt"
	for i := 1; ; i++ {
		if _, err := os.Lstat(name); os.IsNotExist(err) {
			return name
		}
		name = fmt.Sprintf("%s.corrupt.%d", path, i)
	}
}

// persist writes the registry atomically (temp + rename), through the test
// seam when one is set, and tracks dirtiness for Send's heal-forward retry.
func (t *Topics) persist() error {
	err := t.writeRegistry()
	t.dirty = err != nil
	if err != nil && t.Info != nil {
		fmt.Fprintf(t.Info, "chat: persisting the topic registry: %v (will retry on the next send)\n", err)
	}
	return err
}

func (t *Topics) writeRegistry() error {
	data, err := json.Marshal(registryFile{BornInLoss: t.bornInLoss, TopicsMap: t.mapOrEmpty()})
	if err != nil {
		return err
	}
	if t.persistRegistry != nil {
		return t.persistRegistry(data)
	}
	dir := filepath.Dir(t.RegistryPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("chat: creating registry dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".registry-*")
	if err != nil {
		return fmt.Errorf("chat: writing registry: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing registry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing registry: %w", err)
	}
	if err := os.Rename(tmp.Name(), t.RegistryPath); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chat: writing registry: %w", err)
	}
	return nil
}

func (t *Topics) mapOrEmpty() map[string]int64 {
	if t.topics == nil {
		return map[string]int64{}
	}
	return t.topics
}

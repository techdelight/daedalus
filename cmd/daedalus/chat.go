// Copyright (C) 2026 Techdelight BV

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/techdelight/daedalus/core"
	"github.com/techdelight/daedalus/internal/chat"
	"github.com/techdelight/daedalus/internal/chat/telegram"
	"github.com/techdelight/daedalus/internal/config"
	"github.com/techdelight/daedalus/internal/control"
)

// manageChat dispatches `daedalus chat` — the phone interface's process
// (docs/chat-interface-plan.md). Bare `daedalus chat` is LIVE mode (Phase
// 2): the Telegram notifier, exactly what Phase 1's loud refusal promised.
// `--dry-run` keeps its Phase 1 behaviour byte for byte and needs none of
// the three chat keys (§4.4 test 9: Phase 1's mode must not acquire Phase
// 2's dependencies).
func manageChat(cfg *core.Config) error {
	args := cfg.ChatArgs
	dryRun := false
	cursor := filepath.Join(cfg.DataDir, "chat", "cursor")
	poll := chat.DefaultPoll
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "help", "--help", "-h":
			printChatUsage()
			return nil
		case "--dry-run":
			dryRun = true
		case "--cursor":
			if i+1 >= len(args) {
				return fmt.Errorf("chat: --cursor needs a path")
			}
			i++
			cursor = args[i]
		case "--poll":
			if i+1 >= len(args) {
				return fmt.Errorf("chat: --poll needs a duration (e.g. 2s)")
			}
			i++
			d, err := time.ParseDuration(args[i])
			if err != nil {
				return fmt.Errorf("chat: --poll %q: %w", args[i], err)
			}
			poll = d
		default:
			printChatUsage()
			return fmt.Errorf("chat: unknown argument %q", args[i])
		}
	}
	// SIGTERM/SIGINT end the loop between rows, after the cursor for the last
	// delivered row is persisted — exactly-once across a kill/restart is what
	// both drills assert.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if !dryRun {
		return runLiveChat(ctx, cfg, cursor, poll)
	}

	// The HUMAN socket, via the same auto-spawning path `daedalus task` uses.
	// The chat process never holds agent authority (requirement R4.2); the D4
	// events read is refused outright on the agent listener.
	api, err := controlClient(cfg)
	if err != nil {
		return err
	}
	tailer := &chat.Tailer{
		Source:     api,
		CursorPath: cursor,
		Poll:       poll,
		Out:        os.Stdout,
		Info:       os.Stderr,
	}
	return tailer.Run(ctx)
}

// runLiveChat is live mode — the messenger Phase 1's refusal promised
// (design §4.2: bare `daedalus chat` is live mode). The wiring order is
// law: config → control client → Topics.Start → digest → drainer → tailer
// (§4.2) — config FIRST, so a missing key refuses before anything spawns,
// and Start before the tailer because Start classifies the registry×cursor
// pair as one snapshot (§3.2).
func runLiveChat(ctx context.Context, cfg *core.Config, cursor string, poll time.Duration) error {
	appCfg, err := config.LoadAppConfig(cfg.ScriptDir)
	if err != nil {
		return fmt.Errorf("chat: reading config.json: %w", err)
	}
	chatCfg, err := chat.ConfigFromApp(appCfg)
	if err != nil {
		return err
	}
	api, err := controlClient(cfg)
	if err != nil {
		return err
	}
	tg := telegram.NewClient(chatCfg.BotToken)
	// The drill's seam: the scripted half runs this process against a fake
	// Telegram HTTP server (design §4.5), same lever family as
	// DAEDALUS_CONTROL_FAKE_RUNNER. Live operation never sets it.
	if base := os.Getenv("DAEDALUS_CHAT_TELEGRAM_BASE"); base != "" {
		tg.BaseURL = base
		// Said out loud, like the fake-runner lever it imitates: a var left
		// exported after a drill session would otherwise point a production
		// bot at nowhere and the operator would see only silence. The URL
		// identifies the redirect; the token never appears (R4.3).
		fmt.Fprintf(os.Stderr, "chat: Telegram base overridden to %s (DAEDALUS_CHAT_TELEGRAM_BASE) — drill use only\n", base)
	}
	pending := func(context.Context) ([]control.Task, error) { return api.PendingApprovals() }
	topics := &chat.Topics{
		Group: chatCfg.ForumGroup,
		// The registry lives beside the cursor IN USE — derived from the
		// --cursor flag, never fixed at the default, so one flag cannot move
		// one file and manufacture a false loss state (§4.2).
		RegistryPath:     filepath.Join(filepath.Dir(cursor), "registry.json"),
		CursorPath:       cursor,
		Sender:           tg,
		LatestSeq:        func(ctx context.Context) (int64, error) { return chat.LatestSeq(ctx, api) },
		PendingApprovals: pending,
		Info:             os.Stderr,
	}
	if err := topics.Start(ctx); err != nil {
		return err
	}
	if err := chat.RunDigest(ctx, api, topics, pending, cursor); err != nil {
		return err
	}
	drainer := &chat.Drainer{Source: tg, Allowed: chatCfg.Allowed, Info: os.Stderr}
	go func() {
		// The drainer sends nothing and touches no registry, so §3.1's
		// single-goroutine contract on Topics holds without a lock (§4.2);
		// its only exits are ctx cancellation, which ends the tailer too.
		_ = drainer.Run(ctx)
	}()
	notifier := &chat.Notifier{Topics: topics, Lookup: api.TaskStatus, Info: os.Stderr}
	tailer := &chat.Tailer{
		Source:     api,
		CursorPath: cursor,
		Poll:       poll,
		Out:        os.Stdout,
		Info:       os.Stderr,
		Deliver:    func(g control.GlobalEvent) { notifier.Deliver(ctx, g) },
	}
	return tailer.Run(ctx)
}

func printChatUsage() {
	fmt.Println("Usage: daedalus chat [--dry-run] [--cursor <path>] [--poll <duration>]")
	fmt.Println()
	fmt.Println("  The chat interface's notifier (docs/chat-interface-plan.md). Bare")
	fmt.Println("  `daedalus chat` is LIVE mode: delivers notifications to Telegram,")
	fmt.Println("  one topic per project — needs chat-bot-token, chat-allowlist and")
	fmt.Println("  chat-forum-group in config.json (docs/chat-operator-setup.md).")
	fmt.Println()
	fmt.Println("  --dry-run prints to stdout instead and needs none of the keys:")
	fmt.Println("  one tab-separated line per event —")
	fmt.Println("      seq  verdict  kind  entity  to-state  task  project  note")
	fmt.Println("  — where verdict is the notify/ignore classification from")
	fmt.Println("  docs/chat-events-inventory.md.")
	fmt.Println()
	fmt.Println("  --dry-run            print, do not send; no Telegram config needed")
	fmt.Printf("  --cursor <path>      cursor file (default <data-dir>/chat/cursor)\n")
	fmt.Printf("  --poll <duration>    poll cadence (default %s; see DefaultPoll for why)\n", chat.DefaultPoll)
	fmt.Println()
	fmt.Println("  A missing cursor file starts at the LATEST seq, never zero (plan D4):")
	fmt.Println("  a cold start has no claim to history it never saw. Restarts resume")
	fmt.Println("  from the persisted cursor — no loss, no flood.")
}

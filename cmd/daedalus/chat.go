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
)

// manageChat dispatches `daedalus chat` — the phone interface's process
// (docs/chat-interface-plan.md). Phase 1 ships ONLY `--dry-run`: the event
// tailer printing to stdout with a persisted cursor and the notify/ignore
// classification, no messenger attached. Refusing anything else loudly is
// deliberate — a bare `daedalus chat` that silently did the dry-run would
// become a different command in Phase 2, under the operator's feet.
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
	if !dryRun {
		printChatUsage()
		return fmt.Errorf("chat: only --dry-run exists yet — the messenger is Phase 2 of docs/chat-interface-plan.md")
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
	// SIGTERM/SIGINT end the loop between rows, after the cursor for the last
	// printed row is persisted — which is what lets the Phase 1 drill assert
	// exactly-once across a kill/restart.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return tailer.Run(ctx)
}

func printChatUsage() {
	fmt.Println("Usage: daedalus chat --dry-run [--cursor <path>] [--poll <duration>]")
	fmt.Println()
	fmt.Println("  The chat interface's notifier, without a messenger (Phase 1 of")
	fmt.Println("  docs/chat-interface-plan.md): tails the control plane's event log to")
	fmt.Println("  stdout, one tab-separated line per event —")
	fmt.Println("      seq  verdict  kind  entity  to-state  task  project  note")
	fmt.Println("  — where verdict is the notify/ignore classification from")
	fmt.Println("  docs/chat-events-inventory.md.")
	fmt.Println()
	fmt.Println("  --dry-run            required; the only mode that exists yet")
	fmt.Printf("  --cursor <path>      cursor file (default <data-dir>/chat/cursor)\n")
	fmt.Printf("  --poll <duration>    poll cadence (default %s; see DefaultPoll for why)\n", chat.DefaultPoll)
	fmt.Println()
	fmt.Println("  A missing cursor file starts at the LATEST seq, never zero (plan D4):")
	fmt.Println("  a cold start has no claim to history it never saw. Restarts resume")
	fmt.Println("  from the persisted cursor — no loss, no flood.")
}

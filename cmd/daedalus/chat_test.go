// Copyright (C) 2026 Techdelight BV

package main

// §4.4 test 9, the refusal half: live mode with missing chat keys fails
// with §3.1's ONE error naming all three — and it fails BEFORE the control
// daemon is touched, which the empty data dir proves. The other half —
// `--dry-run` runs WITHOUT any of the three keys — is the Phase 1 drill's
// standing property (scripts/drill-chat-tailer.sh runs it against a
// config.json that has never held a chat key).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/techdelight/daedalus/core"
)

func TestChatLiveMode_MissingKeysRefuseAsOneError(t *testing.T) {
	scriptDir := t.TempDir()
	dataDir := t.TempDir()
	// A config.json with no chat keys at all — the post-upgrade file the
	// operator manual's caveat predicts.
	if err := os.WriteFile(filepath.Join(scriptDir, "config.json"), []byte(`{"version":"0.0.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &core.Config{DataDir: dataDir, ScriptDir: scriptDir, ChatArgs: nil}

	err := manageChat(cfg)
	if err == nil {
		t.Fatal("live mode with no chat keys must refuse")
	}
	for _, key := range []string{"chat-bot-token", "chat-allowlist", "chat-forum-group"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("the refusal does not name %s: %v", key, err)
		}
	}
	// Config is checked FIRST (§4.2's wiring order): no daemon was spawned,
	// no state was born.
	if _, serr := os.Stat(filepath.Join(dataDir, ".daedalus")); !os.IsNotExist(serr) {
		t.Error("the refusal touched the data dir — config must be checked before the control client")
	}
	if _, serr := os.Stat(filepath.Join(dataDir, "chat")); !os.IsNotExist(serr) {
		t.Error("the refusal created chat state")
	}
}

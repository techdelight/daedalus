// Copyright (C) 2026 Techdelight BV

package main

// config-carry's contract (chat-phase2-design.md §4.1), red-first: NEW-file
// keys win, every other OLD key carries verbatim — arrays included, plus
// one key the binary does not know, which is what keeps the merge a raw-map
// operation instead of core.AppConfig reborn as an enumerated list. An
// unreadable OLD fails loudly, because pre-flip that abort is what keeps
// the minimal NEW from ever becoming the active config.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConfigCarry_NewWinsOldCarriesVerbatim(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.json")
	newPath := filepath.Join(dir, "new.json")
	writeFile(t, oldPath, `{
  "version": "0.47.0",
  "data-dir": "/custom/data",
  "image-prefix": "mine/runner",
  "chat-bot-token": "123:AbC",
  "chat-allowlist": [111, 222],
  "chat-forum-group": -1001234567890,
  "auth-token": "tok",
  "future-key-the-binary-does-not-know": {"nested": true}
}`)
	// The minimal NEW setup.sh writes on upgrade: version, plus the one key
	// this run's flags set.
	writeFile(t, newPath, `{"version":"0.48.0","image-prefix":"flagged/runner"}`)

	if err := runConfigCarry([]string{oldPath, newPath}); err != nil {
		t.Fatalf("config-carry: %v", err)
	}
	raw, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("merged file is not JSON: %v\n%s", err, raw)
	}
	wants := map[string]string{
		"version":                             `"0.48.0"`,         // NEW wins: stamped fresh
		"image-prefix":                        `"flagged/runner"`, // NEW wins: this run's flag
		"data-dir":                            `"/custom/data"`,   // OLD carries
		"chat-bot-token":                      `"123:AbC"`,
		"chat-allowlist":                      `[111, 222]`, // an array — the key grep/sed could never carry
		"chat-forum-group":                    `-1001234567890`,
		"auth-token":                          `"tok"`,
		"future-key-the-binary-does-not-know": `{"nested": true}`,
	}
	for k, want := range wants {
		v, ok := got[k]
		if !ok {
			t.Errorf("merged file lost %q", k)
			continue
		}
		var wv, gv any
		if json.Unmarshal([]byte(want), &wv) != nil || json.Unmarshal(v, &gv) != nil {
			t.Fatalf("bad fixture for %q", k)
		}
		if string(mustJSON(t, wv)) != string(mustJSON(t, gv)) {
			t.Errorf("%q: got %s want %s", k, v, want)
		}
	}
}

func TestConfigCarry_UnreadableOldFailsLoudly(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.json")
	newPath := filepath.Join(dir, "new.json")
	// The trailing comma: survives a grep, kills a parser — the case the
	// manual's hand-edited config makes plausible.
	writeFile(t, oldPath, `{"data-dir": "/x",}`)
	newBytes := `{"version":"0.48.0"}`
	writeFile(t, newPath, newBytes)

	err := runConfigCarry([]string{oldPath, newPath})
	if err == nil {
		t.Fatal("an unreadable old config must fail the carry")
	}
	if !strings.Contains(err.Error(), "rerun the installer") {
		t.Errorf("the error does not tell the operator what to do: %v", err)
	}
	if got, _ := os.ReadFile(newPath); string(got) != newBytes {
		t.Errorf("the new file was touched on the failure path: %q", got)
	}
}

func TestConfigCarry_WantsExactlyTwoPaths(t *testing.T) {
	if err := runConfigCarry([]string{"one"}); err == nil {
		t.Fatal("one path must refuse")
	}
	if err := runConfigCarry([]string{"a", "b", "c"}); err == nil {
		t.Fatal("three paths must refuse")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

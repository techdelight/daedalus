// Copyright (C) 2026 Techdelight BV

package main

// config-carry is setup.sh's upgrade-merge instrument (chat-phase2-design.md
// §4.1): the installed binary carries every user-set config.json key from
// the old version's file into the new one, because the script's grep/sed
// idiom cannot — `chat-allowlist` is an array, and a hand-enumerated
// preserve-list is the repo's recurring defect. It operates on RAW JSON
// maps, never core.AppConfig: the typed struct knows all of today's keys
// and none of tomorrow's.
//
// The merge rule, verbatim from the design: every key present in NEW wins
// (`version` stamped fresh, plus the keys this run's CLI flags set — the
// minimal NEW setup.sh writes on upgrade); every other key in OLD carries
// forward verbatim, arrays included. It runs BEFORE the `current` flip and
// fails loudly on any error — an unreadable OLD included — so the minimal
// NEW can never become the active config.

import (
	"encoding/json"
	"fmt"
	"os"
)

func runConfigCarry(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("config-carry: want exactly two paths — daedalus config-carry <old-config.json> <new-config.json>")
	}
	oldPath, newPath := args[0], args[1]

	// json.RawMessage carries every value byte-for-byte: numbers keep their
	// spelling, arrays their shape, unknown keys their meaning.
	oldMap, err := readConfigMap(oldPath)
	if err != nil {
		// Loud, by design: a hand-edited config with a trailing comma
		// survives a grep and kills a real parser — the install must abort
		// with `current` untouched, not proceed on the minimal NEW.
		return fmt.Errorf("config-carry: the old config is unreadable — fix it and rerun the installer: %w", err)
	}
	newMap, err := readConfigMap(newPath)
	if err != nil {
		return fmt.Errorf("config-carry: the new config is unreadable: %w", err)
	}

	for k, v := range oldMap {
		if _, present := newMap[k]; !present {
			newMap[k] = v
		}
	}

	out, err := json.MarshalIndent(newMap, "", "  ")
	if err != nil {
		return fmt.Errorf("config-carry: %w", err)
	}
	// A plain write, no temp+rename: pre-flip, this file sits in a directory
	// nothing resolves yet, and a rerun rewrites it wholesale (§4.1).
	if err := os.WriteFile(newPath, append(out, '\n'), 0o644); err != nil {
		return fmt.Errorf("config-carry: writing the merged config: %w", err)
	}
	return nil
}

func readConfigMap(path string) (map[string]json.RawMessage, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return m, nil
}

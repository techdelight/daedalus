// Copyright (C) 2026 Techdelight BV

package chat

import (
	"fmt"
	"strings"

	"github.com/techdelight/daedalus/core"
)

// Config is the chat interface's slice of config.json (design §3.1), read in
// the auth-token posture (requirement R4.3): entered once, never committed,
// never logged — in particular the bot token never appears in any error or
// log line this package writes.
type Config struct {
	// BotToken is the BotFather credential (key chat-bot-token).
	BotToken string
	// Allowlist is the Telegram user ids allowed to be ANSWERED (requirement
	// R4.1) — key chat-allowlist. Everyone else gets silence and a log line.
	Allowlist []int64
	// ForumGroup is the forum supergroup's chat id (key chat-forum-group, D5).
	ForumGroup int64
}

// ConfigFromApp extracts the three chat keys. A missing key fails as ONE
// actionable error naming all three and where they go — not three successive
// failures (design §3.1).
func ConfigFromApp(app core.AppConfig) (Config, error) {
	var missing []string
	cfg := Config{}
	if app.ChatBotToken == nil || *app.ChatBotToken == "" {
		missing = append(missing, "chat-bot-token")
	} else {
		cfg.BotToken = *app.ChatBotToken
	}
	if len(app.ChatAllowlist) == 0 {
		missing = append(missing, "chat-allowlist")
	} else {
		cfg.Allowlist = app.ChatAllowlist
	}
	if app.ChatForumGroup == nil || *app.ChatForumGroup == 0 {
		missing = append(missing, "chat-forum-group")
	} else {
		cfg.ForumGroup = *app.ChatForumGroup
	}
	if len(missing) > 0 {
		// The location words are pinned by a test, like the notices (design
		// §4.1): this error reaches every operator at failure time — the
		// manual only reaches the one who has it open — so it names the file
		// the binary actually reads. "Entered once" is true because the
		// installer's config-carry merge ships in the same milestone.
		return Config{}, fmt.Errorf(
			"chat: config.json is missing %s — the chat interface needs all three keys: "+
				"chat-bot-token (the BotFather credential), chat-allowlist (telegram user ids "+
				"allowed to be answered), chat-forum-group (the forum supergroup's chat id). "+
				"They live in the ACTIVE version's config.json — <prefix>/current/config.json, "+
				"beside the daedalus binary's real path — same posture as auth-token: "+
				"entered once, never committed",
			strings.Join(missing, ", "))
	}
	return cfg, nil
}

// Allowed reports whether a sender id is on the allowlist (R4.1). The check
// runs before any routing and ignores everything else about the update
// (plan invariant 3).
func (c Config) Allowed(userID int64) bool {
	for _, id := range c.Allowlist {
		if id == userID {
			return true
		}
	}
	return false
}

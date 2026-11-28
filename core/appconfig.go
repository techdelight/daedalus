// Copyright (C) 2026 Techdelight BV

package core

// AppConfig holds optional application-level configuration loaded from config.json.
// Pointer fields distinguish "not set" (nil) from zero values.
type AppConfig struct {
	Version         *string `json:"version,omitempty"`
	DataDir         *string `json:"data-dir,omitempty"`
	Debug           *bool   `json:"debug,omitempty"`
	ImagePrefix     *string `json:"image-prefix,omitempty"`
	ContainerPrefix *string `json:"container-prefix,omitempty"` // override for parallel test installs
	LogFile         *string `json:"log-file,omitempty"`
	Runner          *string `json:"runner,omitempty"`
	Persona         *string `json:"persona,omitempty"`
	Agent           *string `json:"agent,omitempty"` // legacy: maps to Runner for backward compat
	AuthToken       *string `json:"auth-token,omitempty"`
	AuthExpiry      *int    `json:"auth-expiry,omitempty"` // session expiry in hours

	// The chat interface's three keys (chat-interface requirements R4.1/R4.3,
	// plan D5; read by internal/chat.ConfigFromApp). Same posture as
	// auth-token: entered once, never committed, never logged. They are NOT
	// mapped into core.Config by ApplyAppConfig — only `daedalus chat` reads
	// them, straight off this struct.
	ChatBotToken   *string `json:"chat-bot-token,omitempty"`
	ChatAllowlist  []int64 `json:"chat-allowlist,omitempty"`
	ChatForumGroup *int64  `json:"chat-forum-group,omitempty"`
}

// ApplyAppConfig sets fields on cfg from app only when the cfg field is still
// at its zero value (CLI/env already won). Follows the applyDefaultFlags pattern.
func ApplyAppConfig(cfg *Config, app AppConfig) {
	if cfg.DataDir == "" && app.DataDir != nil {
		cfg.DataDir = *app.DataDir
	}
	if !cfg.Debug && app.Debug != nil {
		cfg.Debug = *app.Debug
	}
	if cfg.ImagePrefix == "techdelight/claude-runner" && app.ImagePrefix != nil {
		cfg.ImagePrefix = *app.ImagePrefix
	}
	if cfg.ContainerPrefix == "" && app.ContainerPrefix != nil {
		cfg.ContainerPrefix = *app.ContainerPrefix
	}
	if cfg.LogFile == "" && app.LogFile != nil {
		cfg.LogFile = *app.LogFile
	}
	if cfg.Runner == "" && app.Runner != nil {
		cfg.Runner = *app.Runner
	}
	if cfg.Persona == "" && app.Persona != nil {
		cfg.Persona = *app.Persona
	}
	// Legacy: "agent" in config.json maps to Runner for backward compat
	if cfg.Runner == "" && app.Agent != nil {
		cfg.Runner = *app.Agent
	}
	if cfg.AuthToken == "" && app.AuthToken != nil {
		cfg.AuthToken = *app.AuthToken
	}
	if cfg.AuthExpiry == 0 && app.AuthExpiry != nil {
		cfg.AuthExpiry = *app.AuthExpiry
	}
}

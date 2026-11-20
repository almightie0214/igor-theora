package main

import (
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

var providerPresets = map[string]func(*codex.Auth) codex.Options{
	"codex":       codex.CodexOptions,
	"claude":      claude.Options,
	"xai":         func(*codex.Auth) codex.Options { return codex.XAIOptions() },
	"coral":       func(*codex.Auth) codex.Options { return codex.CoralOptions() },
	"hive":        func(*codex.Auth) codex.Options { return codex.HiveOptions() },
	"tokenharbor": func(*codex.Auth) codex.Options { return codex.TokenHarborOptions() },
	"vertex":      func(*codex.Auth) codex.Options { return codex.VertexOptions() },
}

func providerOptions(name string, auth *codex.Auth) codex.Options {
	return providerPresets[name](auth)
}

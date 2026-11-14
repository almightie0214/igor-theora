package codex

// CacheRates returns cache read and write multipliers relative to uncached input.
// Unknown models use conservative TTL-cache rates for retention budgets.
func CacheRates(provider, model string) (read, write float64, known bool) {
	switch provider + "/" + model {
	case "claude/claude-fable-5-1", "claude/claude-fable-5-2":
		return 0.025, 1.25, true
	case "claude/claude-opus-5-5", "claude/claude-sonnet-5-5":
		return 0.05, 1.25, true
	case "claude/claude-haiku-5-5":
		return 0.1, 1.25, true
	case "xai/grok-4.7":
		return 0.25, 1, true
	case "hive/deepseek-ai/deepseek-v4.1-flash-1017":
		return 0.03, 1, true
	case "hive/zai-org/glm-5.3-flash":
		return 0.2, 1, true
	case "codex/gpt-6.1-sol":
		return 0.05, 1, true
	default:
		return 0.1, 1.25, false
	}
}

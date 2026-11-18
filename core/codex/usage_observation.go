package codex

// add combines two observations; a total is known only if both observations are known.
func (u *Usage) add(next Usage) {
	u.Input += next.Input
	u.Output += next.Output
	u.CachedInput += next.CachedInput
	u.CacheWrite5m += next.CacheWrite5m
	u.CacheWrite1h += next.CacheWrite1h
	u.Known.Input = u.Known.Input && next.Known.Input
	u.Known.Output = u.Known.Output && next.Known.Output
	u.Known.CachedInput = u.Known.CachedInput && next.Known.CachedInput
	u.Known.CacheWrite5m = u.Known.CacheWrite5m && next.Known.CacheWrite5m
	u.Known.CacheWrite1h = u.Known.CacheWrite1h && next.Known.CacheWrite1h
}

func (u *Usage) observe(input, output, cached *int) {
	if input != nil {
		u.Input, u.Known.Input = *input, true
	}
	if output != nil {
		u.Output, u.Known.Output = *output, true
	}
	if cached != nil {
		u.CachedInput, u.Known.CachedInput = *cached, true
	}
}

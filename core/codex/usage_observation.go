package codex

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

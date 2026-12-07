package sandbox

import "context"

// Linux srt keeps no write grants after a sandbox closes.
func Forget(context.Context, ...string) error { return nil }

func ForgetStale(context.Context, ...string) error { return nil }

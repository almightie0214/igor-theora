package sandbox

import "context"

// Linux srt keeps no write grants after a sandbox closes.
func Forget(context.Context, ...string) error { return nil }

func ForgetMissing(context.Context) error { return nil }

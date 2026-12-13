package sandbox

import (
	"context"
	"errors"
)

// Linux srt keeps no write grants after a sandbox closes.
func Forget(context.Context, ...string) error { return nil }

func ForgetUnder(context.Context, ...string) error { return nil }

func accessError(_ string, err error) error { return err }
func (d *AccessDenied) Grant() error {
	return errors.New("Windows에서만 사용할 수 있습니다")
}

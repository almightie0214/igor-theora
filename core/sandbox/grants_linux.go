package sandbox

import (
	"context"
	"errors"
	"time"
)

// Linux srt keeps no write grants after a sandbox closes.
func Forget(context.Context, time.Duration, ...string) error { return nil }

func ForgetUnder(context.Context, time.Duration, ...string) error { return nil }

func (d *AccessDenied) Grant() error {
	return errors.New("Windows에서만 사용할 수 있습니다")
}

func requestedTargets(Policy) grantTargets { return nil }
func verifyGrantTarget(string, string) (bool, error) {
	return false, errors.New("Windows에서만 사용할 수 있습니다")
}

func CheckVolumeWrite(string) error { return nil }
func directoryID(string) (string, error) {
	return "", errors.New("Windows에서만 사용할 수 있습니다")
}

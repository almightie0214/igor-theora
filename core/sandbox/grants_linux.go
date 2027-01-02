package sandbox

import (
	"context"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Linux srt keeps no write grants after a sandbox closes.
func Forget(context.Context, time.Duration, ...string) error { return nil }

func ForgetUnder(context.Context, time.Duration, ...string) error { return nil }

func (d *AccessDenied) Grant() error {
	return lang.Errorf("Windows에서만 사용할 수 있습니다")
}

func requestedTargets(Policy) grantTargets { return nil }
func verifyGrantTarget(string, string) (bool, error) {
	return false, lang.Errorf("Windows에서만 사용할 수 있습니다")
}

func CheckVolumeWrite(string) error { return nil }

// A sandbox on Linux reads what the person reads.
func NeedsReadGrant(string) bool { return false }

func directoryID(string) (string, error) {
	return "", lang.Errorf("Windows에서만 사용할 수 있습니다")
}

func multipleLinks(error) bool { return false }

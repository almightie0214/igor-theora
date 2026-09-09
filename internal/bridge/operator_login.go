package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/studio"
)

var errForeignAttempt = errors.New("attempt not owned by session")

// loginHandoff is only the direct begin response. It is never retained for
// replay; OAuthLogin intentionally cannot be marshaled by generic queries.
type loginHandoff struct {
	ID  string
	URL string
}

func (loginHandoff) String() string   { return "[redacted]" }
func (loginHandoff) GoString() string { return "[redacted]" }

func (h *OperatorCommands) loginCommand(ctx context.Context, c operatorCommand) (any, error) {
	if c.Action != "begin" && !h.attempts[c.Attempt] {
		return nil, errForeignAttempt
	}
	if h.acquisition == nil {
		a, err := studio.NewCodexAcquisition(h.store)
		if err != nil {
			return nil, studio.ErrUnavailable
		}
		h.acquisition = a
	}
	switch c.Action {
	case "begin":
		login, err := h.acquisition.Begin(ctx, c.Account, c.Revision)
		if err != nil {
			return nil, err
		}
		h.attempts[login.ID] = true
		return loginHandoff{login.ID, login.URL}, nil
	case "cancel":
		return h.acquisition.Cancel(c.Attempt), nil
	default:
		return h.acquisition.Status(c.Attempt), nil
	}
}

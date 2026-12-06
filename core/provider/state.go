package provider

import (
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

type AccountState interface {
	Load(provider, account string) (codex.Quota, State, bool)
	Save(provider, account string, q codex.Quota, s State) error
}

type State struct {
	Rejected         string               `json:"rejected,omitempty"`
	RejectedStatus   int                  `json:"rejected_status,omitzero"`
	RejectedRevision string               `json:"rejected_revision,omitempty"`
	Exhausted        string               `json:"exhausted,omitempty"`
	ExhaustedStatus  int                  `json:"exhausted_status,omitzero"`
	ExhaustedUntil   time.Time            `json:"exhausted_until,omitzero"`
	Unsupported      map[string]time.Time `json:"unsupported"`
}

func (a *account) save() {
	if err := a.pool.states.Save(a.provider, a.key, a.quota, a.state); err != nil {
		a.pool.mu.Lock()
		defer a.pool.mu.Unlock()
		fmt.Fprintf(a.pool.progress, "%s/%s 계정 상태 저장 실패: %q\n", a.provider, a.key, err.Error())
	}
}

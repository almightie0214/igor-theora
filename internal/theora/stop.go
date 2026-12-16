package theora

import "github.com/almightie0214/igor-theora/core/store"

func (a *consoleAPI) signalStop(id string, req store.StopRequest) error {
	sent, err := a.db.RequestStop(id, req)
	if err == nil && !sent {
		return &apiError{409, "실행 중인 작업이 없습니다."}
	}
	return err
}

package theora

func (a *consoleAPI) signalStop(id string) error {
	sent, err := a.db.RequestStop(id)
	if err == nil && !sent {
		return &apiError{409, "실행 중인 작업이 없습니다."}
	}
	return err
}

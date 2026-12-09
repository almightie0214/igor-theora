package main

import (
	"fmt"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func signalStop(home, id string) error {
	event, err := fileio.OpenEventSender(home, "stop", id)
	if err != nil {
		return err
	}
	if event == nil {
		return &apiError{409, fmt.Sprintf("도는 하네스 없음: %s", id)}
	}
	defer event.Close()
	return event.Signal()
}

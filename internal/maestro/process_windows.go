package maestro

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// The owned Bridge receives shutdown through its private stdin pipe. Sharing
// Maestro's console would deliver operator interrupts to both processes and
// race Bridge's input close against Maestro's matching shutdown command.
var bridgeProcessAttributes = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}

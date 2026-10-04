package maestro

import (
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// The owned Bridge receives shutdown through its private stdin pipe. Sharing
// Maestro's console would deliver operator interrupts to both processes and
// race Bridge's input close against Maestro's matching shutdown command.
var bridgeProcessAttributes = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}

func inheritAPISession(command *nativeprocess.Cmd, channel *os.File) uintptr {
	attributes := *command.SysProcAttr
	attributes.AdditionalInheritedHandles = append(append([]syscall.Handle{}, attributes.AdditionalInheritedHandles...), syscall.Handle(channel.Fd()))
	command.SysProcAttr = &attributes
	return channel.Fd()
}

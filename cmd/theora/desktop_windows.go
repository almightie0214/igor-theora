package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

func desktopConsole() (uint32, error) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	window, _, _ := kernel.NewProc("GetConsoleWindow").Call()
	if window == 0 {
		return 0, nil
	}
	var processes [2]uint32
	count, _, err := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)))
	if count == 0 {
		return 0, fmt.Errorf("read console processes: %w", err)
	}
	return uint32(count), nil
}

func desktopHide() error {
	window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	if window != 0 {
		// ShowWindow returns the previous visibility, not a success status.
		windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow").Call(window, 0)
	}
	return nil
}

func desktopNotice(text string) error {
	message, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return fmt.Errorf("encode desktop notice: %w", err)
	}
	title := [...]uint16{'T', 'h', 'e', 'o', 'r', 'a', 0}
	result, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(&title[0])), 0x10)
	if result == 0 {
		return fmt.Errorf("show desktop notice: %w", err)
	}
	return nil
}

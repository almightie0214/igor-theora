package codex

import (
	"debug/pe"
	"fmt"

	"golang.org/x/sys/windows"
)

func platformDetails() platform {
	v := windows.RtlGetVersion()
	var arch string
	var process, native uint16
	if windows.IsWow64Process2(windows.CurrentProcess(), &process, &native) == nil {
		switch native {
		case pe.IMAGE_FILE_MACHINE_AMD64:
			arch = "amd64"
		case pe.IMAGE_FILE_MACHINE_ARM64:
			arch = "arm64"
		}
	}
	return platform{name: "Windows", version: fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber), arch: arch}
}

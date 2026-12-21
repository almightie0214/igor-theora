package codex

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

func platformDetails() platform {
	var u unix.Utsname
	var arch string
	if unix.Uname(&u) == nil {
		arch = unix.ByteSliceToString(u.Machine[:])
	}
	// Output retains stdout even when lsb_release exits with a nonzero status.
	out, _ := exec.Command("lsb_release", "-a").Output()
	_, err := os.Stat("/etc/rpi-issue")
	return platform{arch: arch, lsb: string(out), raspberryPi: err == nil, files: readReleases}
}

func readReleases(yield func(releaseFile, string) bool) {
	for _, file := range linuxReleaseFiles {
		if data, err := os.ReadFile(file.path); err == nil && !yield(file, string(data)) {
			return
		}
	}
}

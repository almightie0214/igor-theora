package speech

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func detectHardware(ctx context.Context) hardware {
	h := hardware{Supported: supportedHardware()}
	if runtime.GOARCH != "amd64" {
		return h
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader,nounits")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	data, err := cmd.Output()
	if err != nil {
		return h
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, size, ok := strings.Cut(line, ",")
		if !ok {
			continue
		}
		mb, err := strconv.Atoi(strings.TrimSpace(size))
		if err != nil || mb <= h.VRAMMB {
			continue
		}
		h.HasCUDA, h.GPUName, h.VRAMMB = true, strings.TrimSpace(name), mb
	}
	return h
}

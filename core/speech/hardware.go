package speech

import "runtime"

type hardware struct {
	HasCUDA   bool   `json:"has_cuda"`
	GPUName   string `json:"gpu_name"`
	VRAMMB    int    `json:"vram_mb"`
	Supported bool   `json:"supported"`
}

func supportedHardware() bool {
	return (runtime.GOOS == "windows" || runtime.GOOS == "linux") && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

package sandbox

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Start passes network.allowLocalBinding, which srt accepts only from an
// srt-win installed with --allow-loopback, so the sandbox reaches every
// loopback port and the srt proxy may listen on any of them. Windows refuses
// binds on excluded ports, and Hyper-V/WinNAT re-reserves 100-port blocks
// inside the dynamic port range at every boot or WSL start, so each Start
// picks ports that are free right now, outside the dynamic range if it can.
const proxyPorts = 64 // srt allows high-low <= 64; each session uses two

var dynamicPorts = sync.OnceValues(func() ([2]int, error) {
	out, err := exec.Command("netsh", "int", "ipv4", "show", "dynamicport", "tcp").Output()
	// The text is localized; the only numbers in it are the start and the count.
	nums := regexp.MustCompile(`\d+`).FindAllString(string(out), -1)
	if err != nil || len(nums) != 2 {
		return [2]int{}, fmt.Errorf("Windows 동적 포트 범위를 읽지 못함 (netsh int ipv4 show dynamicport tcp): %v %s", err, strings.TrimSpace(string(out)))
	}
	start, _ := strconv.Atoi(nums[0])
	count, _ := strconv.Atoi(nums[1])
	return [2]int{start, start + count - 1}, nil
})

// pickProxyPorts returns the highest run of proxyPorts loopback ports that
// bind right now: below the dynamic range, then above it, then inside it.
func pickProxyPorts() (int, int, error) {
	dynamic, err := dynamicPorts()
	if err != nil {
		return 0, 0, err
	}
	for _, span := range [][2]int{{1024, dynamic[0] - 1}, {dynamic[1] + 1, 65535}, dynamic} {
		run := 0
		for port := span[1]; port >= span[0]; port-- {
			l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
			if err != nil {
				run = 0
				continue
			}
			l.Close()
			if run++; run == proxyPorts {
				return port, port + proxyPorts - 1, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("srt 프록시에 쓸 빈 루프백 포트 %d개 연속 구간이 없음", proxyPorts)
}

// proxyPortClash reports srt failing to bind its proxy, as srt words it.
func proxyPortClash(err error) bool {
	text := err.Error()
	return strings.Contains(text, "No free port in range") || strings.Contains(text, "listen EACCES") || strings.Contains(text, "listen EADDRINUSE")
}

// startWithPorts hands srt ports that were free a moment ago. If another
// program took them before srt bound, it picks again while the pick changes.
func startWithPorts(start func(low, high int) (*Worker, error)) (*Worker, error) {
	tried, clash := 0, error(nil)
	for {
		low, high, err := pickProxyPorts()
		if err != nil {
			return nil, err
		}
		if low == tried {
			return nil, fmt.Errorf("srt 프록시 포트 %d-%d가 비어 있는데 srt가 포트를 잡지 못함: %w", low, high, clash)
		}
		w, err := start(low, high)
		if err == nil || !proxyPortClash(err) {
			return w, err
		}
		tried, clash = low, err
	}
}

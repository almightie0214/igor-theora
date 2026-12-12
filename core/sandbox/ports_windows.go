package sandbox

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Start passes network.allowLocalBinding, which srt accepts only from an
// srt-win installed with --allow-loopback, so the sandbox reaches every
// loopback port and the srt proxy may listen on any of them. srt binds its two
// proxy listeners to the lowest ports of the range it is given that are free,
// skipping ports in use, but it stops at a port it may not bind (listen
// EACCES): one Windows excludes (Hyper-V/WinNAT re-reserves 100-port blocks
// inside the dynamic port range at every boot or WSL start) or one another
// program holds exclusively on every address (SO_EXCLUSIVEADDRUSE, the default
// of a Java server). So each Start hands srt a block of proxyPorts ports that
// Windows does not exclude, read from netsh, and leaves a block that failed for
// the next one. Nothing is bound to find it: a trial bind would take a port
// another srt session of this or another process is binding at that moment.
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

// excludedPorts reads the TCP port ranges Windows refuses to bind right now.
func excludedPorts() ([][2]int, error) {
	out, err := exec.Command("netsh", "int", "ipv4", "show", "excludedportrange", "protocol=tcp").Output()
	// The text is localized; its only numbers are the start and end of each range.
	nums := regexp.MustCompile(`\d+`).FindAllString(string(out), -1)
	if err != nil || len(nums)%2 != 0 {
		return nil, fmt.Errorf("Windows 제외 포트 범위를 읽지 못함 (netsh int ipv4 show excludedportrange protocol=tcp): %v %s", err, strings.TrimSpace(string(out)))
	}
	var ranges [][2]int
	for i := 0; i < len(nums); i += 2 {
		start, _ := strconv.Atoi(nums[i])
		end, _ := strconv.Atoi(nums[i+1])
		ranges = append(ranges, [2]int{start, end})
	}
	return ranges, nil
}

// pickProxyPorts returns the highest block of proxyPorts ports that Windows does
// not exclude and that is not unusable: below the dynamic range, then above it,
// then inside it.
func pickProxyPorts(unusable map[int]bool) (int, int, error) {
	dynamic, err := dynamicPorts()
	if err != nil {
		return 0, 0, err
	}
	excluded, err := excludedPorts()
	if err != nil {
		return 0, 0, err
	}
	for _, span := range [][2]int{{1024, dynamic[0] - 1}, {dynamic[1] + 1, 65535}, dynamic} {
		for low := (span[1]+1)/proxyPorts*proxyPorts - proxyPorts; low >= span[0]; low -= proxyPorts {
			high := low + proxyPorts - 1
			if !unusable[low] && !slices.ContainsFunc(excluded, func(r [2]int) bool { return r[0] <= high && low <= r[1] }) {
				return low, high, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("srt 프록시에 쓸 루프백 포트 %d개 구간이 남지 않음 (모두 제외되었거나 사용 중)", proxyPorts)
}

// startWithPorts hands srt a block. A block srt cannot listen in is left for
// the next one: its free ports ran out (other srt sessions or programs listen
// on the rest), or a port in it may not be bound. Each pick reads the
// exclusions again, and each failure removes a block, so the start ends.
func startWithPorts(start func(low, high int) (*Worker, error)) (*Worker, error) {
	unusable := map[int]bool{}
	var clash error
	for {
		low, high, err := pickProxyPorts(unusable)
		if err != nil {
			return nil, errors.Join(err, clash)
		}
		w, err := start(low, high)
		if err == nil {
			return w, nil
		}
		text := err.Error()
		if !strings.Contains(text, "No free port in range") && !strings.Contains(text, "listen EADDRINUSE") && !strings.Contains(text, "listen EACCES") {
			return nil, err
		}
		unusable[low] = true
		clash = fmt.Errorf("srt 프록시 포트 %d-%d: %w", low, high, err)
	}
}

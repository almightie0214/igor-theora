package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

// srt-win lets the sandbox reach only these loopback ports, and every srt
// session's proxy listens on two of them. srt scans upward and gives up at the
// first port Windows has excluded (listen EACCES), so it gets only the run of
// ports that Windows can still hand out.
const proxyLow, proxyHigh = 60080, 60089

var liveSRT atomic.Int64 // srt processes this process started and that still run

type proxyRange struct{ low, high, free, held int }

// probeProxyPorts binds each port briefly and returns the longest run that is
// not excluded, with how many ports in it are free or held by someone.
func probeProxyPorts() proxyRange {
	var best, cur proxyRange
	for port := proxyLow; port <= proxyHigh; port++ {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if errors.Is(err, windows.WSAEACCES) {
			cur = proxyRange{}
			continue
		}
		if cur.low == 0 {
			cur = proxyRange{low: port}
		}
		cur.high = port
		if err == nil {
			l.Close()
			cur.free++
		} else {
			cur.held++
		}
		if cur.high-cur.low > best.high-best.low || best.low == 0 {
			best = cur
		}
	}
	return best
}

// proxyPortClash reports srt failing to bind its proxy, as srt words it.
func proxyPortClash(err error) bool {
	text := err.Error()
	return strings.Contains(text, "No free port in range") || strings.Contains(text, "listen EACCES") || strings.Contains(text, "listen EADDRINUSE")
}

// startWithPorts hands srt only ports Windows has not excluded, waits while
// other programs hold them, and retries only after the ports changed.
func startWithPorts(ctx context.Context, start func(low, high int) (*Worker, error)) (*Worker, error) {
	var tried proxyRange
	var clash error
	for {
		r := probeProxyPorts()
		if r.low == 0 || r.high == r.low {
			return nil, fmt.Errorf("srt 프록시 포트 %d-%d 중 쓸 수 있는 포트가 두 개가 안 됨: Windows 제외 범위에 걸림 (netsh int ipv4 show excludedportrange protocol=tcp)", proxyLow, proxyHigh)
		}
		if clash != nil {
			if r == tried {
				return nil, fmt.Errorf("srt 프록시 포트 %d-%d 상태가 그대로인데 srt가 포트를 잡지 못함: %w", r.low, r.high, clash)
			}
			clash = nil
		}
		if r.free < 2 {
			// Each of our live srt sessions holds two ports. Waiting only on
			// ourselves could wait on a worker that waits on this one.
			if own := liveSRT.Load(); int64(r.held) <= 2*own {
				return nil, fmt.Errorf("srt 프록시 포트 %d-%d가 모두 차 있고 이 프로세스의 워커 %d개가 쥐고 있음", r.low, r.high, own)
			}
			// ponytail: polls once a second; Windows has no cross-process signal for a port release.
			// Two processes waiting on each other's ports would wait forever; rare enough to leave.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		w, err := start(r.low, r.high)
		if err == nil || !proxyPortClash(err) {
			return w, err
		}
		tried, clash = r, err
	}
}

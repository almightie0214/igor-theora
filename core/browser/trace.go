package browser

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Temporary: it writes down what goes between this package and the browser, to find why one does not answer in CI.
var trace = struct {
	sync.Mutex
	to    io.Writer
	begun time.Time
	shot  int
}{begun: time.Now()}

func init() {
	if path := os.Getenv("THEORA_BROWSER_TRACE"); path != "" {
		trace.to, _ = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	}
}

func note(format string, args ...any) {
	trace.Lock()
	defer trace.Unlock()
	if trace.to != nil {
		line := strings.TrimRight(fmt.Sprintf(format, args...), "\x00\n")
		fmt.Fprintf(trace.to, "%8.3f %s\n", time.Since(trace.begun).Seconds(), line[:min(len(line), 700)])
	}
}

// stuck writes down what the programs of the browser do while an answer does not come.
func stuck(method string) {
	trace.Lock()
	defer trace.Unlock()
	if trace.to == nil || trace.shot >= 4 {
		return
	}
	trace.shot++
	out, err := exec.Command("bash", "-c", `
uptime; free -m; df -h /dev/shm /tmp | cat
ps -eo pid,ppid,stat,pcpu,time,wchan:28,args --sort=pid | grep -v ' \[' | cut -c1-420
for p in $(pgrep -f 'msedge|chrome'); do
  echo "== $p $(tr '\0' ' ' < /proc/$p/cmdline | cut -c1-160)"
  sudo -n ps -L -o tid,stat,pcpu,wchan:28,comm -p $p
done`).CombinedOutput()
	fmt.Fprintf(trace.to, "---- %s does not answer: %v\n%s----\n", method, err, out)
}

type noted struct{ to io.Writer }

func (n noted) Write(p []byte) (int, error) {
	note("! %s", p)
	return n.to.Write(p)
}

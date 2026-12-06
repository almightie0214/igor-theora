package sandbox_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func checkSpawn(t *testing.T, w *sandbox.Worker, closeWorker bool) {
	t.Helper()
	script := `process.stderr.write('!');const child=require('child_process').spawn(process.execPath,['-e','setInterval(()=>{},10000)'],{stdio:'ignore'});process.stdin.once('data',b=>console.log(b.toString(),process.env.MCP_TEST,process.pid,child.pid))`
	received := make(chan string, 1)
	p, path, err := w.Spawn([]string{"node.exe", "-e", script}, map[string]string{"MCP_TEST": "value"}, "spawn.log", func(b []byte) { received <- string(b) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case chunk := <-received:
		raw, err := os.ReadFile(path)
		if err != nil || chunk != "!" || !strings.HasSuffix(string(raw), "!") {
			t.Fatalf("live stderr: %q %q %v", chunk, raw, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no stderr while child waited for stdin")
	}
	if _, err = io.WriteString(p, "hello"); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(p).ReadString('\n')
	var parent, child uint32
	if _, parse := fmt.Sscanf(line, "hello value %d %d", &parent, &child); err != nil || parse != nil || child == 0 {
		t.Fatalf("round trip %q: %v %v", line, err, parse)
	}
	ended := make(chan error, 1)
	go func() { _, err := p.Read(make([]byte, 1)); ended <- err }()
	if closeWorker {
		err = w.Close()
	} else {
		err = p.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err == nil {
		t.Fatal("read survived close")
	}
	checkGone(t, parent)
	checkGone(t, child)
	if closeWorker {
		return
	}
	checkSpawnExit(t, w)
}

func checkSpawnExit(t *testing.T, w *sandbox.Worker) {
	t.Helper()
	var streamed strings.Builder
	p, path, err := w.Spawn([]string{"node.exe", "-e", `process.stderr.write('x'.repeat(6000)+'fixture died');process.exitCode=7`}, nil, "spawn.log", func(chunk []byte) { streamed.Write(chunk) })
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(p)
	if err == nil || errors.Is(err, io.EOF) || strings.Contains(err.Error(), "fixture died") || !strings.Contains(err.Error(), "exit status 7") {
		t.Fatalf("exit reason: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || streamed.String() != strings.Repeat("x", 6000)+"fixture died" || string(raw) != "!"+streamed.String() {
		t.Fatalf("stderr stream and log: %d, %d bytes, %v", streamed.Len(), len(raw), err)
	}
}

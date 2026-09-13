package flow_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestMaestroProcessPeerConsumesConflictAndReplaysAfterCrash(t *testing.T) {
	directory, goal := flow.MaestroProcessConflictFixture(t)
	bin := t.TempDir()
	for _, name := range []string{"maestro", "bridge"} {
		command := exec.Command("go", "build", "-o", filepath.Join(bin, name+".exe"), "../../cmd/"+name)
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v %s", name, err, out)
		}
	}
	config := filepath.Join(bin, "api.json")
	if err := os.WriteFile(config, []byte(`{"Project":"p","Principal":"operator","AuthorityRevision":"policy","Mutations":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(bin, "maestro.log")
	log, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, filepath.Join(bin, "maestro.exe"), "--bridge-bin", filepath.Join(bin, "bridge.exe"), "--data-dir", directory, "--api-config", config, "--capacity", "8", "--local-no-auth")
	command.Stdout, command.Stderr = log, log
	if err := command.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); command.Wait() })
	first, child := waitProcessAnalysis(t, logPath, goal, 0)
	owned, err := os.FindProcess(child)
	if err != nil {
		t.Fatal(err)
	}
	if err := owned.Kill(); err != nil {
		t.Fatal(err)
	}
	owned.Release()
	second, next := waitProcessAnalysis(t, logPath, goal, child)
	if first != second {
		t.Fatal("restart created a second analysis", first, second)
	}
	last, err := os.FindProcess(next)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	command.Wait()
	waited := make(chan struct{})
	go func() { last.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		last.Kill()
		<-waited
		t.Fatal("Bridge did not drain on parent EOF")
	}
	t.Log("actual Maestro CLI -> private peer -> real Bridge HTTP Flow port -> durable conflict/analysis admission and UI projection; child crash reuses one analysis; seeded isolated conflict fixture, no Conductor/model execution")
}

func waitProcessAnalysis(t *testing.T, path string, goal flow.GoalID, oldChild int) (string, int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		origin, child := processAPIObservation(path)
		if origin != "" && child != 0 && child != oldChild {
			if id := queryProcessAnalysis(origin, goal); id != "" {
				return id, child
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	raw, _ := os.ReadFile(path)
	t.Fatalf("production conflict peer did not admit analysis: %s", raw)
	return "", 0
}

func processAPIObservation(path string) (origin string, child int) {
	raw, _ := os.ReadFile(path)
	for _, line := range strings.Split(string(raw), "\n") {
		var event struct {
			Event, Origin string
			PID           int
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		if event.Event == "bridge_api_listening" {
			origin, child = event.Origin, event.PID
		}
	}
	return
}

func queryProcessAnalysis(origin string, goal flow.GoalID) string {
	raw, _ := json.Marshal(struct {
		Project string
		Goal    flow.GoalID
		Limit   int
	}{"p", goal, 20})
	r, err := http.NewRequest("POST", origin+"/api/execution/query", strings.NewReader(string(raw)))
	if err != nil {
		return ""
	}
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Do(r)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return ""
	}
	var out struct {
		Maestro struct {
			Status string
			Data   []struct{ AnalysisNode string }
		}
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out) != nil || out.Maestro.Status != "ok" || len(out.Maestro.Data) != 1 {
		return ""
	}
	return out.Maestro.Data[0].AnalysisNode
}

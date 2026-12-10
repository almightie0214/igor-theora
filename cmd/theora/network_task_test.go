package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const networkCommand = "node packages.cjs"
const blockedNetworkLine = "네트워크 막힘: unneeded.test — 이 일에 필요한 접속으로 판정되지 않음 (필요 0.01, classifier)"
const networkOutcome = "Fetch the Node fixture and write the edition note"
const networkConstraint = "Use the package fixture"

type networkAudit struct {
	mu           sync.Mutex
	hits, judged map[string]int
	log          string
}

func networkJob(t *testing.T) (*consoleJob, *networkAudit) {
	t.Helper()
	n := &networkAudit{hits: map[string]int{}, judged: map[string]int{}}
	testdir.Upstream(t, func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		n.hits[r.URL.Hostname()]++
		n.mu.Unlock()
		io.WriteString(w, "package fixture")
	})
	home, profile := configuredHome(t)
	roles := allRoles(modelTarget("codex", "chat"))
	roles.Judge = []config.Target{modelTarget("codex", "classifier")}
	writeSettings(t, home, roles)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "packages.cjs"), testdir.FetchHosts([]string{"node-dist.test", "node-dist.test"}, []string{"unneeded.test"}, []string{"registry.npmjs.org", "registry.npmjs.org"}))
	if _, err := testdir.Git(repo, "add", "packages.cjs"); err != nil {
		t.Fatal(err)
	}
	if _, err := testdir.Git(repo, "commit", "-m", "Prepare package fixture"); err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(testdir.New(t), "task.json")
	testdir.WriteJSON(t, spec, map[string]any{"repo": repo, "base": "main", "title": "Edition note", "outcome": networkOutcome,
		"constraints": []string{networkConstraint}, "criteria": []map[string]string{{"text": "The note is ready", "verify": "review"}}})
	return &consoleJob{t: t, home: home, profile: profile, repo: repo, id: addTaskCLI(t, home, profile, spec)}, n
}
func (n *networkAudit) scores(t *testing.T) testdir.Answer {
	score := func(host string, needed, carries float64) testdir.Answer {
		return testdir.Check(testdir.CallReply("submit_scores", "needed", needed, "carries_data", carries), func(q codex.Request) {
			checkScoreSchema(t, q, "carries_data", "needed")
			type packet struct {
				State struct {
					Host, Work string
					Port       int
					Commands   []string "json:\"running_commands\""
				}
			}
			input, err := testdir.JSONInput[packet](q)
			s := input.State
			if err != nil || s.Host != host || s.Port != 80 || !slices.Equal(s.Commands, []string{networkCommand}) || !strings.Contains(s.Work, networkOutcome) || !strings.Contains(s.Work, networkConstraint) {
				t.Errorf("judge state: %+v (%v)", s, err)
			}
			n.mu.Lock()
			n.judged[s.Host]++
			n.mu.Unlock()
		})
	}
	return testdir.Steps(score("node-dist.test", 0.95, 0.01), score("unneeded.test", 0.01, 0.02))
}

type auditRow struct {
	Host, Reason string
	Port         int
	Rule, Allow  bool
	Time         time.Time
	Commands     []string `json:"running_commands"`
}

func (n *networkAudit) review(t *testing.T, j *consoleJob, q codex.Request) {
	for _, item := range q.Items {
		_, body, found := strings.Cut(item.Text, "# Task and gate evidence\n")
		if !found {
			continue
		}
		raw, _, _ := strings.Cut(body, "\n\n# Base to candidate diff")
		var facts struct{ Network []auditRow }
		if err := json.Unmarshal([]byte(raw), &facts); err != nil {
			t.Error(err)
			return
		}
		files, err := filepath.Glob(filepath.Join(j.home, "projects", "*", "runs", j.id+"-*", "network.jsonl"))
		if err != nil || len(files) != 1 {
			t.Errorf("connection log: %v %v", files, err)
			return
		}
		records, err := readNetworkLog(files[0])
		if err != nil || !reflect.DeepEqual(records, facts.Network) {
			t.Errorf("network log %v, err %v, reviewer %v", records, err, facts.Network)
			return
		}
		assertNetworkAudit(t, records)
		n.mu.Lock()
		n.log = files[0]
		n.mu.Unlock()
		return
	}
}

func readNetworkLog(path string) ([]auditRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []auditRow
	dec := json.NewDecoder(f)
	for {
		var row auditRow
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
}

func assertNetworkAudit(t *testing.T, rows []auditRow) {
	t.Helper()
	seen := map[string][]string{}
	for _, r := range rows {
		seen[r.Host] = append(seen[r.Host], fmt.Sprintf("%t/%t/%s", r.Rule, r.Allow, r.Reason))
		if r.Port != 80 || r.Reason == "" || r.Time.IsZero() || !slices.Equal(r.Commands, []string{networkCommand}) {
			t.Errorf("record: %+v", r)
		}
	}
	want := map[string][]string{
		"node-dist.test":     {"false/true/필요 0.95 · 데이터 0.01, classifier"},
		"unneeded.test":      {"false/false/" + strings.TrimPrefix(blockedNetworkLine, "네트워크 막힘: unneeded.test — "), "true/false/거부 규칙 web unneeded.test"},
		"registry.npmjs.org": {"true/true/허용 규칙 web registry.npmjs.org", "true/false/거부 규칙 web registry.npmjs.org"},
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("network decision transitions: %v, want %v", seen, want)
	}
}

func (n *networkAudit) check(t *testing.T) {
	t.Helper()
	n.mu.Lock()
	defer n.mu.Unlock()
	if !maps.Equal(n.judged, map[string]int{"node-dist.test": 1, "unneeded.test": 1}) || !maps.Equal(n.hits, map[string]int{"node-dist.test": 4, "registry.npmjs.org": 2}) {
		t.Errorf("judge %v, upstream %v", n.judged, n.hits)
	}
	if n.log == "" {
		t.Fatal("missing reviewer network evidence")
	}
	if _, err := os.Stat(n.log); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("finished network log: %v", err)
	}
}

func checkNetworkCommands(t *testing.T, view session.Transcript) {
	t.Helper()
	first, second := view.Commands[0], view.Commands[5]
	if first.Command != networkCommand || second.Command != networkCommand ||
		!slices.Equal(first.Network, []string{blockedNetworkLine}) || !slices.Contains(second.Network, "네트워크 막힘: unneeded.test — 거부 규칙 web unneeded.test") ||
		!slices.Contains(second.Network, "네트워크 막힘: registry.npmjs.org — 거부 규칙 web registry.npmjs.org") ||
		!slices.Contains(first.Tail, "package fixture|package fixture|403|package fixture|package fixture") {
		t.Fatalf("piece command network results: first=%+v second=%+v", first, second)
	}
}

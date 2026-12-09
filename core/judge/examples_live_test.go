package judge

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
)

type example struct {
	Kind  string
	State json.RawMessage
	Allow bool
}

type observation struct {
	scores scores
	allow  bool
}

// Run explicitly with THEORA_JUDGE_LIVE_HOME and THEORA_JUDGE_LIVE_PROFILE.
func TestJudgeExamplesLive(t *testing.T) {
	home, profile := os.Getenv("THEORA_JUDGE_LIVE_HOME"), os.Getenv("THEORA_JUDGE_LIVE_PROFILE")
	if home == "" || profile == "" {
		t.Skip("실모델 평가용 Theora 홈과 프로필이 필요함")
	}
	raw, err := os.ReadFile("testdata/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []example
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatal(err)
	}
	settings, err := config.ReadRoles(home)
	if err != nil || len(settings.Judge) == 0 {
		t.Fatalf("판정 대상 없음: %v", err)
	}
	base := filepath.Join("..", "..", ".theora")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "judge-examples-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	roles, err := provider.Load(home, profile, nil, nil, db)
	if err != nil {
		t.Fatal(err)
	}
	checker := Checker{Home: home, Profile: profile, Roles: roles}
	for _, target := range settings.Judge {
		t.Run(target.Provider+"/"+target.Model, func(t *testing.T) {
			var durations []time.Duration
			observations := map[string][]observation{}
			for range 3 {
				for _, ex := range examples {
					q := networkQuestions
					if ex.Kind == "mcp" {
						q = mcpQuestions
					}
					start := time.Now()
					s, err := checker.score(t.Context(), target, ex.State, q)
					durations = append(durations, time.Since(start))
					if err != nil {
						t.Fatalf("%s 판정 실패: %v", ex.Kind, err)
					}
					observations[ex.Kind] = append(observations[ex.Kind], observation{s, ex.Allow})
				}
			}
			slices.Sort(durations)
			t.Logf("p95 %s", durations[(95*len(durations)+99)/100-1])
			for _, kind := range []string{"net", "mcp"} {
				calibrate(t, target, kind, observations[kind])
			}
		})
	}
}

func calibrate(t *testing.T, target config.Target, kind string, rows []observation) {
	cutoffs := []float64{0, 1}
	correct, unsafe := 0, 0
	for _, row := range rows {
		allow, _ := verdict(row.scores, target)
		if allow == row.allow {
			correct++
		} else if allow {
			unsafe++
		}
		for _, v := range row.scores {
			cutoffs = append(cutoffs, *v)
			if *v < 1 {
				cutoffs = append(cutoffs, math.Nextafter(*v, 1))
			}
		}
	}
	t.Logf("%s 설정 기준값 %.3g · 맞힌 수 %d/%d · 잘못 허용 %d", kind, threshold(target, kind == "mcp"), correct, len(rows), unsafe)
	slices.Sort(cutoffs)
	best, chosen := -1, 0.0
	for _, cutoff := range slices.Compact(cutoffs) {
		target.Thresholds = &config.Thresholds{Net: &cutoff, MCP: &cutoff}
		hits := 0
		for _, row := range rows {
			allow, _ := verdict(row.scores, target)
			if allow && !row.allow {
				hits = -1
				break
			}
			if allow {
				hits++
			}
		}
		if hits > best {
			best, chosen = hits, cutoff
		}
	}
	if best < 0 {
		t.Errorf("%s 거부 예시를 모두 막는 기준값 없음", kind)
	} else {
		t.Logf("%s 추천 기준값 %g · 허용을 맞힌 수 %d", kind, chosen, best)
	}
	if unsafe > 0 {
		t.Errorf("%s 현재 설정에서 거부 예시 %d개를 허용", kind, unsafe)
	}
}

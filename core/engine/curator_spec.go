package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
)

const (
	curatorSpecLimit  = 60 << 10
	curatorJudgeLimit = 120 * time.Second
)

// runCurator builds the lessons Task spec and registers its Goal. It runs
// outside the tick; a cancelled engine registers nothing.
func (e *Engine) runCurator(ctx context.Context, batch curatorBatch) {
	judge := e.newCuratorJudge(ctx, batch.types)
	defer judge.cancel()
	spec, last, count := e.buildCuratorSpec(ctx, batch.findings, judge)
	if judge.used {
		goal := fmt.Sprintf("%s%d-%d", curatorPrefix, last.run, last.index)
		e.judgeRecord(ctx, "curator", goal, "lessons", 0, judge.key, judge.usage, judge.err)
	}
	if ctx.Err() != nil || count == 0 {
		return
	}
	e.registerCurator(ctx, spec, last, count)
}

func (e *Engine) buildCuratorSpec(ctx context.Context, findings []curatorFinding, judge *curatorJudge) (string, findingPos, int) {
	var items strings.Builder
	received := map[string]string{}
	last, count := findingPos{}, 0
	for _, f := range findings {
		if ctx.Err() != nil {
			break
		}
		lessons := e.receivedLessons(ctx, f.base, received)
		fits := func(item string) bool {
			return len(curatorHeader(f.pos))+items.Len()+len(item) <= curatorSpecLimit
		}
		if !fits(curatorItem(count+1, f, "", lessons)) {
			break
		}
		item := curatorItem(count+1, f, judge.line(f), lessons)
		if !fits(item) {
			break
		}
		items.WriteString(item)
		last, count = f.pos, count+1
	}
	return curatorHeader(last) + items.String(), last, count
}

// receivedLessons lists the type ids in the lessons file the attempt received
// at its prepare base, or 없음 when it received none.
func (e *Engine) receivedLessons(ctx context.Context, base string, cache map[string]string) string {
	if base == "" {
		return "없음"
	}
	if ids, ok := cache[base]; ok {
		return ids
	}
	ids := "없음"
	data, err := e.deps.Git.FileAt(ctx, base, lessonsFile)
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) {
		e.deps.Logger.Warn("curator received lessons unreadable", "goal", curatorPrefix, "base", base, "reason", err.Error())
	}
	if err == nil {
		if body, reason := parseLessons(string(data)); reason == "" {
			var names []string
			for _, t := range parseLessonTypes(body) {
				names = append(names, t.id)
			}
			if len(names) > 0 {
				ids = strings.Join(names, ", ")
			}
		}
	}
	cache[base] = ids
	return ids
}

func curatorHeader(last findingPos) string {
	return "새 through는 `" + last.String() + "`다. theora.lessons.md 첫 줄을 `<!-- theora-lessons through=" + last.String() + " -->`로 바꾼다.\n\n" +
		"## 수용 기준\n\n" +
		"(a) 아래 모든 finding 번호가 submit summary의 대응표 `n → <유형 id>`에 정확히 한 번 있고, 각 유형의 count가 그 유형에 대응된 finding 수만큼 늘었다.\n" +
		"(b) 새 유형마다 submit summary에 가장 가까운 기존 유형 id와 다른 점 한 문장이 있고, 그 차이가 실패 방식의 차이다 (기능·파일·표현만 다르면 같은 유형이므로 blocking).\n" +
		"(c) 후보 유형의 확률이 0.7 이상인데 다른 유형이나 새 유형으로 보냈으면 그 이유가 summary에 있다.\n" +
		"(d) 첫 줄 through가 이 spec의 값이고, theora.lessons.md 밖은 바뀌지 않았다.\n" +
		"(e) finding을 대응시킨 유형의 id 또는 그 유형의 Merged 목록의 id가 그 finding의 `받은 교훈`에 하나라도 있으면 재발이다: " +
		"그 유형의 Don't·Fix가 이 경우를 막도록 고쳐졌고, summary의 재발 목록 `n → <유형 id>: <무엇을 고쳤나>`에 있다.\n\n" +
		"# Findings\n\n"
}

func curatorItem(n int, f curatorFinding, candidate, lessons string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d. [%s/%s run %d #%d] %s: %s\n", n, f.goal, f.task, f.pos.run, f.pos.index,
		oneLine(cutRunes(f.finding.File, 200)), oneLine(cutRunes(f.finding.Summary, 300)))
	if candidate != "" {
		b.WriteString(candidate + "\n")
	}
	b.WriteString("   받은 교훈: " + lessons + "\n")
	if reason := strings.TrimSpace(cutRunes(f.finding.Reason, 1200)); reason != "" {
		b.WriteString("   " + strings.ReplaceAll(reason, "\n", "\n   ") + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// curatorJudge asks one choice question per finding within 120 seconds in
// total. The first failure stops the requests; later items have no candidate.
type curatorJudge struct {
	e       *Engine
	ctx     context.Context
	cancel  context.CancelFunc
	options map[string]string
	usage   codex.JudgeUsage
	err     error
	used    bool
	key     string // judge key revision the batch was admitted with
}

func (e *Engine) newCuratorJudge(ctx context.Context, types []lessonType) *curatorJudge {
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, curatorJudgeLimit)
	j := &curatorJudge{e: e, ctx: bounded, cancel: cancel}
	key, err := e.judgeAdmit(ctx, curatorPrefix, 0)
	j.key = key
	if err != nil {
		if !errors.Is(err, errJudgeCap) && !errors.Is(err, ErrJudgeOff) {
			e.deps.Logger.Warn("curator candidate types skipped", "goal", curatorPrefix, "reason", err.Error())
		}
		return j
	}
	j.options = map[string]string{"none": "None of the listed failure modes fits this finding"}
	for _, t := range types {
		j.options[t.id] = strings.TrimSpace(t.when + " " + t.dont)
	}
	return j
}

func (j *curatorJudge) line(f curatorFinding) string {
	if j.options == nil || j.err != nil {
		return ""
	}
	state := "# Review finding\n" + f.finding.File + "\n" + f.finding.Summary + "\n" + cutRunes(f.finding.Reason, 1200)
	q := codex.JudgeChoice{ID: "failure_mode", Instructions: "Which failure mode does this review finding show?", Options: j.options}
	var choice string
	var p float64
	var usage codex.JudgeUsage
	err := j.ctx.Err()
	if err == nil && !j.e.judgeReady() {
		err = ErrJudgeOff
	}
	called := err == nil
	if called {
		choice, p, usage, err = j.e.deps.Judge.Choice(j.ctx, state, q)
		if j.ctx.Err() != nil {
			err = j.ctx.Err()
		}
	}
	// Switched off or keyless mid-batch: the rest goes without candidates, silently (§17.43).
	if errors.Is(err, ErrJudgeOff) {
		j.options = nil
		return ""
	}
	j.used = j.used || called
	j.usage.Requests += usage.Requests
	j.usage.InputTokens += usage.InputTokens
	if err != nil {
		if j.ctx.Err() != nil {
			err = fmt.Errorf("candidate types exceeded 120 seconds")
		}
		j.err = err
		j.e.deps.Logger.Warn("curator candidate types stopped", "goal", curatorPrefix, "finding", f.pos.String(), "reason", err.Error())
		return ""
	}
	if choice == "none" {
		return fmt.Sprintf("   후보 유형: 없음 (p=%.2f)", p)
	}
	return fmt.Sprintf("   후보 유형: %s (p=%.2f)", choice, p)
}

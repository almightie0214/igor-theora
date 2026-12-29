package theora

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func status(ctx context.Context, args []string, db *store.Store, out io.Writer) error {
	if db == nil {
		if len(args) > 0 {
			return lang.Errorf("없는 Task: %s", args[0])
		}
		_, err := fmt.Fprintln(out, lang.Say("등록된 Task 없음"))
		return err
	}
	if len(args) == 0 {
		tasks, err := db.Tasks()
		if err != nil {
			return err
		}
		if len(tasks) == 0 {
			_, err := fmt.Fprintln(out, lang.Say("등록된 Task 없음"))
			return err
		}
		for _, t := range tasks {
			if _, err = fmt.Fprintln(out, lang.Say("%s  %s  %s  회차 %d%s  새 소식 %d", t.ID, t.Title, taskState(t), t.Round, usageText(t.Usage), t.Unseen)); err != nil {
				return err
			}
		}
		return nil
	}
	d, err := db.Detail(ctx, args[0])
	if err != nil {
		return err
	}
	body, through := detailText(d)
	state, err := db.TaskRun(args[0])
	if err != nil {
		return err
	}
	if state != nil {
		var spec struct{ Controls json.RawMessage }
		if err = json.Unmarshal(state.Spec, &spec); err != nil {
			return err
		}
		body += lang.Say("운영 설정 %s\n누적 사용량 %s\n검토 %s\n반영 결과 미확정 %t\n", spec.Controls, state.Meter, state.Review, state.Pending)
	}
	if _, err = io.WriteString(out, body); err != nil {
		return err
	}
	if through != 0 {
		return db.NotifyDecisions(d.ID, through)
	}
	return nil
}

func taskState(t store.TaskSummary) string {
	return strings.Join(append([]string{stateText(t.Display, t.Reason, t.Unchanged)}, store.ExceptionLabels(t.Exceptions)...), " · ")
}

// stateText names why an ended Task ended. The store keeps "stopped" and the reason apart.
func stateText(state, reason string, unchanged bool) string {
	if state == "stopped" && reason == "canceled" {
		return lang.Say("멈춤")
	}
	if state == "interrupted" || state == "stopped" && reason == "interrupted" {
		return lang.Say("끊김")
	}
	if state == "stopped" {
		return lang.Say("끝남: %s", oneLine(store.EndText(reason, unchanged)))
	}
	return store.StateText(state)
}

func oneLine(text string) string {
	return cmp.Or(strings.Join(strings.Fields(text), " "), "-")
}

func detailText(d store.TaskDetail) (string, int64) {
	var b strings.Builder
	fmt.Fprint(&b, lang.Say("%s  %s  %s\n저장소 %s  base %s\n실행 폴더 %s\n", d.ID, d.Title, taskState(d.TaskSummary), d.Repo, d.Base, cmp.Or(d.Dir, "-")))
	writeRoundStatus(&b, d)
	writePieceStatus(&b, d.Pieces)
	var through int64
	for _, v := range d.Decisions {
		mark := ""
		if v.New {
			mark = " " + lang.Say("[새]")
			through = v.ID
		}
		if v.Kind == "stop" && v.Choice == "canceled" {
			fmt.Fprint(&b, lang.Say("결정%s  %s  회차 %d  멈춤\n", mark, v.RecordedAt, v.Round))
			continue
		}
		fmt.Fprint(&b, lang.Say("결정%s  %s  회차 %d  %s  %s → %s  이유 %s\n", mark, v.RecordedAt, v.Round, oneLine(store.StateText(v.Actor)), oneLine(v.Situation), oneLine(v.ChoiceAfterSituation()), oneLine(v.Reason)))
	}
	if landing := d.Landing; landing != nil {
		done := map[bool]string{true: lang.Say("끝남"), false: lang.Say("끝나지 않음")}[landing.Complete]
		fmt.Fprint(&b, lang.Say("반영 기록  %s  (%s)\n", oneLine(landing.Summary()), done))
	}
	if totals := usageText(d.Usage); totals != "" {
		fmt.Fprintln(&b, "Task"+totals)
	}
	for _, u := range d.Roles {
		if totals := usageText(u.Usage); totals != "" {
			fmt.Fprintln(&b, "  "+store.StateText(u.Role)+totals)
		}
	}
	for _, s := range d.Sessions {
		fmt.Fprint(&b, lang.Say("세션 %d  %s  조각 %s  종료 %s  압축 %d회%s\n", s.ID, store.StateText(s.Role), oneLine(s.Piece), oneLine(store.EndText(s.Reason, d.Unchanged)), s.Compactions, usageText(s.Usage)))
	}
	for _, m := range d.Pending {
		fmt.Fprint(&b, lang.Say("미전달 tell  %s\n", oneLine(m.Body)))
	}
	return b.String(), through
}

func writeRoundStatus(b *strings.Builder, d store.TaskDetail) {
	for _, r := range d.Rounds {
		verdict := lang.Say("판정 전")
		if r.Pass != nil {
			verdict = lang.Say("미통과")
			if *r.Pass {
				verdict = lang.Say("통과")
			}
		}
		var count, running int
		for _, p := range d.Pieces {
			if slices.Contains(p.Rounds, r.Number) {
				count++
				if p.Rounds[len(p.Rounds)-1] == r.Number && p.Status == "running" {
					running++
				}
			}
		}
		fmt.Fprint(b, lang.Say("회차 %d  %s  이유 %s  개입 %s  조각 %d", r.Number, verdict, oneLine(r.Reason), oneLine(store.StateText(r.Stage)), count))
		if r.Number == d.Round && d.Display == "running" {
			fmt.Fprint(b, lang.Say(" · 도는 것 %d", running))
		}
		fmt.Fprintln(b, usageText(r.Usage))
	}
}

func writePieceStatus(b *strings.Builder, pieces []store.PieceStatus) {
	for _, p := range pieces {
		first, _, _ := strings.Cut(p.Description, "\n")
		var rounds []string
		for _, n := range p.Rounds {
			rounds = append(rounds, strconv.Itoa(n))
		}
		fmt.Fprint(b, lang.Say("조각 %s  회차 %s  %s  %s%s\n", p.ID, strings.Join(rounds, ", "), store.StateText(p.Status), oneLine(first), usageText(p.Usage)))
		if len(p.Rounds) > 1 {
			for _, n := range p.Rounds {
				fmt.Fprint(b, lang.Say("  회차 %d%s\n", n, usageText(p.UsageByRound[n])))
			}
		}
	}
}

// usageText reads like the console: input with cache hits and writes, output and cache hit rate.
// A rate counted without the calls that did not report cache hits says how many those were.
func usageText(u store.UsageTotals) string {
	if u.Input == 0 && u.Output == 0 {
		return ""
	}
	rate := "—"
	if u.CachePercent != nil {
		rate = fmt.Sprintf("%.0f%%", math.Round(*u.CachePercent))
		if u.CacheUnknown > 0 {
			rate += " " + lang.Say("(모름 %d건)", u.CacheUnknown)
		}
	}
	return "  " + lang.Say("입력 %s · 출력 %s · 적중률 %s", compactTokens(u.Input), compactTokens(u.Output), rate)
}

func compactTokens(n int64) string {
	value := float64(n)
	units := [...]string{"", "k", "m", "b", "t"}
	i := 0
	for value >= 999.95 && i < len(units)-1 {
		value /= 1000
		i++
	}
	return strings.TrimSuffix(strconv.FormatFloat(math.Round(value*10)/10, 'f', 1, 64), ".0") + units[i]
}

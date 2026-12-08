package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func displayStatus(db *store.Store, id, state string) (string, error) {
	if state != "running" && state != "landing" {
		return state, nil
	}
	running, err := db.Running(id)
	if err != nil {
		return "", err
	}
	if !running {
		return "끊김", nil
	}
	return state, nil
}

func status(ctx context.Context, args []string, db *store.Store, out io.Writer) error {
	if db == nil {
		if len(args) > 0 {
			return fmt.Errorf("없는 Task: %s", args[0])
		}
		_, err := fmt.Fprintln(out, "등록된 Task 없음")
		return err
	}
	if len(args) == 0 {
		tasks, err := db.Tasks()
		if err != nil {
			return err
		}
		if len(tasks) == 0 {
			_, err := fmt.Fprintln(out, "등록된 Task 없음")
			return err
		}
		for _, t := range tasks {
			state, err := displayStatus(db, t.ID, t.Status)
			if err != nil {
				return err
			}
			label := stateText(state, t.Reason)
			if t.Reason == "acceptance_wrong" && t.Stop != nil {
				first, _, _ := strings.Cut(*t.Stop, "\n")
				label += " · " + first
			}
			if _, err = fmt.Fprintf(out, "%s  %s  회차 %d%s  새 결정 %d\n", t.ID, label, t.Round, usageText(t.Usage), t.Unseen); err != nil {
				return err
			}
		}
		return nil
	}
	d, err := db.Detail(ctx, args[0])
	if err != nil {
		return err
	}
	d.Status, err = displayStatus(db, d.ID, d.Status)
	if err != nil {
		return err
	}
	body, through := detailText(d)
	if _, err = io.WriteString(out, body); err != nil {
		return err
	}
	if through != 0 {
		return db.NotifyDecisions(d.ID, through)
	}
	return nil
}

// stateText names why an ended Task ended. The store keeps "stopped" and the reason apart.
func stateText(state, reason string) string {
	if state == "stopped" {
		return "끝남: " + oneLine(reason)
	}
	return state
}

func oneLine(text string) string {
	return cmp.Or(strings.Join(strings.Fields(text), " "), "-")
}

func detailText(d store.TaskDetail) (string, int64) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n저장소 %s  base %s\n실행 폴더 %s\n", d.ID, stateText(d.Status, d.Reason), d.Repo, d.Base, cmp.Or(d.Dir, "-"))
	for _, r := range d.Rounds {
		verdict := "판정 전"
		if r.Pass != nil {
			verdict = "미통과"
			if *r.Pass {
				verdict = "통과"
			}
		}
		fmt.Fprintf(&b, "회차 %d  %s  이유 %s  개입 %s%s\n", r.Number, verdict, oneLine(r.Reason), oneLine(r.Stage), usageText(r.Usage))
	}
	for _, p := range d.Pieces {
		first, _, _ := strings.Cut(p.Description, "\n")
		fmt.Fprintf(&b, "조각 %s  회차 %d  %s  acceptance %t  %s%s\n", p.ID, p.Round, p.Status, p.Acceptance, oneLine(first), usageText(p.Usage))
	}
	var through int64
	for _, v := range d.Decisions {
		mark := ""
		if v.New {
			mark = " [새]"
			through = v.ID
		}
		fmt.Fprintf(&b, "결정%s  %s  회차 %d  %s  %s → %s  이유 %s\n", mark, v.RecordedAt, v.Round, oneLine(v.Actor), oneLine(v.Situation), oneLine(v.Choice), oneLine(v.Reason))
	}
	if l := d.Landing; l != nil {
		done := map[bool]string{true: "끝남", false: "끝나지 않음"}[l.Complete]
		fmt.Fprintf(&b, "착륙  %s  (%s)\n", oneLine(l.Summary()), done)
	} else {
		fmt.Fprintln(&b, "착륙 기록 없음")
	}
	if totals := usageText(d.Usage); totals != "" {
		fmt.Fprintln(&b, "Task"+totals)
	}
	for _, u := range d.Roles {
		if totals := usageText(u.Usage); totals != "" {
			fmt.Fprintln(&b, "  "+u.Role+totals)
		}
	}
	for _, s := range d.Sessions {
		fmt.Fprintf(&b, "세션 %d  %s  조각 %s  종료 %s  압축 %d회%s\n", s.ID, s.Role, oneLine(s.Piece), oneLine(s.Reason), s.Compactions, usageText(s.Usage))
	}
	for _, m := range d.Pending {
		fmt.Fprintf(&b, "미전달 tell  %s\n", oneLine(m.Body))
	}
	return b.String(), through
}

func usageText(u store.UsageTotals) string {
	if u.NewInput == 0 && u.CachedInput == 0 && u.Output == 0 {
		return ""
	}
	text := "  새 입력 " + compactTokens(u.NewInput) + " · 출력 " + compactTokens(u.Output)
	if u.CachePercent != nil {
		text += fmt.Sprintf(" · 캐시 %.0f%%", math.Round(*u.CachePercent))
	}
	if u.CacheUnknown > 0 {
		text += fmt.Sprintf(" · 캐시 모름 %d건", u.CacheUnknown)
	}
	return text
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

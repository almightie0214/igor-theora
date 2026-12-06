package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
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
		tasks, err := db.Tasks("")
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
			if _, err = fmt.Fprintf(out, "%s  %s  회차 %d  토큰 %d  새 결정 %d\n", t.ID, stateText(state, t.Reason), t.Round, t.Tokens, t.Unseen); err != nil {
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
		fmt.Fprintf(&b, "회차 %d  %s  이유 %s  개입 %s\n", r.Number, verdict, oneLine(r.Reason), oneLine(r.Stage))
	}
	for _, p := range d.Pieces {
		first, _, _ := strings.Cut(p.Description, "\n")
		fmt.Fprintf(&b, "조각 %s  회차 %d  %s  acceptance %t  %s\n", p.ID, p.Round, p.Status, p.Acceptance, oneLine(first))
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
	fmt.Fprintf(&b, "토큰 합계 %d\n", d.Tokens)
	for _, u := range d.Usage {
		fmt.Fprintf(&b, "  %s %d\n", u.Role, u.Tokens)
	}
	for _, s := range d.Sessions {
		rate := "모름"
		if s.CachePercent != nil {
			rate = fmt.Sprintf("%.1f%%", *s.CachePercent)
		}
		fmt.Fprintf(&b, "세션 %d  %s  조각 %s  종료 %s  캐시 적중률 %s  압축 %d회\n", s.ID, s.Role, oneLine(s.Piece), oneLine(s.Reason), rate, s.Compactions)
	}
	for _, m := range d.Pending {
		fmt.Fprintf(&b, "미전달 tell  %s\n", oneLine(m.Body))
	}
	return b.String(), through
}

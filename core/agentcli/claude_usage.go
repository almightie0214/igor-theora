package agentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// usageRun runs Claude Code's local /usage command, which makes no model request. The run's
// start names the model Claude Code resolved for model (its default when empty); the result
// is the usage report.
func (cmd Command) usageRun(ctx context.Context, model string) (resolved, report string, err error) {
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--setting-sources", "user", "--settings", `{"disableAllHooks":true}`}
	if model != "" {
		args = append(args, "--model", model)
	}
	var out bytes.Buffer
	if err := cmd.run(ctx, &out, append(args, "/usage")...); err != nil {
		return "", "", err
	}
	for line := range strings.Lines(out.String()) {
		var p struct{ Type, Subtype, Model, Result string }
		if json.Unmarshal([]byte(line), &p) != nil {
			continue
		}
		switch {
		case p.Type == "system" && p.Subtype == "init":
			resolved = p.Model
		case p.Type == "result":
			report = p.Result
		}
	}
	return resolved, report, nil
}

// claudeModel asks Claude Code which model an alias stands for, so the list names models as the company does.
func (cmd Command) claudeModel(ctx context.Context, alias string) (string, error) {
	resolved, _, err := cmd.usageRun(ctx, alias)
	if err != nil {
		return "", lang.Errorf("Claude Code %s 모델 확인 실패: %w", alias, err)
	}
	if resolved == "" {
		return "", lang.Errorf("Claude Code가 %s 별칭의 실제 모델을 알려 주지 않았습니다", alias)
	}
	return resolved, nil
}

func (cmd Command) claudeQuota(ctx context.Context) (codex.Quota, error) {
	_, report, err := cmd.usageRun(ctx, "")
	if err != nil {
		return codex.Quota{}, err
	}
	return claudeUsage(report, time.Now())
}

// A /usage line, as Claude Code 2.1.353 writes it:
// "Current week (all models): 9% used · day 3 of 7 · resets Dec 26, 1pm (Asia/Seoul)".
var usageLine = regexp.MustCompile(`^Current (session|week \(([^)]*)\)): (\d+(?:\.\d+)?)% used(?:.*· resets (.+?)(?: \([^)]*\))?)?$`)

// claudeUsage reads the windows of a /usage report under the labels the limit events use.
func claudeUsage(report string, now time.Time) (codex.Quota, error) {
	var q codex.Quota
	for line := range strings.Lines(report) {
		m := usageLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		used, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			return q, codex.ErrQuotaFormat
		}
		label := "5시간"
		if m[1] != "session" {
			label = "7일"
			if m[2] != "all models" {
				label += " · " + m[2]
			}
		}
		q.Windows = append(q.Windows, codex.QuotaWindow{Label: label, UsedPercent: used, ResetsAt: claudeReset(m[4], now)})
	}
	if len(q.Windows) == 0 {
		return q, codex.ErrQuotaFormat
	}
	return q, nil
}

// claudeReset reads a reset time written in the machine's zone, without a year ("Dec 26, 1pm")
// or, for later today, without a date. An unreadable time stays zero and shows no reset.
func claudeReset(text string, now time.Time) time.Time {
	for _, layout := range []string{"Jan 2, 3pm", "Jan 2, 3:04pm", "3pm", "3:04pm"} {
		t, err := time.ParseInLocation(layout, text, now.Location())
		if err != nil {
			continue
		}
		if strings.HasPrefix(layout, "Jan") {
			t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
			if t.Before(now.Add(-24 * time.Hour)) {
				t = t.AddDate(1, 0, 0)
			}
		} else {
			t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
			if t.Before(now) {
				t = t.AddDate(0, 0, 1)
			}
		}
		return t.UTC()
	}
	return time.Time{}
}

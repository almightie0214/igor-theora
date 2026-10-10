package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// The TypeSafe balance has no API (§17.35-3); only its console is linked.
const judgeConsoleURL = "https://console.typesafe.ai/usage"

// judgeConsoleHome is the settings card link; offline assets carry no URLs.
const judgeConsoleHome = "https://console.typesafe.ai"

func judgeCostText(usd float64) string { return fmt.Sprintf("$%.4f", usd) }

// projectJudge reads judge pricing for displays; an unreadable config prices by default.
func projectJudge(project string) *config.Judge {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil
	}
	return cfg.Judge
}

// judgeView is the Jev (TypeSafe) row: nil when Jev is neither active nor used.
func judgeView(ctx context.Context, s *store.Store, judge *config.Judge, project string, now time.Time) (consoleRow, error) {
	judge = judgeSettings(judge)
	totals, err := s.JudgeTotals(ctx, now)
	if err != nil || !judgeActive(project, judge) && totals.All.Requests == 0 {
		return nil, err
	}
	period := func(t store.JudgeTotal) consoleRow {
		return consoleRow{"requests": t.Requests, "input": t.InputTokens, "output": t.OutputTokens, "cost": judgeCostText(judge.Cost(t.InputTokens))}
	}
	row := consoleRow{"name": "Jev (TypeSafe)", "today": period(totals.Today), "month": period(totals.Month), "all": period(totals.All),
		"cap": "", "percent": nil, "status": "정상", "url": judgeConsoleURL}
	if judge.MonthlyUSDCap > 0 {
		row["cap"] = "$" + strconv.FormatFloat(judge.MonthlyUSDCap, 'f', -1, 64)
		row["percent"] = int(math.Round(100 * judge.Cost(totals.Month.InputTokens) / judge.MonthlyUSDCap))
	}
	if judge.Capped(totals.Month.InputTokens) {
		row["status"] = "한도 도달"
	}
	// A 401 stops judging until the key changes; the child records it in run.state.
	if state, err := readRunState(project); err == nil && len(state["judge_unauthorized"]) > 0 && string(state["judge_unauthorized"]) != "null" {
		row["status"] = "인증 오류 (HTTP 401)"
	}
	if !judgeEnabled(project) {
		row["status"] = "꺼짐"
	} else if !judgeActive(project, judge) {
		row["status"] = "키 없음"
	}
	return row, nil
}

// judgeUsageOutput writes the per-period Jev table after the provider table.
func judgeUsageOutput(out io.Writer, view consoleRow) error {
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "\nJev (TypeSafe)\tREQUESTS\tINPUT\tOUTPUT\tCOST(EST)")
	for _, p := range [][2]string{{"today", "today (UTC)"}, {"month", "month (UTC)"}, {"all", "all"}} {
		row := view[p[0]].(consoleRow)
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%s\n", p[1], row["requests"], row["input"], row["output"], row["cost"])
	}
	if view["cap"] != "" {
		fmt.Fprintf(table, "monthly cap\t%s\t%d%%\n", view["cap"], view["percent"])
	}
	fmt.Fprintf(table, "status\t%s\n", view["status"])
	fmt.Fprintf(table, "balance\t%s\n", judgeConsoleURL)
	return table.Flush()
}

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
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// TypeSafe exposes no balance API, so only its console is linked.
const judgeConsoleURL = "https://console.typesafe.ai/usage"

// Offline assets carry no URLs, so the settings card gets this link from the server.
const judgeConsoleHome = "https://console.typesafe.ai"

func judgeCostText(usd float64) string { return fmt.Sprintf("$%.4f", usd) }

// An unreadable config prices by default, so a display still has a rate.
func projectJudge(project string) *config.Judge {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil
	}
	return cfg.Judge
}

type judgeSpending struct {
	totals    store.JudgeTotals
	pcMonth   float64
	pcMonthOK bool
}

// Spending has no availability checks: usage notices must never contact the engine.
func judgeSpend(ctx context.Context, s *store.Store, judge *config.Judge, now time.Time) (judgeSpending, error) {
	totals, err := s.JudgeTotals(ctx, now)
	spend := judgeSpending{totals: totals}
	if err != nil {
		return spend, err
	}
	if judgeSettings(judge).IsJev() {
		home, err := config.HomeDir()
		if err == nil {
			spend.pcMonth, err = jevMonth(ctx, home, now)
			spend.pcMonthOK = err == nil
		}
	}
	return spend, nil
}

func judgeView(ctx context.Context, s *store.Store, judge *config.Judge, project string, now time.Time) (consoleRow, error) {
	judge = judgeSettings(judge)
	code := lang.Current()
	spend, err := judgeSpend(ctx, s, judge, now)
	if err != nil {
		return nil, err
	}
	totals := spend.totals
	active, err := judgeActive(ctx, settingsDir(), judge)
	if err != nil || !active && totals.All.Requests == 0 {
		return nil, err
	}
	period := func(t store.JudgeTotal) consoleRow {
		return consoleRow{"requests": t.Requests, "input": t.InputTokens, "output": t.OutputTokens, "cost": judgeUsageCost(judge, t)}
	}
	name, url := "Jev (TypeSafe)", judgeConsoleURL
	if judge.URL != "" {
		name, url = "로컬 서버 "+judge.Model, ""
	} else if judge.Provider != "typesafe" {
		name, url = judge.Provider+" "+judge.Model, ""
	}
	row := consoleRow{"name": name, "today": period(totals.Today), "month": period(totals.Month), "all": period(totals.All),
		"cap": "", "percent": nil, "pc_month_cost": nil, "status": "정상", "url": url}
	if judge.IsJev() {
		judgePCMonth(judge, spend, row)
	}
	// A 401 stops judging until the key changes; the child records it in run.state.
	if state, err := readEngineState(); err == nil && len(state["judge_unauthorized"]) > 0 && string(state["judge_unauthorized"]) != "null" {
		row["status"] = lang.Text(code, "인증 오류 (HTTP 401)")
	}
	if !judgeEnabled(settingsDir()) {
		row["status"] = lang.Text(code, "꺼짐")
	} else if !active {
		row["status"] = lang.Text(code, "키 없음")
	}
	return row, nil
}

func judgePCMonth(judge *config.Judge, spend judgeSpending, row consoleRow) {
	if judge.MonthlyUSDCap > 0 {
		row["cap"] = "$" + strconv.FormatFloat(judge.MonthlyUSDCap, 'f', -1, 64)
	}
	if !spend.pcMonthOK {
		row["status"] = lang.Text(lang.Current(), "미확인")
		return
	}
	month := spend.pcMonth
	row["pc_month_cost"] = judgeCostText(month)
	if judge.MonthlyUSDCap > 0 {
		percent := math.Round(month / judge.MonthlyUSDCap * 100)
		if !math.IsInf(percent, 0) {
			row["percent"] = percent
		}
		if month >= judge.MonthlyUSDCap {
			row["status"] = lang.Text(lang.Current(), "한도 도달")
		}
	}
}

func judgeUsageCost(judge *config.Judge, total store.JudgeTotal) string {
	if total.TypeSafeRows == 0 {
		return ""
	}
	return judgeCostText(judge.Cost(total.TypeSafeInputTokens))
}

func judgeUsageOutput(out io.Writer, view consoleRow) error {
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(table, "\n%s\tREQUESTS\tINPUT\tOUTPUT\tCOST(EST)\n", view["name"])
	for _, p := range [][2]string{{"today", "today (UTC)"}, {"month", "month (UTC)"}, {"all", "all"}} {
		row := view[p[0]].(consoleRow)
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%s\n", p[1], row["requests"], row["input"], row["output"], row["cost"])
	}
	if view["pc_month_cost"] != nil {
		fmt.Fprintf(table, "PC month (UTC, est)\t%s\n", view["pc_month_cost"])
	}
	if view["cap"] != "" {
		percent := lang.Text(lang.Current(), "미확인")
		if view["percent"] != nil {
			percent = fmt.Sprintf("%v%%", view["percent"])
		}
		fmt.Fprintf(table, "PC monthly cap\t%s\t%s\n", view["cap"], percent)
	}
	fmt.Fprintf(table, "status\t%s\n", lang.Text(lang.Current(), view["status"].(string)))
	if view["url"] != "" {
		fmt.Fprintf(table, "balance\t%s\n", view["url"])
	}
	return table.Flush()
}

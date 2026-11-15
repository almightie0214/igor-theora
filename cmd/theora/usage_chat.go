package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/almightie0214/igor-theora/core/store"
)

type cliCommand struct {
	name, syntax, description string
	min, max                  int
}

func cliCommands() []cliCommand {
	return []cliCommand{
		{"project add", "<path> [--name <name>] [--clone <url>] [--branch <branch>] [--new-branch]", "프로젝트 등록", 1, 1},
		{"project list", "", "프로젝트 목록", 0, 0},
		{"project remove", "<name>", "목록에서 프로젝트 제거(파일 유지)", 1, 1},
		{"project rename", "<name> <new-name>", "프로젝트 이름 변경", 2, 2},
		{"project path", "<name> <path> [--clone <url>]", "프로젝트 경로 변경", 2, 2},
		{"login", "[--provider <provider>]", "계정 로그인", 0, 0},
		{"logout", "[--provider <provider>] [--account <key>]", "계정 로그아웃", 0, 0},
		{"run", "[--start]", "홈 감독 부모 실행", 0, 0},
		{"start", "[goal[/task]]", "실행 선택 접수", 0, 1},
		{"stop", "[goal[/task]]", "실행 정지 접수", 0, 1},
		{"ui", "", "콘솔 실행", 0, 0},
		{"ui stop", "", "콘솔 정지", 0, 0},
		{"status", "[goal] [--all]", "상태 조회", 0, 1},
		{"usage", "[goal]", "Goal 사용량 조회", 0, 1},
		{"usage chat", "<id>", "대화의 턴별 사용량과 합계 조회", 1, 1},
		{"log", "<goal/task> [--attempt <n>] [--run <id>] [--raw]", "실행 로그 조회", 1, 1},
		{"goal add", "<goal.json>", "Goal 등록", 1, 1},
		{"goal show", "<goal> [--design]", "Goal 카드 조회", 1, 1},
		{"compare add", "<comparison.json>", "비교 Goal 등록", 1, 1},
		{"goal update", "<patch.json>", "Goal 부분 갱신", 1, 1},
		{"goal close", "<goal> <reason>", "미완료 Task 닫기", 2, 2},
		{"goal revert", "<goal>", "되돌림 Goal 등록", 1, 1},
		{"goal stop", "<goal>", "Goal 실행 정지 접수", 1, 1},
		{"goal start", "<goal>", "Goal 실행 선택 접수", 1, 1},
		{"task reopen", "<goal/task>", "닫힌 Task 다시 열기", 1, 1},
		{"task tell", "<goal/task> <text>", "Task 입력 저장", 2, 2},
		{"gate", "[--all]", "프로젝트 gate 실행", 0, 0},
		{"retro metrics", "[--since <duration>] [--json]", "회고 지표 조회", 0, 0},
		{"retro attempts", "[--since <duration>] [--json]", "시도별 회고 조회", 0, 0},
		{"uicheck", "[--out <path>] [--browser <path>] [--calibrate] [--serve <port>]", "UI 판정", 0, 0},
		{"window", "", "앱 창 열기", 0, 0},
		{"version", "", "판본 조회", 0, 0},
		{"help", "", "명령 목록과 인자 조회", 0, 0},
	}
}

func commandWords(words []string) (string, []string) {
	command, values := words[0], words[1:]
	switch command {
	case "goal", "task", "ui", "retro", "compare", "project":
		if len(values) > 0 {
			return command + " " + values[0], values[1:]
		}
	case "usage":
		if len(values) >= 2 && values[0] == "chat" {
			return "usage chat", values[1:]
		}
	}
	return command, values
}

func validateCommandValues(a arguments) error {
	for _, command := range cliCommands() {
		if command.name != a.command {
			continue
		}
		if len(a.values) < command.min || len(a.values) > command.max {
			break
		}
		if a.command == "usage chat" {
			if _, err := strconv.ParseInt(a.values[0], 10, 64); err != nil {
				return fmt.Errorf("invalid chat id %q", a.values[0])
			}
		}
		return nil
	}
	return fmt.Errorf("invalid command or arguments for %q", a.command)
}

func helpOutput(out io.Writer) error {
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	for _, command := range cliCommands() {
		if _, err := fmt.Fprintf(table, "theora %s\t%s\t%s\n", command.name, command.syntax, command.description); err != nil {
			return err
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "공통: --project <path>로 대상 프로젝트를 지정한다(window 제외).")
	return err
}

func usageChatOutput(ctx context.Context, s *store.Store, id string, out io.Writer) error {
	chat, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return err
	}
	rows, err := s.ChatUsage(ctx, chat)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("대화 %s가 없다", id)
	}
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "턴\t종류\t만든 시각\t상태\t모델\t요청\t입력\t캐시 읽기\t캐시 쓰기\t출력")
	var total [5]sql.NullInt64
	if len(rows) == 0 {
		for i := range total {
			total[i].Valid = true
		}
	}
	for _, row := range rows {
		label := "judge"
		if row.TurnID != 0 {
			label = strconv.FormatInt(row.TurnID, 10)
		}
		values := [5]sql.NullInt64{row.Requests, row.Input, row.Cached, row.CacheWrite, row.Output}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s", label, chatUsageText(row.Kind), chatUsageText(row.CreatedAt), chatUsageText(row.State), chatUsageText(row.Models))
		if err := writeChatUsageValues(table, values); err != nil {
			return err
		}
		for i, value := range values {
			if value.Valid {
				total[i].Int64 += value.Int64
				total[i].Valid = true
			}
		}
	}
	fmt.Fprint(table, "합계\t-\t-\t-\t-")
	if err := writeChatUsageValues(table, total); err != nil {
		return err
	}
	return table.Flush()
}

func chatUsageText(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func writeChatUsageValues(out io.Writer, values [5]sql.NullInt64) error {
	for _, value := range values {
		cell := "-"
		if value.Valid {
			cell = strconv.FormatInt(value.Int64, 10)
		}
		if _, err := fmt.Fprintf(out, "\t%s", cell); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out)
	return err
}

package main

import (
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"strings"
)

func consoleRestartNotice(row consoleRow) consoleRow {
	failure, _ := row["restart_failing"].(*parentRestartFailing)
	if failure == nil {
		return nil
	}
	line, _, _ := strings.Cut(failure.Stderr, "\n")
	code := lang.Current()
	return consoleRow{"kind": "restart_failing", "key": "restart-failing:" + failure.At, "title": lang.Text(code, "엔진이 반복해서 멈추고 있습니다"), "text": fmt.Sprintf(lang.Text(code, "횟수: %d · 종료 코드: %d\n%s"), failure.Count, failure.Exit, line), "at": failure.At}
}

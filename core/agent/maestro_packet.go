package agent

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaestroPacketInput is an immutable snapshot of registered definitions and run
// evidence. The engine owns queries; the agent only renders the ordered sections.
type MaestroPacketInput struct {
	GoalTitle, GoalSpec, GoalJSON                                        string
	TaskID, TaskTitle, TaskSpec, Status, BlockedReason                   string
	Attempt                                                              int
	History, LastFailure, Salvage, Usage, OperatorMessages, MaestroSoFar string
	EngineFailure                                                        string
	Design, Escalation                                                   string
}

func BuildMaestroPacket(in MaestroPacketInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal\n\n%s\n\n%s\n\nRegistered Goal JSON:\n%s\n", in.GoalTitle, in.GoalSpec, in.GoalJSON)
	fmt.Fprintf(&b, "\n# Task\n\nID: %s\nTitle: %s\n\n%s\n\nstatus: %s\nattempt: %d\nblocked_reason: %s\n", in.TaskID, in.TaskTitle, in.TaskSpec, in.Status, in.Attempt, in.BlockedReason)
	fmt.Fprintf(&b, "\n# History\n\n%s\n", in.History)
	if in.EngineFailure != "" {
		fmt.Fprintf(&b, "\n# Engine failure\n\n%s\n", in.EngineFailure)
	} else if in.Status == "blocked" {
		fmt.Fprintf(&b, "\n# Last failure\n\n%s\n", maestroBound(in.LastFailure, 64*1024))
	}
	if in.Salvage != "" {
		fmt.Fprintf(&b, "\n# Salvage\n\n%s\n", maestroBound(in.Salvage, 200*1024))
	}
	fmt.Fprintf(&b, "\n# Usage\n\n%s\n\n# Operator messages\n\n%s\n\n# Maestro so far\n\n%s\n", in.Usage, in.OperatorMessages, in.MaestroSoFar)
	if in.Design != "" || in.Escalation != "" {
		fmt.Fprintf(&b, "\n# Design\n\n%s\n", maestroBound(in.Design, 200*1024))
	}
	if in.Escalation != "" {
		fmt.Fprintf(&b, "\n# Escalation\n\n%s\n", in.Escalation)
		b.WriteString("\n# Finish\n\n설계 의도로 결정한다. 등록본을 바꿔야 하면 update_goal 뒤 reply. 사용자가 정할 일이면 escalate. 정확히 하나의 종료 tool.\n")
	} else {
		b.WriteString("\n# Finish\n\n정확히 하나의 종료 tool을 호출한다. 사람의 메시지에는 `reply` 또는 그 메시지가 요구한 동작으로 답한다.\n")
	}
	return b.String()
}

// Include the truncation marker in the byte budget and never split a UTF-8 rune.
func maestroBound(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	const marker = "\n[truncated]"
	end := limit - len(marker)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + marker
}

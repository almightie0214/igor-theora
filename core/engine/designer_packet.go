package engine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/store"
)

const designConversationChars = 200000

func (e *Engine) designPacket(ctx context.Context, turn store.DesignTurn) (string, error) {
	chat, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Chat\n%d — %s\n지금: %s\n등록 전\n\n# Conversation\n", chat.ID, chat.Title, e.deps.Clock.Now().Format(time.RFC3339))
	blocks := []string{}
	for _, prior := range turns {
		if prior.ID >= turn.ID || (prior.Answer == "" && prior.Error == "") {
			continue
		}
		answer, at := prior.Answer, prior.AnsweredAt
		if prior.Error != "" {
			answer, at = prior.Error, prior.CreatedAt
		}
		blocks = append(blocks, fmt.Sprintf("## 사용자 %s\n%s\n\n## 설계자 %s\n%s\n\n", prior.CreatedAt.Format(time.RFC3339), prior.Text, at.Format(time.RFC3339), answer))
	}
	out.WriteString(designConversation(blocks))
	out.WriteString("\n# Draft\n")
	if len(chat.Draft) == 0 {
		out.WriteString("아직 없음\n")
	} else {
		fmt.Fprintf(&out, "revision %d\n%s\n", chat.Revision, chat.Draft)
	}
	out.WriteString("\n# Goals\n")
	if err := e.designGoals(ctx, &out); err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "\n# Message\n%s\n\n# Finish\n초안을 바꿨으면 reply 전에 save_draft로 저장한다. reply는 바뀐 것과 사용자가 정해야 할 것을 짧게 적는다. 정확히 한 번 reply로 끝낸다.\n", turn.Text)
	return out.String(), nil
}

func designConversation(blocks []string) string {
	total := 0
	for _, block := range blocks {
		total += utf8.RuneCountInString(block)
	}
	if total <= designConversationChars || len(blocks) <= 2 {
		return strings.Join(blocks, "")
	}
	// Keep complete turns, retaining the first and the newest suffix.
	used := utf8.RuneCountInString(blocks[0]) + 64
	start := len(blocks) - 1
	used += utf8.RuneCountInString(blocks[start])
	for start > 1 && used+utf8.RuneCountInString(blocks[start-1]) <= designConversationChars {
		start--
		used += utf8.RuneCountInString(blocks[start])
	}
	return blocks[0] + fmt.Sprintf("(중간 %d턴 생략)\n\n", start-1) + strings.Join(blocks[start:], "")
}

func (e *Engine) designGoals(ctx context.Context, out *strings.Builder) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Seq > goals[j].Seq })
	for _, goal := range goals[:min(40, len(goals))] {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "G-%d %s (%s) —", goal.Seq, goal.ID, goal.Title)
		for _, task := range tasks {
			fmt.Fprintf(out, " %s:%s", task.ID, task.Status)
		}
		out.WriteByte('\n')
	}
	return nil
}

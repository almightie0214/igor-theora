package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

const designConversationChars = 200000
const designImageBytes = 15 * 1024 * 1024
const designMemoryChars = 8000
const designFinish = "\n## Finish\n초안을 바꿨으면 reply 전에 save_draft로 저장한다. reply는 바뀐 것과 사용자가 정해야 할 것을 짧게 적는다. 정확히 한 번 reply로 끝낸다.\n"
const designTextAbsent = " (본문은 이번 요청에 없음)\n"

// designPacket is the only context a chat turn receives. It never continues an
// earlier run's items, so earlier tool calls and results stay out of the model.
func (e *Engine) designPacket(ctx context.Context, turn store.DesignTurn, spec agent.Spec, name string) (string, []codex.Image, error) {
	chat, _, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	turns, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	drafts, err := e.deps.Store.DesignDrafts(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	files, err := e.deps.Store.DesignAttachments(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	memory, err := designMemory(spec.Assistant.MemoryDir)
	if err != nil {
		return "", nil, err
	}
	var out strings.Builder
	history := designHistory(turns, turn.ID)
	files = designHistoryFiles(files, history, turn.ID)
	fmt.Fprintf(&out, "# Chat\n%d — %s\n지금: %s\n\n# Conversation\n", chat.ID, chat.Title, e.deps.Clock.Now().Format(time.RFC3339))
	out.WriteString(assistantConversation(designTurns(turns), turn.ID))
	out.WriteString("\n# Draft\n")
	out.WriteString(designDrafts(drafts))
	out.WriteString("\n# Goals\n")
	if err := e.designGoals(ctx, &out); err != nil {
		return "", nil, err
	}
	out.WriteString("\n# Memory\n")
	out.WriteString(memory)
	out.WriteString("\n# Turn\n")
	folders := "없음"
	if len(chat.Folders) > 0 {
		folders = strings.Join(chat.Folders, ", ")
	}
	writeDesignTurn(&out, e.deps.Clock.Now(), name, chat.Mode, folders, spec.Assistant.MemoryDir, e.deps.ProjectPath, turn.Text, e.designBase(ctx))
	rest := utf8.RuneCountInString(out.String() + designAttachments(files, nil, true) + designFinish)
	included := designIncluded(files, designTextBudget(spec.ContextTokens, rest), max(0, spec.ContextTokens*27/25-rest))
	out.WriteString(designAttachments(files, included, false))
	out.WriteString(designFinish)
	var images []codex.Image
	for _, file := range files {
		if file.Mime != "text/plain" && included[file.ID] {
			images = append(images, codex.Image{Mime: file.Mime, Data: file.Data})
		}
	}
	return out.String(), images, nil
}

func designMemory(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	text := []rune(string(data))
	return string(text[:min(designMemoryChars, len(text))]), nil
}

func writeDesignTurn(out *strings.Builder, now time.Time, name, mode, folders, memory, project, text, base string) {
	fmt.Fprintf(out, "이름: %s\n지금: %s\n모드: %s\n지정 폴더: %s\n메모리 폴더: %s\n프로젝트 경로: %s\n## Base: %s\n\n## Message\n%s\n", name, now.Format(time.RFC3339), mode, folders, memory, project, base, text)
}

// designBase reports the checkout head and its uncommitted change count. A read
// failure is written into the packet and never blocks the turn.
func (e *Engine) designBase(ctx context.Context) string {
	head, err := e.deps.Git.WorktreeHead(ctx, e.deps.ProjectPath)
	if err != nil {
		return fmt.Sprintf("확인 실패 (%v)", err)
	}
	status, err := e.deps.Git.Local(ctx, e.deps.ProjectPath, "status", "--porcelain")
	if err != nil {
		return fmt.Sprintf("확인 실패 (%v)", err)
	}
	count := 0
	for _, line := range strings.Split(status, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return fmt.Sprintf("%.12s, 미커밋 변경 %d건", head, count)
}

func designDrafts(drafts []store.DesignDraft) string {
	var out strings.Builder
	written := 0
	for _, draft := range drafts {
		if draft.GoalID != "" {
			continue
		}
		fmt.Fprintf(&out, "## %s revision %d\n%s\n", draft.ID, draft.Revision, draft.Body)
		written++
	}
	if written == 0 {
		return "아직 없음\n"
	}
	return out.String()
}

func designHistoryFiles(files []store.DesignAttachment, history []store.DesignTurn, current int64) []store.DesignAttachment {
	byTurn := make(map[int64][]store.DesignAttachment)
	for _, file := range files {
		byTurn[file.TurnID] = append(byTurn[file.TurnID], file)
	}
	var selected []store.DesignAttachment
	for _, turn := range history {
		selected = append(selected, byTurn[turn.ID]...)
	}
	return append(selected, byTurn[current]...)
}

func designConversationBlock(turn store.DesignTurn) string {
	answer, at := turn.Answer, turn.AnsweredAt
	names := make([]string, len(turn.Attachments))
	for i, file := range turn.Attachments {
		names[i] = file.Name
	}
	attached := ""
	if len(names) > 0 {
		attached = "\n(첨부: " + strings.Join(names, ", ") + ")"
	}
	requestTitle, answerTitle := "사용자", "설계자"
	switch turn.Kind {
	case "review":
		requestTitle, answerTitle = "설계 리뷰 요청", "리뷰 결과"
	case "revise":
		requestTitle = "리뷰 지적"
	case "answer":
		requestTitle = "결정 답변"
	}
	if turn.Answer == "" {
		return fmt.Sprintf("## %s %s\n%s%s\n\n", requestTitle, turn.CreatedAt.Format(time.RFC3339), turn.Text, attached)
	}
	if len(turn.Decision) != 0 {
		answer += "\n\n결정 카드: " + string(turn.Decision)
	}
	return fmt.Sprintf("## %s %s\n%s%s\n\n## %s %s\n%s\n\n", requestTitle, turn.CreatedAt.Format(time.RFC3339), turn.Text, attached, answerTitle, at.Format(time.RFC3339), answer)
}

func designTextBudget(window, rest int) int {
	return max(0, min(262144, window*3/10, window*27/25-rest))
}

// Select newest turns first, keeping attachment id order within each turn.
// A file that does not fit does not prevent a later, smaller file from fitting.
func designIncluded(files []store.DesignAttachment, textBudget, packetBudget int) map[int64]bool {
	ordered := append([]store.DesignAttachment(nil), files...)
	rank := make(map[int64]int)
	for i, file := range files {
		rank[file.TurnID] = i
	}
	sort.SliceStable(ordered, func(i, j int) bool { return rank[ordered[i].TurnID] > rank[ordered[j].TurnID] })
	included := make(map[int64]bool)
	imageBytes, imageCount := 0, 0
	for _, file := range ordered {
		if file.Mime == "text/plain" {
			size := utf8.RuneCount(file.Data)
			// rest already includes the omitted-body line. Charge the actual
			// block's net growth as well, including both delimiters and newlines.
			growth := max(0, size+2*len(designTextMark(file.Data))+4-utf8.RuneCountInString(designTextAbsent))
			if size <= textBudget && growth <= packetBudget {
				included[file.ID] = true
				textBudget -= size
				packetBudget -= growth
			}
		} else if imageCount < 20 && imageBytes+len(file.Data) <= designImageBytes {
			included[file.ID] = true
			imageBytes += len(file.Data)
			imageCount++
		}
	}
	return included
}

func designAttachments(files []store.DesignAttachment, included map[int64]bool, rest bool) string {
	if len(files) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("\n# Attachments\n")
	for _, file := range files {
		fmt.Fprintf(&out, "## %d %s", file.TurnID, file.Name)
		switch {
		case rest || file.Mime == "text/plain" && !included[file.ID]:
			out.WriteString(designTextAbsent)
		case file.Mime == "text/plain":
			mark := designTextMark(file.Data)
			fmt.Fprintf(&out, "\n%s\n%s\n%s\n", mark, file.Data, mark)
		case included[file.ID]:
			out.WriteString(" (이미지, 요청에 첨부)\n")
		default:
			out.WriteString(" (이미지, 이번 요청에 없음)\n")
		}
	}
	return out.String()
}

func designTextMark(data []byte) string {
	longest, run := [2]int{2, 2}, [2]int{}
	for _, b := range data {
		for i, mark := range []byte{'`', '~'} {
			if b == mark {
				run[i]++
				longest[i] = max(longest[i], run[i])
			} else {
				run[i] = 0
			}
		}
	}
	if longest[1] < longest[0] {
		return strings.Repeat("~", longest[1]+1)
	}
	return strings.Repeat("`", longest[0]+1)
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

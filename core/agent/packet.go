package agent

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

type PacketInput struct {
	Role, GoalTitle, GoalSpec, TaskID, TaskTitle, TaskSpec string
	GoalDesign                                             string
	BaseCommit, Branch, CandidateCommit                    string
	DiffStat, GateSummary, ImplementerSummary              string
	Decisions, AssetManifest                               string
	DecisionAttempt                                        int
	Dependencies                                           []PacketDependency
	GateCommands                                           [][]string
	TaskChecks                                             [][]string
	Previous                                               *PreviousAttempt
	Operator                                               *OperatorAnswer
	Round                                                  int
	PriorFindings                                          []Finding
	Cause                                                  []int
	Dispositions                                           []Disposition
	OutsideTouches                                         []string
	Allowed, OutsideAllowed                                []string
	Adjacent                                               []Adjacent
	RelevantFiles                                          string
	CodeBudget                                             string
	SyncReview                                             string
	UnchangedFix                                           bool
	Lane                                                   *LanePacket
	GateAbsent                                             bool
}

type LanePacket struct {
	Index, Count  int
	Brief         string
	Paths, Others []string
}

type PacketDependency struct{ Title, MergedCommit string }

type PreviousAttempt struct {
	Failure, Summary, SalvagePatch, GateOutput string
	Findings                                   []Finding
	InheritedWorktree                          string
}

type OperatorAnswer struct{ Question, Answer string }

func BuildPacket(in PacketInput) string {
	var b strings.Builder
	writeGoalContext(&b, in)
	fmt.Fprintf(&b, "\n# Task\n\nID: %s\nTitle: %s\n\n%s\n", in.TaskID, in.TaskTitle, in.TaskSpec)
	if len(in.Allowed) > 0 {
		data, _ := json.Marshal(in.Allowed)
		fmt.Fprintf(&b, "\nAllowed paths: %s\n", data)
	}
	if in.Role == "cause" {
		writeCausePacket(&b, in)
		return b.String()
	}
	for _, dep := range in.Dependencies {
		fmt.Fprintf(&b, "\nDependency: %s; merged_commit: %s\n", dep.Title, dep.MergedCommit)
	}
	fmt.Fprintf(&b, "\n# Repository\n\nbase_commit: %s\nIntegration branch: %s\nGate commands:\n", in.BaseCommit, in.Branch)
	in = writePacketGate(&b, in)
	if in.Role == "reviewer" {
		writeReviewDiff(&b, in)
	}
	if in.Role == "implementer" && in.Round <= 1 && in.RelevantFiles != "" {
		fmt.Fprintf(&b, "\n# Relevant files\n\n%s\n", in.RelevantFiles)
	}
	if p := in.Previous; p != nil {
		fmt.Fprintf(&b, "\n# Previous attempt\n\nFailure: %s\nSummary: %s\n", p.Failure, p.Summary)
		if p.InheritedWorktree != "" {
			fmt.Fprintf(&b, "\nInherited worktree: %s\n변경은 이미 worktree에 있다.\n", p.InheritedWorktree)
		} else {
			fmt.Fprintf(&b, "\nSalvage patch (input only; do not apply automatically):\n%s\n", packetPatch(p.SalvagePatch))
		}
		fmt.Fprintf(&b, "\nLast gate output:\n%s\n\nLast findings (reference only; not findings of this round. If this round's RoundMessage has no \"# Findings\" section, submit.dispositions is []):\n", p.GateOutput)
		writeFindings(&b, p.Findings)
	}
	if a := in.Operator; a != nil {
		fmt.Fprintf(&b, "\n# Operator answer\n\nQuestion: %s\nAnswer: %s\n", a.Question, a.Answer)
	}
	if in.CodeBudget != "" {
		fmt.Fprintf(&b, "\n# Code size budget\n\n%s\n", in.CodeBudget)
	}
	if in.Role == "reviewer" {
		writeAllowedReview(&b, in)
		writeReviewContext(&b, in)
		if in.Decisions != "" {
			fmt.Fprintf(&b, "\n# Decisions\n\n현재 attempt: %d. 다른 attempt의 기록은 이력이다.\n\n%s", in.DecisionAttempt, in.Decisions)
		}
		if in.AssetManifest != "" {
			fmt.Fprintf(&b, "\n# Asset manifest\n\n%s\n", in.AssetManifest)
		}
		b.WriteString("\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n")
	} else {
		b.WriteString("\n# Finish\n\n작업이 끝나면 `submit`을 호출한다. 결정이 사용자의 것이면 `ask_user`를 호출한다.\n")
	}
	writeLanePacket(&b, in.Lane)
	return b.String()
}

func writePacketGate(b *strings.Builder, in PacketInput) PacketInput {
	if in.GateAbsent {
		b.WriteString("(없음: theora.gate.json이 base에 없다)\n")
		in.GateSummary = "theora.gate.json 없음: 이 저장소에는 검사 명령이 없다. 검사 결과 없이 diff만으로 판정한다."
	} else {
		writeCommands(b, in.GateCommands)
	}
	if len(in.TaskChecks) > 0 {
		b.WriteString("\nTask checks:")
		if in.GateAbsent {
			b.WriteString(" (gate 없음: 실행하지 않음)")
		}
		b.WriteByte('\n')
		writeCommands(b, in.TaskChecks)
	}
	if in.Role == "reviewer" {
		writeAdjacentChecks(b, in)
	}
	return in
}

func writeAdjacentChecks(b *strings.Builder, in PacketInput) {
	var entries []Adjacent
	for _, entry := range in.Adjacent {
		if entry.Rule == "2a" && len(entry.Check) > 0 {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return
	}
	b.WriteString("\nAdjacent base checks:")
	if in.GateAbsent {
		b.WriteString(" (gate 없음: 실행하지 않음)")
	}
	b.WriteByte('\n')
	for _, entry := range entries {
		data, _ := json.Marshal(entry.Check)
		fmt.Fprintf(b, "- %s: %s\n", entry.File, data)
	}
}

func writeReviewDiff(b *strings.Builder, in PacketInput) {
	fmt.Fprintf(b, "\nDiff: %s..%s\nDiff statistics:\n%s\n\nGate results:\n%s\n", in.BaseCommit, in.CandidateCommit, in.DiffStat, in.GateSummary)
	if in.SyncReview != "" {
		fmt.Fprintf(b, "\n# Main synchronization review\n\n%s\n", in.SyncReview)
	}
	if len(in.OutsideTouches) > 0 {
		b.WriteString("\n# Changes outside declared touches\n\n")
		for _, path := range in.OutsideTouches {
			fmt.Fprintf(b, "- %s\n", path)
		}
	}
}

func writeAllowedReview(b *strings.Builder, in PacketInput) {
	if len(in.Allowed) == 0 || len(in.OutsideAllowed) == 0 {
		writeAllowedChanges(b, in)
		return
	}
	b.WriteString("\n# Changes outside allowed paths\n\n이 목록의 파일은 §3에 따라 blocking이다(DESIGN §3.5의 딸린 변경으로 submit `adjacent`에 적힌 근거가 실제 diff와 맞는 경우만 예외).\n\n")
	writeAllowedEntries(b, in)
}

func writeAllowedChanges(b *strings.Builder, in PacketInput) {
	if len(in.Allowed) == 0 {
		if len(in.Adjacent) > 0 {
			b.WriteString("\n# Adjacent changes\n\n")
			for _, entry := range in.Adjacent {
				fmt.Fprintf(b, "- %s — rule %s: %s\n", entry.File, entry.Rule, entry.Reason)
			}
		}
		return
	}
	if len(in.OutsideAllowed) == 0 {
		return
	}
	b.WriteString("\n# Changes outside allowed paths\n\n")
	writeAllowedEntries(b, in)
}

func writeAllowedEntries(b *strings.Builder, in PacketInput) {
	for _, file := range in.OutsideAllowed {
		scope, _ := AdjacentScope(file, in.Allowed, in.Adjacent)
		fmt.Fprintf(b, "- %s %s\n", file, scope)
	}
}

func AdjacentScope(file string, allowed []string, entries []Adjacent) (string, bool) {
	kind := outsideKind(file, allowed)
	match, valid := adjacentMatch(file, kind, entries)
	return fmt.Sprintf("[%s] — %s", kind, match), valid
}

func packetPath(value string) string {
	return path.Clean(strings.ToLower(strings.ReplaceAll(value, `\`, "/")))
}

func outsideKind(file string, allowed []string) string {
	file = packetPath(file)
	if packetTest(file) {
		return "test"
	}
	for _, prefix := range allowed {
		name := packetPath(prefix)
		if packetProduction(prefix) && path.Dir(name) == path.Dir(file) {
			return "same-dir"
		}
	}
	return "other"
}

func packetTest(file string) bool {
	return strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, "_test.mjs") || strings.HasSuffix(file, "_test.js")
}

func packetProduction(file string) bool {
	return !strings.HasSuffix(strings.ReplaceAll(file, `\`, "/"), "/") && !packetTest(packetPath(file))
}

func adjacentMatch(file, kind string, entries []Adjacent) (string, bool) {
	for _, entry := range entries {
		if entry.File != file {
			continue
		}
		valid := kind == "same-dir" && (entry.Rule == "2a" || entry.Rule == "2b")
		if kind == "test" {
			valid = entry.Rule == "1" || entry.Rule == "2a" && adjacentProduction(file, entries)
		}
		if !valid || entry.Rule == "2a" && len(entry.Check) == 0 {
			return "§3.5 밖", false
		}
		return fmt.Sprintf("rule %s: %s", entry.Rule, entry.Reason), true
	}
	return "근거 없음", false
}

func adjacentProduction(file string, entries []Adjacent) bool {
	for _, entry := range entries {
		name := packetPath(entry.File)
		if entry.Rule == "2a" && len(entry.Check) > 0 && packetProduction(entry.File) && path.Dir(name) == path.Dir(packetPath(file)) {
			return true
		}
	}
	return false
}

func writeGoalContext(b *strings.Builder, in PacketInput) {
	if in.Role == "reviewer" && in.UnchangedFix {
		b.WriteString("이 fix Task는 변경 없이 제출됐다. 착륙 gate 실패가 재현되지 않았는지(이 Task의 gate 결과), 또는 rejected 사유가 맞는지 판정한다\n\n")
	}
	fmt.Fprintf(b, "# Goal\n\n%s\n\n%s\n", in.GoalTitle, in.GoalSpec)
	if in.GoalDesign != "" {
		fmt.Fprintf(b, "\nDesign: %s\n", in.GoalDesign)
	}
}

func packetPatch(patch string) string {
	const limit = 200 * 1024
	if len(patch) <= limit {
		return patch
	}
	end := limit
	for end > 0 && !utf8.RuneStart(patch[end]) {
		end--
	}
	return fmt.Sprintf("%s\n[truncated %d bytes]", patch[:end], len(patch)-end)
}

func writeCommands(b *strings.Builder, commands [][]string) {
	for _, argv := range commands {
		data, _ := json.Marshal(argv)
		fmt.Fprintf(b, "- %s\n", data)
	}
}

func writeFindings(b *strings.Builder, findings []Finding) {
	for i, finding := range findings {
		data, _ := json.Marshal(finding)
		fmt.Fprintf(b, "%d. %s\n", i+1, data)
	}
}

func writeReviewContext(b *strings.Builder, in PacketInput) {
	fmt.Fprintf(b, "\n# Implementer claims\n\n다음 설명은 검증 대상이지 사실이 아니다. diff와 요구 사항, gate 결과에 대조하라.\n\n%s\n", in.ImplementerSummary)
	if in.Round < 2 && len(in.PriorFindings) == 0 {
		return
	}
	writePriorContext(b, in)
	b.WriteString("\n해결 기준은 reviewer 계약의 Prior findings and dispositions 절을 따른다.\n")
}

func writePriorContext(b *strings.Builder, in PacketInput) {
	b.WriteString("\n# Prior findings\n\n")
	writeFindings(b, in.PriorFindings)
	b.WriteString("\nDispositions:\n")
	for _, disposition := range in.Dispositions {
		fmt.Fprintf(b, "%d. %s: %s", disposition.Finding, disposition.Action, disposition.Reason)
		if disposition.Cause != "" {
			fmt.Fprintf(b, "\n   cause: %s", disposition.Cause)
		}
		b.WriteByte('\n')
	}
}

func writeCausePacket(b *strings.Builder, in PacketInput) {
	fmt.Fprintf(b, "\n# Cause check\n\nDiff: %s..%s\nDiff statistics:\n%s\n", in.BaseCommit, in.CandidateCommit, in.DiffStat)
	writeAllowedChanges(b, in)
	writePriorContext(b, in)
	numbers, _ := json.Marshal(in.Cause)
	fmt.Fprintf(b, "\nChecked fixed findings: %s\n", numbers)
	b.WriteString("\n해결 기준은 reviewer 계약의 Prior findings and dispositions 절을 따른다.\n")
}

func BuildRoundMessage(round int, gateOutput string, findings []Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Round %d\n", round)
	if gateOutput != "" {
		fmt.Fprintf(&b, "\n# Gate output\n\n    %s\n", strings.ReplaceAll(gateOutput, "\n", "\n    "))
	}
	if len(findings) > 0 {
		b.WriteString("\n# Findings\n\n")
		writeFindings(&b, findings)
		b.WriteString("\n# Dispositions\n\n각 finding을 고치거나 근거를 적어 거절하고 `submit.dispositions`에 전부 보고하라. fixed에는 cause(깨진 가정·규칙과 그 자리, 수정이 그 자리인지, 같은 원인의 다른 자리 처리)를 적는다. 지적된 줄에서 입력만 막는 수정은 해결이 아니다.\n")
	}
	return b.String()
}

func writeLanePacket(b *strings.Builder, lane *LanePacket) {
	if lane != nil {
		fmt.Fprintf(b, "\n# Lane %d/%d\n\n%s\n\n이 lane의 paths: %s\n다른 lane과 부모의 paths (고치지 않는다): %s\n다른 lane이 고치는 중이라 테스트가 빨갈 수 있다. 질문은 부모에게 summary로 전하고 submit으로 끝낸다.\n", lane.Index, lane.Count, lane.Brief, strings.Join(lane.Paths, ", "), strings.Join(lane.Others, ", "))
	}
}

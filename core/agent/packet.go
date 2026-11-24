package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

type PacketInput struct {
	Role, GoalTitle, GoalSpec, TaskID, TaskTitle, TaskSpec string
	GoalDesign                                             string
	BaseCommit, Branch, CandidateCommit                    string
	DiffStat, ChecksSummary, ImplementerSummary            string
	ImplementerChecks                                      string
	Decisions, AssetManifest                               string
	DecisionAttempt                                        int
	Dependencies                                           []PacketDependency
	GateCommands                                           [][]string
	TaskChecks                                             [][]string
	Previous                                               *PreviousAttempt
	Round                                                  int
	PriorFindings                                          []Finding
	Cause                                                  []int
	Dispositions                                           []Disposition
	OutsideTouches                                         []string
	Allowed, OutsideAllowed                                []string
	Adjacent                                               []Adjacent
	RelevantFiles                                          string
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

type PatchFile struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool
}

type PreviousAttempt struct {
	Failure, Summary string
	SalvagePath      string
	SalvageFiles     []PatchFile
	GateOutput       string
	Findings         []Finding
}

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
	writePreviousAttempt(&b, in)
	if in.Role == "reviewer" {
		writeAllowedChanges(&b, in)
		writeReviewContext(&b, in)
		if in.Decisions != "" {
			fmt.Fprintf(&b, "\n# Decisions\n\n현재 attempt: %d. 다른 attempt의 기록은 이력이다.\n\n%s", in.DecisionAttempt, in.Decisions)
		}
		if in.AssetManifest != "" {
			fmt.Fprintf(&b, "\n# Asset manifest\n\n%s\n", in.AssetManifest)
		}
		b.WriteString("\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n")
	} else {
		b.WriteString("\n# Finish\n\n작업이 끝나면 `submit`을 호출한다. 해결되지 않은 질문은 `ask_reviewer`로 보내고 답만 남으면 `wait_answer`를 호출한다.\n")
	}
	writeLanePacket(&b, in.Lane)
	return b.String()
}

func writePacketGate(b *strings.Builder, in PacketInput) PacketInput {
	if in.GateAbsent {
		b.WriteString("(없음: theora.gate.json이 base에 없다)\n")
	} else {
		writeCommands(b, in.GateCommands)
	}
	if len(in.TaskChecks) > 0 {
		b.WriteString("\nTask checks:\n")
		writeCommands(b, in.TaskChecks)
		if in.Role == "reviewer" {
			b.WriteString("Task checks는 엔진이 이 후보에서 리뷰 전에 실행한다. 아래 Candidate checks가 그 결과다. 프로젝트 gate는 리뷰 PASS 뒤에 실행된다.\n")
		} else {
			b.WriteString("Task checks는 엔진이 이 후보에서 리뷰 전에 실행하므로 직접 돌리지 않아도 된다. 프로젝트 gate는 리뷰 PASS 뒤에 실행된다.\n")
		}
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
	b.WriteString("\nAdjacent base checks:\n")
	for _, entry := range entries {
		data, _ := json.Marshal(entry.Check)
		fmt.Fprintf(b, "- %s: %s\n", entry.File, data)
	}
}

func writeReviewDiff(b *strings.Builder, in PacketInput) {
	fmt.Fprintf(b, "\nDiff: %s..%s\nDiff statistics:\n%s\n\nCandidate checks:\n", in.BaseCommit, in.CandidateCommit, in.DiffStat)
	if strings.TrimSpace(in.ChecksSummary) == "" {
		b.WriteString("(없음: 이 후보에서 실행한 후보 전용 검사가 없다)\n")
	} else {
		b.WriteString(in.ChecksSummary)
	}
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
	b.WriteString("\n# Changes outside allowed paths\n\nallowed는 계획 범위다. 아래 분류와 adjacent는 검토 자료이며 경로 밖이라는 사실만으로 blocking이 아니다. 실제 diff와 결정을 Goal·Task 목적에 대조한다.\n\n")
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
		b.WriteString("이 fix Task는 변경 없이 제출됐다. 착륙 gate 실패가 재현되지 않았는지(이 Task의 후보 전용 검사 결과), 또는 rejected 사유가 맞는지 판정한다\n\n")
	}
	fmt.Fprintf(b, "# Goal\n\n%s\n\n%s\n", in.GoalTitle, in.GoalSpec)
	if in.GoalDesign != "" {
		fmt.Fprintf(b, "\nDesign: %s\n", in.GoalDesign)
	}
}

func writePreviousAttempt(b *strings.Builder, in PacketInput) {
	p := in.Previous
	if p == nil {
		return
	}
	fmt.Fprintf(b, "\n# Previous attempt\n\nFailure: %s\nSummary: %s\n", p.Failure, p.Summary)
	writePreviousSalvage(b, p)
	if in.Role != "reviewer" {
		fmt.Fprintf(b, "\nLast gate output:\n%s\n", p.GateOutput)
	}
	b.WriteString("\nLast findings (reference only; not findings of this round. If this round's RoundMessage has no \"# Findings\" section, submit.dispositions is []):\n")
	writeFindings(b, p.Findings)
}

func writePreviousSalvage(b *strings.Builder, p *PreviousAttempt) {
	if p.SalvagePath == "" {
		b.WriteString("\nSalvage patch: (none)\n")
		return
	}
	fmt.Fprintf(b, "\nSalvage patch (input only; do not apply automatically; use `read_file` on the path below to inspect diff hunks if needed):\nPath: %s\n", p.SalvagePath)
	if len(p.SalvageFiles) == 0 {
		b.WriteString("Changed files (0): (none)\n")
		return
	}
	fmt.Fprintf(b, "Changed files (%d):\n", len(p.SalvageFiles))
	for _, file := range p.SalvageFiles {
		if file.Binary {
			fmt.Fprintf(b, "- %s (binary)\n", file.Path)
			continue
		}
		fmt.Fprintf(b, "- %s (+%d -%d)\n", file.Path, file.Added, file.Deleted)
	}
}

// SummarizePatch scans a git unified diff file in a single pass and returns the changed files with line counts.
func SummarizePatch(path string) ([]PatchFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open previous patch: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat previous patch: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("read previous patch: %s is a directory", path)
	}
	files, err := parsePatchStats(file)
	if err != nil {
		return nil, fmt.Errorf("read previous patch: %w", err)
	}
	return files, nil
}

func parsePatchStats(r io.Reader) ([]PatchFile, error) {
	br := bufio.NewReader(r)
	var files []PatchFile
	var inHunk, inBinary bool
	for {
		line, ok, err := readPatchLine(br)
		if err != nil {
			return nil, err
		}
		if !ok {
			return files, nil
		}
		if strings.HasPrefix(line, "diff --git ") {
			files = append(files, PatchFile{Path: parseDiffGitPath(line[len("diff --git "):])})
			inHunk, inBinary = false, false
			continue
		}
		if len(files) == 0 || inBinary {
			continue
		}
		cur := &files[len(files)-1]
		if inHunk {
			countHunkLine(cur, line)
			continue
		}
		applyPatchHeader(cur, line, &inHunk, &inBinary)
	}
}

// Keep only the leading bytes of each line so overlong content lines (e.g. minified bundles) never fail or buffer megabytes.
func readPatchLine(r *bufio.Reader) (string, bool, error) {
	const maxKeep = 8192
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf) < maxKeep {
			keep := frag
			if rem := maxKeep - len(buf); len(keep) > rem {
				keep = keep[:rem]
			}
			buf = append(buf, keep...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			if len(buf) == 0 {
				return "", false, nil
			}
			return trimLineEnd(buf), true, nil
		}
		if err != nil {
			return "", false, err
		}
		return trimLineEnd(buf), true, nil
	}
}

func trimLineEnd(line []byte) string {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return string(line)
}

func countHunkLine(cur *PatchFile, line string) {
	if strings.HasPrefix(line, "@@ ") {
		return
	}
	if strings.HasPrefix(line, "+") {
		cur.Added++
	} else if strings.HasPrefix(line, "-") {
		cur.Deleted++
	}
}

func applyPatchHeader(cur *PatchFile, line string, inHunk, inBinary *bool) {
	switch {
	case strings.HasPrefix(line, "@@ "):
		*inHunk = true
	case line == "GIT binary patch" || strings.HasPrefix(line, "Binary files "):
		cur.Binary, *inBinary = true, true
	case strings.HasPrefix(line, "rename to "):
		cur.Path = unquoteGitPath(line[len("rename to "):])
	case strings.HasPrefix(line, "+++ "):
		if p := strings.TrimSuffix(line[len("+++ "):], "\t"); p != "/dev/null" {
			cur.Path = strings.TrimPrefix(unquoteGitPath(p), "b/")
		}
	case cur.Path == "" && strings.HasPrefix(line, "--- "):
		if p := strings.TrimSuffix(line[len("--- "):], "\t"); p != "/dev/null" {
			cur.Path = strings.TrimPrefix(unquoteGitPath(p), "a/")
		}
	}
}

func parseDiffGitPath(rest string) string {
	if strings.HasPrefix(rest, `"`) {
		if end := quotedEnd(rest); end > 0 && end+1 < len(rest) && rest[end+1] == ' ' {
			return strings.TrimPrefix(unquoteGitPath(rest[end+2:]), "b/")
		}
	}
	if _, b, ok := strings.Cut(rest, ` "b/`); ok {
		return strings.TrimPrefix(unquoteGitPath(`"b/`+b), "b/")
	}
	if strings.HasPrefix(rest, "a/") && len(rest) >= 5 && (len(rest)-5)%2 == 0 {
		mid := 2 + (len(rest)-5)/2
		if rest[mid:mid+3] == " b/" && rest[2:mid] == rest[mid+3:] {
			return rest[2:mid]
		}
	}
	if _, b, ok := strings.Cut(rest, " b/"); ok {
		return b
	}
	return rest
}

func quotedEnd(s string) int {
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '"' {
			return i
		}
	}
	return -1
}

func unquoteGitPath(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if unquoted, err := strconv.Unquote(raw); err == nil {
			return unquoted
		}
	}
	return raw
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
	fmt.Fprintf(b, "\n# Implementer claims\n\n다음 설명은 검증 대상이지 사실이 아니다. diff와 요구 사항, Candidate checks에 대조하라.\n\n%s\n", in.ImplementerSummary)
	checks := in.ImplementerChecks
	if checks == "" {
		checks = "(없음)\n"
	}
	fmt.Fprintf(b, "\n# Implementer checks\n\n%s", checks)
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
		b.WriteString("\n# Dispositions\n\n각 finding을 고치거나 근거를 적어 거절하고 `submit.dispositions`에 전부 보고하라. 같은 round 지적은 먼저 공통 원인으로 묶는다. fixed에는 cause(원인과 주인 → 원인에서 나온 찾기 기준 → 그 기준으로 allowed 전체 search → 찾은 자리와 처리: 주인 한 곳에서 먼저 고치고, 아니면 범위 안 모두 함께 고침; 범위 밖은 후속)를 적는다. 지적된 줄에서 입력만 막는 수정은 해결이 아니다.\n")
	}
	return b.String()
}

func writeLanePacket(b *strings.Builder, lane *LanePacket) {
	if lane != nil {
		fmt.Fprintf(b, "\n# Lane %d/%d\n\n%s\n\n이 lane의 paths: %s\n다른 lane과 부모의 paths (고치지 않는다): %s\n다른 lane이 고치는 중이라 테스트가 빨갈 수 있다. 질문은 부모에게 summary로 전하고 submit으로 끝낸다.\n", lane.Index, lane.Count, lane.Brief, strings.Join(lane.Paths, ", "), strings.Join(lane.Others, ", "))
	}
}

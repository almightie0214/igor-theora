package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These checks guard contract text, not a model's adherence to it.
func TestRequiredCheckContracts(t *testing.T) {
	t.Parallel()
	for role, sentences := range map[string][]string{
		"designer": {
			"For each check, label it `리뷰 전 필수` (required before review) or `착륙 뒤 운영 관찰` (post-landing observation), and state its owner, environment, observable result, and retained evidence.",
			"Describe shared timing, ownership, and environment in the text rather than adding new fields or stores.",
			"Put outcome checks in section 0 and implementers' pre-review duties in the Tasks; do not put post-landing observations in the Tasks.",
			"Before registration, agree with the person on the owner, environment, timing, and evidence delivery for required checks beyond the agent's tools or environment, such as checks requiring an actual IME or human browser input.",
			"Present any unresolved choices to the person and ask for a decision before registration.",
			"Do not substitute automated tests or gates for checks the agent cannot perform.",
			"After registration, require implementers to use ask_user when a required check is unavailable or its timing is contradictory.",
			"Do not move required checks to post-landing observation or lower completion conditions.",
			"Require implementers to fix ordinary test failures within scope.",
			"Keep the gates for user choices and agreement to draft; these principles apply to all projects, whereas Theora-specific commands and budgets do not.",
		},
		"implementer": {
			"In summary, report the result and execution evidence for each required pre-review check, or explain why it remains unverified and what decision is needed.",
			"Do not claim completion without evidence.",
			"Report failed checks as failures, and distinguish their output from the problems that remain.",
			"A check that was not run, was interrupted, or has no available output is unverified, not successful.",
			"Explaining why a check is unverified does not waive it or constitute approval.",
			"For each required check, provide the actual command or manual procedure, the tested revision or assets, the environment, the exit status or manual observation, and the relevant raw output.",
			"If there is no candidate yet, identify the tested base and changed assets; never invent a future hash.",
			"Do not invent manual-check exit codes.",
			"Instead of including the raw evidence directly, you may cite the exact location and range of a record that the reviewer can read through permitted tools and paths.",
			"Evidence is not secured if its existence or accessibility is unconfirmed, or if truncation hides required output.",
			"Output ids available only to the implementer, inaccessible .theora/ paths, or temporary files that disappear are not sufficient evidence on their own.",
			"No separate evidence file is required.",
			"Keep tests_run as a string array of the commands actually executed and their results; neither tests_run nor notes alone can replace the check-by-check mapping in summary.",
			"Notes may provide additional context, but summary must also contain the required evidence, limitations, and reasons why checks remain unverified.",
			"Report post-landing operational observations separately, stating that they have not been run and identifying their owner, environment, and observation items.",
			"Do not substitute gate success for post-landing observation.",
			"Call ask_user when a user decision is needed because a required check is unavailable or its timing is contradictory.",
			"Do not move required checks to post-landing observation, lower completion conditions, or substitute automated tests for unavailable required manual checks.",
			"Fix ordinary test failures within scope.",
			"The summary presents claims for independent review against the specification, diff, and gate; it does not automatically grant approval or an exemption.",
		},
	} {
		t.Run(role, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "roles", role, "agent.md"))
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			for i, sentence := range sentences {
				t.Run(fmt.Sprintf("obligation-%d", i+1), func(t *testing.T) {
					if strings.Count(text, sentence) != 1 {
						t.Errorf("want exactly one obligation sentence: %q", sentence)
					}
				})
			}
			if strings.Contains(strings.ToLower(text), "notes may describe relevant limitations or context.") {
				t.Error("obsolete notes-only limitation guidance remains")
			}
		})
	}
}

// Fixed examples exercise packet delivery only; no browser or operational run occurs.
func TestReviewCheckEvidence(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, summary string }{
		{"browser", "브라우저 확인 근거를 연결한다\n" +
			"리뷰 전 필수: 브라우저 → 실행, 수동 절차: /chat 열기 → 입력 → 전송.\n" +
			"대상: base abc123 + 변경 web/chat.js; 환경: 테스트 PC, Chromium.\n" +
			"관찰 원문: 입력 문장이 한 번 표시됨; 요청 1건. 수동 관찰이며 exit code 없음."},
		{"ime", "실제 IME 미확인을 보고한다\n" +
			"리뷰 전 필수: 실제 IME → 미확인, 에이전트 환경에 실제 IME 없음.\n" +
			"필요한 결정: 담당 사용자·IME PC에서의 절차와 근거 전달 시점. 자동 테스트는 대체 근거가 아님."},
		{"failed", "실패와 남은 문제를 구별한다\n" +
			"리뷰 전 필수: 입력 회귀 → 실패. 명령: go test ./input -count=1\n" +
			"대상: base abc123 + 변경 input.go; 환경: Task worktree; exit 1.\n" +
			"원문: FAIL TestInput: want 1, got 2\n남은 문제: 중복 전송 원인 수정 필요."},
		{"inaccessible", "접근 불가 근거를 미확인으로 보고한다\n" +
			"리뷰 전 필수: 브라우저 원문 → 미확인. 기록 .theora/browser.txt는 reviewer 접근 불가.\n" +
			"구현자 전용 출력 id만으로 충족하지 않음; 필요한 결정: 읽을 수 있는 원문 전달 방법."},
		{"post-landing", "착륙 뒤 관찰을 분리한다\n" +
			"착륙 뒤 운영 관찰: 미실행. 담당: 운영자; 환경: 기존 운영 세션.\n" +
			"관찰 항목: 설계 항목 → 제출 summary → 실제 reviewer 입력, 근거 누락 반려·전체 리뷰 회차.\n" +
			"표본 없음: 미관측. gate 통과로 대체하지 않음."},
		{"empty", ""},
	}
	for _, round := range []int{1, 2} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("round-%d/%s", round, tc.name), func(t *testing.T) {
				in := PacketInput{Role: "reviewer", Round: round, ImplementerSummary: tc.summary,
					BaseCommit: "abc123", CandidateCommit: "def456", GateSummary: "gate passed"}
				if round == 2 {
					in.PriorFindings = []Finding{{Severity: "blocking", Summary: "근거 누락", Reason: "원문 필요"}}
					in.Dispositions = []Disposition{{Finding: 1, Action: "fixed", Reason: "summary에 원문 추가"}}
				}
				packet := BuildPacket(in)
				_, claims, ok := strings.Cut(packet, "\n# Implementer claims\n\n")
				if !ok {
					t.Fatal("review packet has no claims heading")
				}
				claims, tail, ok := strings.Cut(claims, "\n# ")
				if !ok {
					t.Fatal("review packet has no section after claims")
				}
				want := "다음 설명은 검증 대상이지 사실이 아니다. diff와 요구 사항, gate 결과에 대조하라.\n\n" + tc.summary + "\n"
				if claims != want {
					t.Errorf("claims changed, including warning or empty evidence:\ngot %q\nwant %q", claims, want)
				}
				if round == 1 && !strings.HasPrefix(tail, "Finish\n") {
					t.Error("round 1 claims not followed by finish")
				}
				if round == 2 && (!strings.HasPrefix(tail, "Prior findings\n") || !strings.Contains(tail, "1. fixed: summary에 원문 추가")) {
					t.Error("fix round missing prior findings or disposition")
				}
			})
		}
	}
}

package codex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func checkCLIAnswer(t *testing.T) {
	for _, tc := range []struct{ name, answer, want string }{
		{"plain", "plain answer", "plain answer"},
		{"checkpoint", `{"summary":"checkpoint"}`, `{"summary":"checkpoint"}`},
		{"malformed calls", `{"calls":"bad"}`, `{"calls":"bad"}`},
		{"schema suppresses calls", `{"calls":[{"name":"reply","arguments":{"text":"ok"}}]}`, `{"calls":[{"name":"reply","arguments":{"text":"ok"}}]}`},
		{"single fenced text", "```\nplain answer with ``` inline\n```", "plain answer with ``` inline"},
		{"single fence with indented example", "```\n예시:\n    ```go\n    func f() {}\n    ```\n```", "예시:\n    ```go\n    func f() {}\n    ```"},
		{"single fence with tab-indented example", "```\n예시:\n\t```go\n\tfunc f() {}\n\t```\n```", "예시:\n\t```go\n\tfunc f() {}\n\t```"},
		{"single fence with mixed-indented example", "```\n예시:\n \t```go\n \tfunc f() {}\n \t```\n```", "예시:\n \t```go\n \tfunc f() {}\n \t```"},
		{"single fence with inline code on a new line", "```\n예시:\n```go test```를 실행한다.\n```", "예시:\n```go test```를 실행한다."},
		{"single fence with inline code ending the line", "```\n예시:\n```go test```\n```", "예시:\n```go test```"},
		{"single fence with inline JSON ending the line", "```\n예시:\n```{}```\n```", "예시:\n```{}```"},
		{"single fence with inline unpaired quote", "```\n예시:\n```echo '\"'```\n```", "예시:\n```echo '\"'```"},
		{"single fence with inline native path", "```\n예시:\n```echo \"C:\\work\"```\n```", "예시:\n```echo \"C:\\work\"```"},
		{"single fence with two inline pairs", "```\n예시:\n```go test``` 와 ```pwd```\n```", "예시:\n```go test``` 와 ```pwd```"},
		{"single fence with inline JSON example", "```\n예시:\n```{}```는 빈 객체다.\n```", "예시:\n```{}```는 빈 객체다."},
		{"single fence with inline expression", "```\n예시:\n```1 + 2```를 계산한다.\n```", "예시:\n```1 + 2```를 계산한다."},
		{"single fence with inline subtraction", "```\n예시:\n```1 - 2```를 계산한다.\n```", "예시:\n```1 - 2```를 계산한다."},
		{"single fence with inline compound literal", "```\n예시:\n```{}{} ```는 예시다.\n```", "예시:\n```{}{} ```는 예시다."},
		{"numeric answer after enclosed prose", "```\nWaiting.\n```1```json\n{}\n```", "```\nWaiting.\n```1```json\n{}\n```"},
		{"last checkpoint", `{"summary":"draft"}` + "\t\n" + `{ "summary": "checkpoint" }`, `{ "summary": "checkpoint" }`},
		{"bare value after enclosed prose", "```\nWaiting.\n```{}\n```json\n{}\n```", "```\nWaiting.\n```{}\n```json\n{}\n```"},
		{"multiline bare value after enclosed prose", "```\nWaiting.\n```{\n}\n```json\n{}\n```", "```\nWaiting.\n```{\n}\n```json\n{}\n```"},
		{"multiline bare value glued on both ends", "```\nWaiting.\n```{\n}```json\n{}\n```", "```\nWaiting.\n```{\n}```json\n{}\n```"},
		{"invalid final answer after enclosed prose", "```\nWaiting.\n```{}\n```json\n{\"summary\":}\n```", "```\nWaiting.\n```{}\n```json\n{\"summary\":}\n```"},
		{"JSON string fence before invalid final answer", "```\nWaiting.\n```{}\"```\"\n```json\n{\"summary\":}\n```", "```\nWaiting.\n```{}\"```\"\n```json\n{\"summary\":}\n```"},
		{"JSON string fence after Unicode space", "```\nWaiting.\n```{}\u00a0\"```\"\n```json\n{\"summary\":}\n```", "```\nWaiting.\n```{}\u00a0\"```\"\n```json\n{\"summary\":}\n```"},
		{"JSON string fence inside invalid middle object", "```\nWaiting.\n```{}{\"x\":\"```\",\"y\":}\n```json\n{\"summary\":}\n```", "```\nWaiting.\n```{}{\"x\":\"```\",\"y\":}\n```json\n{\"summary\":}\n```"},
		{"nested JSON string fence before invalid final answer", "```\nWaiting.\n```{}[\"```\"]{\"text\":\"```\"}\n```json\n{\"summary\":}\n```", "```\nWaiting.\n```{}[\"```\"]{\"text\":\"```\"}\n```json\n{\"summary\":}\n```"},
		{"invalid glued final answer after enclosed prose", "```\nWaiting.\n```{\n}```json\n{\"summary\":}\n```", "```\nWaiting.\n```{\n}```json\n{\"summary\":}\n```"},
		{"invalid value directly after enclosed prose", "```\nWaiting.\n```{\"x\":}\n```json\n{}\n```", "```\nWaiting.\n```{\"x\":}\n```json\n{}\n```"},
		{"two inline pairs before outer closing fence", "```\nWaiting.\n```실행 중: ```go test```.```\n{}\n```", "Waiting.\n```실행 중: ```go test```.```\n{}"},
		{"inline code before independent invalid JSON fence", "```\nWaiting.\n```실행 중: ```go test```.```json\n{\"x\":}\n```", "```\nWaiting.\n```실행 중: ```go test```.```json\n{\"x\":}\n```"},
		{"independent JSON fence on next prose line", "```\nWaiting.\n```실행 중: ```go test```.\n완료.```json\n{}\n```", "```\nWaiting.\n```실행 중: ```go test```.\n완료.```json\n{}\n```"},
		{"independent fence after unpaired quote", "```\nWaiting.\n```실행 중: ```go test```.\n큰따옴표 \" 출력.```json\n{}\n```", "```\nWaiting.\n```실행 중: ```go test```.\n큰따옴표 \" 출력.```json\n{}\n```"},
		{"independent fence after native quoted path", "```\nWaiting.\n```실행 중: ```go test```.\n경로 \"C:\\work\" 확인.```json\n{}\n```", "```\nWaiting.\n```실행 중: ```go test```.\n경로 \"C:\\work\" 확인.```json\n{}\n```"},
		{"independent bare fence on next prose line", "```\nWaiting.\n```실행 중: ```go test```.\n완료.```\n{}\n```", "```\nWaiting.\n```실행 중: ```go test```.\n완료.```\n{}\n```"},
		{"inline code between independent fences", "```\nWaiting.\n```실행 중: ```go test```.```json\n{}\n```", "```\nWaiting.\n```실행 중: ```go test```.```json\n{}\n```"},
		{"plain text directly after enclosed prose", "```\nWaiting.\n```still waiting\n```json\n{}\n```", "```\nWaiting.\n```still waiting\n```json\n{}\n```"},
		{"invalid same-line middle answer", "```\nWaiting.\n```{}{\"x\":}\n```json\n{}\n```", "```\nWaiting.\n```{}{\"x\":}\n```json\n{}\n```"},
		{"invalid same-line middle answer glued to fence", "```\nWaiting.\n```{}{\"x\":}```json\n{}\n```", "```\nWaiting.\n```{}{\"x\":}```json\n{}\n```"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess(tc.answer)}}
			client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
			req := cliRequest(t)
			req.OutputSchema = json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}}}`)
			response, err := client.Complete(context.Background(), req)
			if err != nil || len(response.Items) != 1 || response.Items[0].Kind != "message" || response.Items[0].Role != "assistant" || response.Items[0].Text != tc.want {
				t.Fatalf("response %+v error %v", response, err)
			}
			if err := cliBackgroundGuidance(fixture.launches[0].prompt); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(fixture.launches[0].prompt, string(req.OutputSchema)) {
				t.Fatalf("output schema not delivered: %s", fixture.launches[0].prompt)
			}
			cliAssertStopped(t, fixture)
		})
	}
	for _, answer := range []string{
		"not JSON", `{"summary":"not calls"}`, `{"calls":"bad"}`,
		"```\nWaiting.\n```{}\n```json\n{\"calls\":}\n```",
		"```\nWaiting.\n```{}\"```\"\n```json\n{\"calls\":}\n```",
		"```\nWaiting.\n```1```json\n{\"calls\":}\n```",
		"```\nWaiting.\n```{\"x\":}\n```json\n{\"calls\":[{\"name\":\"reply\",\"arguments\":{}}]}\n```",
		"```\nWaiting.\n```실행 중: ```go test```.```json\n{\"calls\":[{\"name\":\"reply\",\"arguments\":{}}]}\n```",
		"```\nWaiting.\n```실행 중: ```go test```.\n완료.```json\n{\"calls\":[{\"name\":\"reply\",\"arguments\":{}}]}\n```",
		"```\nWaiting.\n```실행 중: ```go test```.\n경로 \"C:\\work\" 확인.```json\n{\"calls\":[{\"name\":\"reply\",\"arguments\":{}}]}\n```",
	} {
		fixture := &cliFixture{t: t, scripts: []func(*cliPeer) error{cliSuccess(answer)}}
		client := &CLIClient{Provider: "claudecode", StartAgent: fixture.start}
		response, err := client.Complete(context.Background(), cliRequest(t))
		if err != nil || len(response.Items) != 1 || response.Items[0].Text != answer {
			t.Fatalf("non-call response %+v error %v", response, err)
		}
		cliAssertStopped(t, fixture)
	}
}

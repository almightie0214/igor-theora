package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// RunToolPublicDetail is the interactive detail boundary. It cannot contain
// canonical events, requests, authorization, continuation or diagnostics.
type RunToolPublicDetail struct {
	Run                                      AgentRunID
	Dispatch, Invocation, Call, Name, Status string
	Fields                                   []RunToolPublicField
	Source                                   *RunToolPublicSource `json:",omitempty"`
}
type RunToolPublicSource struct {
	ID  string
	Run AgentRunID
}
type RunToolPublicField struct{ Label, Text string }

func (s *Store) QueryRunToolPublic(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, callID string) (RunToolPublicDetail, error) {
	evidence, _, err := s.dispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return RunToolPublicDetail{}, err
	}
	event, decoded, err := admittedPublicToolEvent(evidence.Invocation, callID)
	if err != nil {
		return RunToolPublicDetail{}, err
	}
	call := *event.Content.Call
	out := RunToolPublicDetail{Run: run, Dispatch: dispatch, Invocation: call.Invocation, Call: call.ID, Name: call.Name, Status: "pending", Fields: []RunToolPublicField{}}
	out.addInput(decoded)
	out.addSource(decoded, run)
	receipts, err := s.runLogToolResults(ctx, run, []InvocationEvent{event})
	if err != nil {
		return RunToolPublicDetail{}, err
	}
	if len(receipts) == 1 {
		out.addReceipt(decoded.Tool, receipts[0])
	}
	return out, nil
}

// Resolve the exact canonical call and its admitted native schema before any
// body or receipt projection. A name or a browser-supplied call ID is insufficient.
func admittedPublicToolEvent(evidence *InvocationDispatchEvidence, id string) (InvocationEvent, ToolCall, error) {
	if evidence != nil {
		for _, event := range evidence.Events {
			if event.Kind != "content" || event.Content == nil || event.Content.Call == nil || event.Content.Call.ID != id {
				continue
			}
			call := *event.Content.Call
			if _, ok := admittedPublicCall(evidence.Request, call); !ok {
				break
			}
			decoded, err := decodeNativeTool(call)
			return event, decoded, err
		}
	}
	return InvocationEvent{}, ToolCall{}, sql.ErrNoRows
}

func (d *RunToolPublicDetail) addSource(call ToolCall, run AgentRunID) {
	if call.Tool != "source.read" || (call.OriginRun != "" && call.OriginRun != run) {
		return
	}
	if validKey(call.Source) && publicDisplayText(call.Source) == call.Source {
		d.Source = &RunToolPublicSource{ID: call.Source, Run: run}
	}
}

func (d *RunToolPublicDetail) add(label, text string) {
	if text != "" {
		d.Fields = append(d.Fields, RunToolPublicField{label, publicDisplayText(text)})
	}
}

func (d *RunToolPublicDetail) addInput(call ToolCall) {
	d.add("파일", publicRelativePath(call.Path))
	switch call.Tool {
	case "workspace.read", "source.read":
		d.add("범위 시작", fmt.Sprint(call.Offset))
		d.add("읽기 길이", fmt.Sprint(call.Limit))
	case "workspace.write":
		d.add("요청한 내용 · 적용 여부는 결과 참조", string(call.Content))
	case "workspace.patch":
		for _, file := range call.Files {
			if len(d.Fields) >= 100 {
				break
			}
			path := publicRelativePath(file.Path)
			if path == "" {
				continue
			}
			var text strings.Builder
			text.WriteString(file.Operation + "\n" + file.Content)
			for _, hunk := range file.Hunks {
				if text.Len() > maxPublicDetailBytes {
					break
				}
				fmt.Fprintf(&text, "\n--- 변경 전\n%s\n+++ 요청한 변경\n%s", hunk.Old, hunk.New)
			}
			d.add("요청한 변경 · "+path, text.String())
		}
	case "process.run":
		// Shell expressions and argv may embed credentials/authority. Expose the
		// validated tool classification, not arbitrary command bodies.
		meaning := publicProcessMeaning(call)
		d.add("실행 종류", meaning.summary)
		d.add("대상", meaning.subject)
	case "context.search":
		d.add("범위", "프로젝트 근거")
	}
}

func (d *RunToolPublicDetail) addReceipt(tool string, receipt RunLogToolResult) {
	d.Status = receipt.Status
	// Authority requests and context updates contain protected admission material.
	if tool == "tool.request" || tool == "context.update" {
		return
	}
	d.add("실행 오류", receipt.Error)
	if receipt.OutputEncoding == "base64" {
		d.add("결과", fmt.Sprintf("바이너리 출력 · %d 바이트", receipt.Size))
		return
	}
	if receipt.OutputEncoding != "" {
		return
	}
	if tool == "process.run" {
		var result struct {
			ExitCode *int   `json:"exit_code"`
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
		}
		if json.Unmarshal([]byte(receipt.Output), &result) == nil {
			if result.ExitCode != nil {
				d.add("종료 코드", fmt.Sprint(*result.ExitCode))
			}
			d.add("표준 출력", result.Stdout)
			d.add("오류 출력", result.Stderr)
		}
	} else {
		d.add("도구 결과", receipt.Output)
	}
	if receipt.Truncated {
		d.add("출력 범위", "도구가 보존한 일부 출력입니다. 전체 결과로 간주하지 않습니다.")
	}
}

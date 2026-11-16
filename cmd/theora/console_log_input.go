package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleRequestFields(row consoleRow, payload, label, text string) (string, string) {
	var request consoleRequest
	if json.Unmarshal([]byte(payload), &request) != nil {
		return label, text
	}
	code := lang.Current()
	count := len(request.Items) + request.Keep + len(request.Append)
	label, text = "모델", fmt.Sprintf(lang.Text(code, "대화 %d개"), count)
	row["model"] = request.Model
	if request.Effort != "" {
		row["effort"] = request.Effort
	}
	if request.Refresh {
		row["refresh"] = true
		return "캐시 갱신", lang.Text(code, "캐시 갱신")
	}
	if len(request.Inputs) > 0 {
		parts := make([]string, 0, len(request.Inputs))
		for _, input := range request.Inputs {
			kind := "입력"
			switch input.Kind {
			case "human_answer":
				kind = "사람 답"
			case "tell":
				kind = "지시"
			}
			parts = append(parts, fmt.Sprintf("%d(%s)", input.ID, lang.Text(code, kind)))
		}
		row["inputs"] = request.Inputs
		label, text = "입력", fmt.Sprintf(lang.Text(code, "입력 %s 전달 · 대화 %d개"), strings.Join(parts, ", "), count)
	}
	return label, text
}

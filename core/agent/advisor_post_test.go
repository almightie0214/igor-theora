package agent

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func TestTaskQuestionPost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"login", "account", "outcome"} {
		t.Run(category, func(t *testing.T) {
			value := Advice{RequestID: 7, Verdict: "human", Category: category, Need: "need", Reason: "reason", Recommendation: "recommendation"}
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			s, _ := advisorSpec(t, "question", response(call("submit_advice", string(raw))))
			s.AdviceRequest.TaskNumber = 123
			value.Display = "T-123 · Need: need\nReason: reason\nRecommendation: recommendation"
			value.CallID = call("submit_advice", string(raw)).CallID
			result, err := Run(t.Context(), s)
			if err != nil || result.Advice == nil || !reflect.DeepEqual(*result.Advice, value) {
				t.Fatalf("human submission: %+v %v", result.Advice, err)
			}
		})
	}
	checkQuestionPostRejection(t)
	checkQuestionPostDisplay(t)
}

func checkQuestionPostRejection(t *testing.T) {
	valid := `{"request_id":7,"verdict":"human","category":"login","need":"need","reason":"reason","recommendation":"recommendation"}`
	var bad []string
	bad = append(bad, strings.Replace(valid, `"login"`, `"technical"`, 1))
	bad = append(bad, strings.TrimSuffix(valid, "}")+`,"display":"forged"}`)
	for _, name := range []string{"need", "reason", "recommendation"} {
		for _, text := range []string{"", " \t", "a\rb", "a\nb", "a\x00b", strings.Repeat("界", 121)} {
			encoded, _ := json.Marshal(text)
			bad = append(bad, strings.Replace(valid, fmt.Sprintf(`"%s":"%s"`, name, name), fmt.Sprintf(`"%s":%s`, name, encoded), 1))
		}
	}
	bad = append(bad, strings.Replace(valid, `"need":"need"`, `"need":"`+string([]byte{0xff})+`"`, 1))
	replies := make([]codex.Response, 0, len(bad)+1)
	for _, raw := range bad {
		replies = append(replies, response(call("submit_advice", raw)))
	}
	replies = append(replies, response(call("submit_advice", valid)))
	s, p := advisorSpec(t, "question", replies...)
	s.AdviceRequest.TaskNumber = 123
	result, err := Run(t.Context(), s)
	if err != nil || result.Advice == nil || len(p.requests) != len(replies) {
		t.Fatalf("invalid submissions did not continue child: result=%+v requests=%d want=%d err=%v", result.Advice, len(p.requests), len(replies), err)
	}
	for i := range bad {
		out := skillOutput(t, p.requests[i+1].Items, "submit_advice")
		if !strings.HasPrefix(out, "tool_error: submit_advice rejected:") {
			t.Errorf("invalid input %q accepted: %s", bad[i], out)
		}
	}
}

func checkQuestionPostDisplay(t *testing.T) {
	for _, tc := range []struct{ language, want string }{
		{"ko", "T-123 · 필요: 필요\n이유: 이유\n추천: 추천"},
		{"en", "T-123 · Need: 필요\nReason: 이유\nRecommendation: 추천"},
		{"ja", "T-123 · 必要: 필요\n理由: 이유\n推奨: 추천"},
		{"zh-Hans", "T-123 · 需要：필요\n原因：이유\n建议：추천"},
		{"zh-Hant", "T-123 · 需要：필요\n原因：이유\n建議：추천"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			value := Advice{Category: "account", Need: "필요", Reason: "이유", Recommendation: "추천"}
			body, err := TaskQuestionBody(tc.language, 123, value)
			if err != nil || body != tc.want {
				t.Fatalf("display=%q want=%q err=%v", body, tc.want, err)
			}
			for i, line := range strings.Split(tc.want, "\n") {
				checkQuestionPostLimit(t, tc.language, i, utf8.RuneCountInString(line)-2)
			}
		})
	}
	if _, err := TaskQuestionBody("en", 0, Advice{Category: "login", Need: "a", Reason: "b", Recommendation: "c"}); err == nil {
		t.Error("missing engine Task number accepted")
	}
}

func checkQuestionPostLimit(t *testing.T, language string, index, prefix int) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	initial := "ko"
	if language == initial {
		initial = "en"
	}
	if err := lang.Save(home, initial); err != nil {
		t.Fatal(err)
	}
	var replies []codex.Response
	var want string
	for _, size := range []int{121, 120} {
		value := Advice{RequestID: 7, Verdict: "human", Category: "outcome", Need: "a", Reason: "b", Recommendation: "c"}
		fields := []*string{&value.Need, &value.Reason, &value.Recommendation}
		*fields[index] = strings.Repeat("界", size-prefix)
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		replies = append(replies, response(call("submit_advice", string(raw))))
		if size == 120 {
			want, err = TaskQuestionBody(language, 123, value)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	s, p := advisorSpec(t, "question", replies...)
	s.AdviceRequest.TaskNumber = 123
	p.before = func() {
		if err := lang.Save(home, language); err != nil {
			t.Error(err)
			p.err = err
		}
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Advice == nil || len(p.requests) != 2 {
		t.Fatalf("%s line %d did not correct 121 to 120 in child: %+v requests=%d err=%v", language, index, result.Advice, len(p.requests), err)
	}
	if out := skillOutput(t, p.requests[1].Items, "submit_advice"); !strings.HasPrefix(out, "tool_error: submit_advice rejected:") {
		t.Errorf("%s line %d accepted 121 runes: %s", language, index, out)
	}
	if result.Advice.Display != want || utf8.RuneCountInString(strings.Split(result.Advice.Display, "\n")[index]) != 120 {
		t.Errorf("display=%q want current language %s body %q", result.Advice.Display, language, want)
	}
}

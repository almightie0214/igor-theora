package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReplyPrefix(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"Korean", `{"text":"안녕하세요`, "안녕하세요"},
		{"lines and punctuation", `{"text":"첫 줄\n둘째 줄\t\"인용\" \\ 경로`, "첫 줄\n둘째 줄\t\"인용\" \\ 경로"},
		{"all escapes", `{"text":"\b\f\r\/\t\n\\\""}`, "\b\f\r/\t\n\\\""},
		{"split escape", `{"text":"답\`, "답"},
		{"split Unicode", `{"text":"답\uD5`, "답"},
		{"Unicode", `{"text":"\uD55c\uAE00"}`, "한글"},
		{"mixed hex case", `{"text":"\ud55C\uAe00"}`, "한글"},
		{"split pair", `{"text":"답\uD83D`, "답"},
		{"split pair slash", `{"text":"답\uD83D\`, "답"},
		{"split pair marker", `{"text":"답\uD83D\u`, "답"},
		{"split pair digits", `{"text":"답\uD83D\uDE0`, "답"},
		{"pair", `{"text":"답\uD83D\uDE03"}`, "답😃"},
		{"split UTF-8", "{\"text\":\"답\xed\x95", "답"},
		{"literal replacement rune", `{"text":"�"}`, "�"},
		{"text first", `{"text":"공개","draft_action":{"goal":"SECRET"}}`, "공개"},
		{"text last", `{"draft_action":{"text":"SECRET","a":[true,false,null,-1.2e+3,{},[]]},"text":"공개"}`, "공개"},
		{"text middle", `{"a":42,"text":"공개","decision":{"question":"SECRET`, "공개"},
		{"escaped key", `{"te\u0078t":"공개"}`, "공개"},
		{"whitespace", " \n{ \t\"text\" \r: \"공개\" }\n", "공개"},
		{"empty string", `{"text":"`, ""},
		{"following partial literal", `{"text":"공개","x":tru`, "공개"},
		{"following partial number", `{"text":"공개","x":-1.2e+`, "공개"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := replyPrefix(tc.raw)
			if !ok || got != tc.want {
				t.Fatalf("replyPrefix = %q, %v; want %q, true", got, ok, tc.want)
			}
		})
	}
}

func TestReplyPrefixRejects(t *testing.T) {
	cases := []string{
		``, ` `, `{`, `{}`, `[]`, `null`, `"text"`,
		`{"other":"SECRET`,
		`{"draft_action":{"text":"SECRET"}}`,
		`{"decision":{"items":[{"text":"SECRET"}]}}`,
		`{"Text":"SECRET"}`, `{"text":false}`, `{"text":{}}`, `{"text":[]}`,
		`{"text":"public","text":"SECRET"}`,
		`{"text":"public","te\u0078t":`,
		`{"x":1,"x":2,"text":"public"}`,
		`{"text":"public","x":{"a":1,"a":2}}`,
		`{"x":{"a":1,"a":2},"text":"public"}`,
		`{"text":"public"} trailing`, `{"text":"public"}{}`,
		`{"text" "public"}`, `{"text":"public",}`, `{"text":"public"]`,
		`{"text":"public","x":[1,]}`, `{"text":"public","x":{1:2}}`,
		`{"text":"public","x":True}`, `{"text":"public","x":nulp}`,
		`{"text":"public","x":01}`, `{"text":"public","x":+1}`,
		`{"text":"public","x":.1}`, `{"text":"public","x":1.}`,
		`{"text":"public","x":1e+}`, `{"text":"public","x":-}`,
		`{"text":"public\a`, `{"text":"public\u12x`,
		`{"text":"public\uDC00`, `{"text":"public\uD800X`,
		`{"text":"public\uD800"}`, `{"text":"public\uD800\u0041"}`,
		`{"text":"public","x":"SECRET\q`,
		"{\"text\":\"public\nSECRET\"}",
		"{\"text\":\"public\xffSECRET\"}",
		"{\"text\":\"public\xed\xa0\x80\"}",
		"{\"text\":\"public\",\x00",
		"{\"text\":\"public\"}\x00",
		"{\"text\":\"public\"} \n\x00",
		`{"text":"` + strings.Repeat("x", replyPrefixLimit+1),
		`{"text":"` + strings.Repeat("한", replyPrefixLimit/3+1),
		`{"text":"` + strings.Repeat(`\u0061`, replyPrefixLimit+1),
		`{"text":"public","x":` + strings.Repeat("[", 64),
	}
	for i, raw := range cases {
		got, ok := replyPrefix(raw)
		if ok || got != "" {
			t.Errorf("case %d: got %q, %v; want no preview", i, got, ok)
		}
	}
}

func TestReplyPrefixByteCuts(t *testing.T) {
	want := "한글\n\"답\"\\😃끝"
	raw := `{"decision":{"text":"SECRET","a":[-12.5e-2,true,null]},"text":"한글\n\"답\"\\\uD83D\uDE03끝","tail":"SECRET"}`
	last := ""
	for cut := 0; cut <= len(raw); cut++ {
		got, ok := replyPrefix(raw[:cut])
		if !ok {
			if last != "" {
				t.Fatalf("cut %d discarded valid prefix %q", cut, last)
			}
			continue
		}
		if !utf8.ValidString(got) || !strings.HasPrefix(want, got) || !strings.HasPrefix(got, last) {
			t.Fatalf("cut %d: unsafe or nonmonotonic prefix %q after %q", cut, got, last)
		}
		last = got
	}
	if last != want {
		t.Fatalf("final prefix = %q, want %q", last, want)
	}
}

func TestReplyPrefixLimit(t *testing.T) {
	for _, text := range []string{
		strings.Repeat("a", replyPrefixLimit),
		strings.Repeat("한", replyPrefixLimit/3) + "a",
	} {
		raw, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := replyPrefix(string(raw))
		if !ok || got != text {
			t.Fatalf("limit: got %d bytes, %v; want %d", len(got), ok, len(text))
		}
	}
	// The limit is on decoded public bytes, not the size of other fields or
	// encoded escape sequences. Neither private bytes nor raw escapes leak.
	raw := `{"private":"` + strings.Repeat("SECRET", replyPrefixLimit/6+1) + `","text":"` + strings.Repeat(`\u0061`, replyPrefixLimit) + `"}`
	got, ok := replyPrefix(raw)
	if !ok || got != strings.Repeat("a", replyPrefixLimit) {
		t.Fatalf("encoded limit: got %d bytes, %v", len(got), ok)
	}
}

func TestReplyPrefixRejectsControlHex(t *testing.T) {
	for _, prefix := range []string{`{"text":"public\u`, `{"text":"public","x":"\u`} {
		for control := byte(0); control < 0x20; control++ {
			for digit := 0; digit < 4; digit++ {
				hex := []byte("0000")
				hex[digit] = control
				raw := prefix + string(hex) + `"}`
				if got, ok := replyPrefix(raw); ok || got != "" {
					t.Fatalf("control %#x at digit %d in %q: got %q, %v", control, digit, prefix, got, ok)
				}
			}
		}
	}
}

func TestReplyPrefixInvalidatesEarlierText(t *testing.T) {
	raw := `{"text":"공개"`
	if got, ok := replyPrefix(raw); !ok || got != "공개" {
		t.Fatalf("initial preview = %q, %v", got, ok)
	}
	for _, suffix := range []string{`,"text":`, `,"private":"\q`, `}false`} {
		if got, ok := replyPrefix(raw + suffix); ok || got != "" {
			t.Fatalf("suffix %q did not invalidate: %q, %v", suffix, got, ok)
		}
	}
}

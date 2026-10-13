package codex

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestImageItemRoundTrip(t *testing.T) {
	t.Parallel()
	item := Item{Kind: "message", Role: "user", Text: "look", Images: []Image{
		{Mime: "image/png", Data: []byte{1, 2, 3}},
		{Mime: "image/jpeg", Data: []byte{0, 255}},
	}}
	want := `{"content":[{"text":"look","type":"input_text"},{"image_url":"data:image/png;base64,AQID","type":"input_image"},{"image_url":"data:image/jpeg;base64,AP8=","type":"input_image"}],"role":"user","type":"message"}`
	data, err := json.Marshal(item)
	if err != nil || string(data) != want {
		t.Fatalf("item=%s error=%v", data, err)
	}
	var decoded Item
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, item) {
		t.Fatalf("decoded=%+v want=%+v", decoded, item)
	}
	again, err := json.Marshal(decoded)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatalf("round trip=%s error=%v", again, err)
	}
	for _, include := range []bool{true, false} {
		body, err := responsesBody(Request{Items: []Item{item}}, include)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["input"]) != "["+want+"]" {
			t.Fatalf("include=%t input=%s", include, fields["input"])
		}
	}
}

func TestImageFreeItemBytes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		role, part string
	}{
		{"user", "input_text"},
		{"assistant", "output_text"},
	} {
		for _, images := range [][]Image{nil, {}, {{Mime: "image/png", Data: []byte{1}}}} {
			if test.role == "user" && len(images) > 0 {
				continue
			}
			data, err := json.Marshal(Item{Kind: "message", Role: test.role, Text: "look", Images: images})
			want := `{"content":[{"text":"look","type":"` + test.part + `"}],"role":"` + test.role + `","type":"message"}`
			if err != nil || string(data) != want {
				t.Fatalf("role=%s item=%s error=%v", test.role, data, err)
			}
		}
	}
}

func TestImageDataURLInvalid(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"", "https://example.test/a.png", "data:;base64,AQID", "data:image/png,AQID", "data:image/png;base64,!"} {
		data, err := json.Marshal(map[string]any{"type": "message", "role": "user", "content": []any{
			map[string]string{"type": "input_image", "image_url": url},
		}})
		if err != nil {
			t.Fatal(err)
		}
		var item Item
		if err := json.Unmarshal(data, &item); err == nil {
			t.Fatalf("accepted image URL %q", url)
		}
	}
}

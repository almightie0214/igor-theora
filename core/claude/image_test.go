package claude

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestEncodeImages(t *testing.T) {
	t.Parallel()
	data, err := Options(nil).Encode(codex.Request{Model: "claude", Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "look", Images: []codex.Image{
			{Mime: "image/png", Data: []byte{1, 2, 3}},
			{Mime: "image/jpeg", Data: []byte{0, 255}},
		}},
		{Kind: "message", Role: "user", Text: "# Checkpoint\n\nstate"},
		{Kind: "message", Role: "assistant", Text: "answer", Images: []codex.Image{{Mime: "image/png", Data: []byte{1}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := jsonValue(t, data).(map[string]any)
	want := jsonValue(t, []byte(`[
		{"role":"user","content":[
			{"type":"text","text":"look"},
			{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}},
			{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"AP8="},"cache_control":{"type":"ephemeral","ttl":"1h"}},
			{"type":"text","text":"# Checkpoint\n\nstate"}
		]},
		{"role":"assistant","content":[{"type":"text","text":"answer","cache_control":{"type":"ephemeral","ttl":"1h"}}]}
	]`))
	if !reflect.DeepEqual(body["messages"], want) {
		t.Fatalf("messages=%s", data)
	}
}

func TestEncodeImageFreeBytes(t *testing.T) {
	t.Parallel()
	want := `{"max_tokens":64000,"messages":[{"role":"user","content":[{"cache_control":{"ttl":"1h","type":"ephemeral"},"text":"look","type":"text"}]}],"model":"claude","stream":true,"system":[{"text":"You are Claude Code, Anthropic's official CLI for Claude.","type":"text"}],"thinking":{"display":"summarized","type":"adaptive"},"tools":[]}`
	for _, images := range [][]codex.Image{nil, {}} {
		data, err := Options(nil).Encode(codex.Request{Model: "claude", Items: []codex.Item{
			{Kind: "message", Role: "user", Text: "look", Images: images},
		}})
		if err != nil || string(data) != want {
			t.Fatalf("request=%s error=%v", data, err)
		}
	}
}

func TestEncodeImageLastCacheBlock(t *testing.T) {
	t.Parallel()
	for _, checkpoint := range []bool{false, true} {
		items := []codex.Item{
			{Kind: "message", Role: "user", Text: "look", Images: []codex.Image{{Mime: "image/png", Data: []byte{1, 2, 3}}}},
		}
		suffix := ""
		if checkpoint {
			items = append(items, codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\n\nstate"})
			suffix = `,{"type":"text","text":"# Checkpoint\n\nstate","cache_control":{"type":"ephemeral","ttl":"1h"}}`
		}
		data, err := Options(nil).Encode(codex.Request{Items: items})
		if err != nil {
			t.Fatal(err)
		}
		body := jsonValue(t, data).(map[string]any)
		want := jsonValue(t, []byte(`[{"role":"user","content":[
			{"type":"text","text":"look"},
			{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"},"cache_control":{"type":"ephemeral","ttl":"1h"}}`+suffix+`
		]}]`))
		if !reflect.DeepEqual(body["messages"], want) {
			t.Fatalf("checkpoint=%t messages=%s", checkpoint, data)
		}
	}
}

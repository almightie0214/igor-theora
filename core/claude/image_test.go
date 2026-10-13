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
		{Kind: "message", Role: "user", Text: "continue"},
		{Kind: "message", Role: "assistant", Text: "answer", Images: []codex.Image{{Mime: "image/png", Data: []byte{1}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := jsonValue(t, data).(map[string]any)
	want := jsonValue(t, []byte(`[
		{"role":"user","content":[
			{"type":"text","text":"look","cache_control":{"type":"ephemeral","ttl":"1h"}},
			{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}},
			{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"AP8="}},
			{"type":"text","text":"continue"}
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
	data, err := Options(nil).Encode(codex.Request{Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "look", Images: []codex.Image{{Mime: "image/png", Data: []byte{1, 2, 3}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := jsonValue(t, data).(map[string]any)
	want := jsonValue(t, []byte(`[{"role":"user","content":[
		{"type":"text","text":"look","cache_control":{"type":"ephemeral","ttl":"1h"}},
		{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"},"cache_control":{"type":"ephemeral","ttl":"1h"}}
	]}]`))
	if !reflect.DeepEqual(body["messages"], want) {
		t.Fatalf("messages=%s", data)
	}
}

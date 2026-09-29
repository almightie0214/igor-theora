package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPrivateReplayRejectsInventedSourcePositions(t *testing.T) {
	s, c, result := privateReplayFixture(t)
	first, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, result.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	source := first.Invocation.Request.ID
	fake := InvocationContent{ID: source + "/item/4", Kind: "text", Role: "assistant", Text: "invented source position"}
	for i, item := range c.Request.Content {
		if item.ID == first.Invocation.Result.Content[0].ID {
			tail := append([]InvocationContent{fake}, c.Request.Content[i:]...)
			c.Request.Content = append(c.Request.Content[:i:i], tail...)
			break
		}
	}
	material, err := s.resolvePrivateReplay(context.Background(), c)
	defer clearPrivateReplay(material)
	if err == nil {
		t.Fatal("owner accepted invented source output position before original Tool history")
	}
}

func TestPrivateReplayRejectsInventedNativeIdentities(t *testing.T) {
	s, c, _ := privateReplayFixture(t)
	for _, mode := range []string{"call", "item", "both"} {
		t.Run(mode, func(t *testing.T) {
			raw, _ := json.Marshal(c)
			var bad CodexDispatchCommand
			if err := json.Unmarshal(raw, &bad); err != nil {
				t.Fatal(err)
			}
			if mode != "item" {
				bad.Mappings[0].NativeCall = "invented-native-call"
			}
			if mode != "call" {
				bad.Mappings[0].NativeItem = "invented-native-item"
			}
			material, err := s.resolvePrivateReplay(context.Background(), bad)
			defer clearPrivateReplay(material)
			if err == nil {
				t.Fatal("owner accepted native IDs absent from source response")
			}
		})
	}
}

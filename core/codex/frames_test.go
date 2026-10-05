package codex

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestFrames(t *testing.T) {
	input := ": ping\r\n\r\nevent: custom\r\ndata: first\r\ndata:  second\r\nignored: value\r\n\r\nevent: stop\r\ndata: done\r\n\r\nevent: after\ndata: ignored\n\n"
	var got [][2]string
	err := Frames(strings.NewReader(input), func(event, data string) (bool, error) {
		got = append(got, [2]string{event, data})
		return event == "stop", nil
	})
	want := [][2]string{{"custom", "first\n second"}, {"stop", "done"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("frames %v error %v", got, err)
	}
}

func TestFramesFailure(t *testing.T) {
	callbackErr := errors.New("callback failed")
	err := Frames(strings.NewReader("event: custom\ndata: payload\n\n"), func(string, string) (bool, error) {
		return false, callbackErr
	})
	if !errors.Is(err, callbackErr) {
		t.Fatal(err)
	}
	for _, input := range []string{"", "event: custom\ndata: payload", "event: custom\ndata: payload\n\n"} {
		err := Frames(strings.NewReader(input), func(string, string) (bool, error) { return false, nil })
		if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("%q: %v", input, err)
		}
	}
	err = Frames(frameErrorReader{}, func(string, string) (bool, error) { return true, nil })
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal(err)
	}
}

type frameErrorReader struct{}

func (frameErrorReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

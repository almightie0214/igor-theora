package graph

import (
	"math"
	"testing"
)

func TestDraftID(t *testing.T) {
	for _, tc := range []struct {
		seq  int64
		want string
	}{
		{-1, ""},
		{0, ""},
		{1, "D-1"},
		{42, "D-42"},
		{math.MaxInt64, "D-9223372036854775807"},
	} {
		if got := DraftID(tc.seq); got != tc.want {
			t.Errorf("DraftID(%d) = %q, want %q", tc.seq, got, tc.want)
		}
	}
	for _, tc := range []struct {
		id   string
		want int64
		ok   bool
	}{
		{"D-1", 1, true},
		{"D-10", 10, true},
		{"D-9223372036854775807", math.MaxInt64, true},
		{"", 0, false},
		{"D-", 0, false},
		{"D-0", 0, false},
		{"D-01", 0, false},
		{"D--1", 0, false},
		{"D-+1", 0, false},
		{"D-1a", 0, false},
		{"D-1 ", 0, false},
		{" D-1", 0, false},
		{"d-1", 0, false},
		{"G-1", 0, false},
		{"T-1", 0, false},
		{"draft", 0, false},
		{"D-9223372036854775808", 0, false},
	} {
		got, ok := ParseDraftID(tc.id)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseDraftID(%q) = (%d, %v), want (%d, %v)", tc.id, got, ok, tc.want, tc.ok)
		}
	}
}

package studio

import (
	"bytes"
	"errors"
	"testing"
)

func TestCodexLocalReserveAbsentPercentAndExactBoundary(t *testing.T) {
	r, m := capacityFixture()
	m.Context.EffectiveInputPercent = nil
	r.LocalReserveTokens = 16000
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	o, err := measureCodexCapacity(r, w, m)
	if err != nil || o.ReserveSource != "local_crew_policy" || o.ReserveTokens != 16000 || m.Context.EffectiveInputPercent != nil {
		t.Fatal(o, err)
	}
	window := int64(o.EstimatedInputTokens + o.ReserveTokens)
	m.Context.Window = &window
	if _, err = measureCodexCapacity(r, w, m); err != nil {
		t.Fatal("exact fit", err)
	}
	window--
	if _, err = measureCodexCapacity(r, w, m); !errors.Is(err, ErrContextCapacity) {
		t.Fatal("overflow", err)
	}
	r.LocalReserveTokens++
	next, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil || next.CommonDigest == w.CommonDigest || next.WireDigest != w.WireDigest || !bytes.Equal(w.Body, next.Body) {
		t.Fatal("local policy/wire identity", err)
	}
}

func TestCodexLocalReserveUnsupportedBoundaries(t *testing.T) {
	for _, mode := range []string{"unset", "window", "overflow", "missing-window", "private", "hard-output", "money", "foreign-protocol"} {
		t.Run(mode, func(t *testing.T) {
			r, m := capacityFixture()
			r.LocalReserveTokens = 16000
			m.Context.EffectiveInputPercent = nil
			switch mode {
			case "unset":
				r.LocalReserveTokens = 0
			case "window":
				r.LocalReserveTokens = uint64(*m.Context.Window)
			case "overflow":
				r.LocalReserveTokens = ^uint64(0)
			case "missing-window":
				m.Context.Window = nil
			case "private":
				r.Private = []InvocationPrivateRef{{Scope: r.Scope, Reference: "private"}}
			case "hard-output":
				n := uint64(1)
				r.Budget.MaxOutputTokens = &n
			case "money":
				n := uint64(1)
				r.Budget.MonetaryCap = &n
			case "foreign-protocol":
				r.Scope.Protocol = "unsupported"
			}
			w, err := EncodeCodexInvocation(r, nil, nil)
			if err == nil {
				_, err = measureCodexCapacity(r, w, m)
			}
			if err == nil {
				t.Fatal("unsupported combination admitted")
			}
		})
	}
}

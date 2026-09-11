package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestCodexSystemReserveBoundaries(t *testing.T) {
	for _, tc := range []struct{ window, reserve int64 }{{2, 1}, {7, 1}, {8, 1}, {9, 2}, {4096, 512}, {127999, 16000}, {128000, 16000}, {128001, 16000}, {1 << 31, 16000}} {
		usable, source, err := codexUsableContext(tc.window)
		if err != nil || usable != tc.window-tc.reserve || source != "system_window_eighth_capped_16000" {
			t.Fatal(tc, usable, source, err)
		}
	}
	for _, window := range []int64{-1, 0, 1, 1<<31 + 1, 1 << 62} {
		if _, _, err := codexUsableContext(window); !errors.Is(err, ErrUnavailable) {
			t.Fatal(window, err)
		}
	}
}

func TestCodexSystemReserveExactFitAndObservationChange(t *testing.T) {
	r, m := capacityFixture()
	m.Context.EffectiveInputPercent = nil
	w, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	o, err := measureCodexCapacity(r, w, m)
	if err != nil || o.ReserveTokens != 16000 {
		t.Fatal(o, err)
	}
	// For usable=floor(7*window/8), this is the smallest fitting window.
	window := int64((o.EstimatedInputTokens*8 + 6) / 7)
	m.Context.Window = &window
	fit, err := measureCodexCapacity(r, w, m)
	if err != nil || fit.EstimatedInputTokens+fit.ReserveTokens != fit.ContextTokens {
		t.Fatal(fit, err)
	}
	window--
	exceeded, err := measureCodexCapacity(r, w, m)
	if !errors.Is(err, ErrContextCapacity) || exceeded.ContextTokens != int(window) {
		t.Fatal(exceeded, err)
	}
	// Measurement never modifies request/wire or fabricates provider metadata.
	next, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil || next.CommonDigest != w.CommonDigest || !bytes.Equal(next.Body, w.Body) || m.Context.EffectiveInputPercent != nil {
		t.Fatal(err)
	}
}

func TestCodexSystemReserveMissingAndInvalidObservation(t *testing.T) {
	for _, mode := range []string{"no-context", "no-window", "zero", "too-large", "max-only", "inconsistent"} {
		t.Run(mode, func(t *testing.T) {
			r, m := capacityFixture()
			switch mode {
			case "no-context":
				m.Context = nil
			case "no-window":
				m.Context.Window = nil
			case "zero":
				*m.Context.Window = 0
			case "too-large":
				*m.Context.Window = 1<<31 + 1
			case "max-only":
				m.Context.MaxWindow = m.Context.Window
				m.Context.Window = nil
			case "inconsistent":
				n := int64(100)
				m.Context.MaxWindow = &n
			}
			w, err := EncodeCodexInvocation(r, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			o, err := measureCodexCapacity(r, w, m)
			if mode == "max-only" {
				if err != nil || o.ReserveTokens != 16000 {
					t.Fatal(o, err)
				}
				return
			}
			if !errors.Is(err, ErrUnavailable) {
				t.Fatal(o, err)
			}
		})
	}
}

func TestExecutionRouteRejectsUnknownSnapshotFields(t *testing.T) {
	var r admittedRoute
	if err := json.Unmarshal([]byte(`{"Provider":"openai","LocalReserveTokens":16000}`), &r); err == nil {
		t.Fatal("unknown route field accepted")
	}
	if err := json.Unmarshal([]byte(`{"Provider":"openai","Role":"implementer"}`), &r); err != nil {
		t.Fatal(err)
	}
}

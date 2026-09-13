package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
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
	for _, mode := range []string{"no-context", "no-window", "zero", "too-large", "max-only", "inconsistent", "zero-max", "too-large-max"} {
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
			case "zero-max":
				n := int64(0)
				m.Context.MaxWindow = &n
			case "too-large-max":
				n := int64(1<<31 + 1)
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

func TestCodexMaximumContextAdmitsBeyondDefault(t *testing.T) {
	r, model := capacityFixture()
	window, maximum := int64(272000), int64(872000)
	model.Context.Window, model.Context.MaxWindow = &window, &maximum
	r.Content = []InvocationContent{{ID: "large-input", Kind: "text", Role: "user", Text: strings.Repeat("a", 600000)}}
	wire, err := EncodeCodexInvocation(r, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := measureCodexCapacity(r, wire, model)
	if err != nil || observation.ContextTokens != 872000 || observation.ReserveTokens != 16000 || observation.EstimatedInputTokens <= 256000 {
		t.Fatal("maximum window was not used", observation, err)
	}
	if window != 272000 || maximum != 872000 {
		t.Fatal("provider observation was rewritten")
	}
	model.Context.MaxWindow = nil
	observation, err = measureCodexCapacity(r, wire, model)
	if !errors.Is(err, ErrContextCapacity) || observation.ContextTokens != 272000 {
		t.Fatal("missing maximum must retain the observed default", observation, err)
	}
}

func TestCodexMaximumContextRejectsOtherProviderOrProtocol(t *testing.T) {
	for _, scope := range []InvocationScope{{Provider: "other", Protocol: CodexProtocol}, {Provider: "openai", Protocol: "other"}} {
		r, model := capacityFixture()
		r.Scope.Provider, r.Scope.Protocol = scope.Provider, scope.Protocol
		if _, err := measureCodexCapacity(r, CodexEncodedInvocation{}, model); !errors.Is(err, ErrUnavailable) {
			t.Fatal("Codex context policy applied to another provider or protocol", scope, err)
		}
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

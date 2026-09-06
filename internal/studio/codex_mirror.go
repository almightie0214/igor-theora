package studio

type codexMirrorState struct{ added, done, partDone bool }

// Known content mirrors are checked, not a blanket unknown-event allowlist.
func (s *codexDecodeState) checkMirror(e codexEvent) error {
	if !s.matchesActive(e) || e.ItemID != s.active.ID {
		return ErrConflict
	}
	if e.Type == "response.function_call_arguments.done" {
		if s.active.Type != "function_call" || e.Arguments != s.partial || s.mirror.done {
			return ErrConflict
		}
		s.mirror.done = true
		return nil
	}
	if s.active.Type != "message" || e.ContentIndex == nil || *e.ContentIndex != 0 {
		return ErrUnavailable
	}
	return s.checkTextMirror(e)
}
func (s *codexDecodeState) advanceTextMirror(kind string) error {
	switch kind {
	case "response.content_part.added":
		if s.mirror.added || s.mirror.done {
			return ErrConflict
		}
		s.mirror.added = true
	case "response.output_text.done":
		if s.mirror.done {
			return ErrConflict
		}
		s.mirror.done = true
	case "response.content_part.done":
		if !s.mirror.added || !s.mirror.done || s.mirror.partDone {
			return ErrConflict
		}
		s.mirror.partDone = true
	default:
		return ErrUnavailable
	}
	return nil
}
func (s *codexDecodeState) checkTextMirror(e codexEvent) error {
	if err := s.advanceTextMirror(e.Type); err != nil {
		return err
	}
	switch e.Type {
	case "response.output_text.done":
		if e.Text != s.partial {
			return ErrConflict
		}
	case "response.content_part.added":
		if e.Part.Type != "output_text" || e.Part.Text != "" || s.hasDelta {
			return ErrConflict
		}
	case "response.content_part.done":
		if e.Part.Type != "output_text" || e.Part.Text != s.partial {
			return ErrConflict
		}
	default:
		return ErrUnavailable
	}
	return nil
}

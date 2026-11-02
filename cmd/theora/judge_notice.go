package main

import (
	"math"
	"time"
)

type jevWarning struct {
	Month string  `json:"month"`
	Total float64 `json:"total"`
	Cap   float64 `json:"cap"`
}

func (w jevWarning) valid() bool {
	_, err := time.Parse("2006-01", w.Month)
	return err == nil && w.Total >= 0 && !math.IsInf(w.Total, 0) && w.Cap > 0 && !math.IsInf(w.Cap, 0)
}

func (s *consoleSignals) judgeWarning(w jevWarning) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.commits == nil {
		return
	}
	s.commits.jev = &w
	select {
	case s.commits.wake <- struct{}{}:
	default:
	}
}

func judgeNotices(at time.Time, total, capUSD float64) []pushNotice {
	if capUSD <= 0 || total < capUSD*0.9 {
		return nil
	}
	return []pushNotice{{Key: "jev-warning:" + at.UTC().Format("2006-01")}}
}

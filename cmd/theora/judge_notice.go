package main

import (
	"fmt"
	"math"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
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
	language := lang.Current()
	return []pushNotice{{Key: "jev-warning:" + at.UTC().Format("2006-01"), Title: lang.Text(language, "Jev 사용량 알림"),
		Body: fmt.Sprintf(lang.Text(language, "PC 전체 UTC 월 추정 비용이 월 상한의 90%%에 도달했습니다 (%s / %s)"), judgeCostText(total), judgeCostText(capUSD)), URL: "/settings"}}
}

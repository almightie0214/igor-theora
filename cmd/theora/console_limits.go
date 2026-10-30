package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleLimitsWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/settings/limits", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
		return c.limits(data, target)
	})}
}

func (c *consoleControl) limits(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		MaxParallel       int             `json:"max_parallel_tasks"`
		CompactionPercent int             `json:"compaction_percent"`
		RunIdleTimeout    *string         `json:"run_idle_timeout"`
		HumanWait         *string         `json:"human_wait"`
		MaxFixRounds      json.RawMessage `json:"max_fix_rounds"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.MaxParallel < 1 || input.MaxParallel > 16 {
		return nil, 400, errors.New("max_parallel_tasks must be an integer from 1 to 16")
	}
	if input.CompactionPercent < 50 || input.CompactionPercent > 95 {
		return nil, 400, errors.New("compaction_percent must be an integer from 50 to 95")
	}
	maxFixRounds, err := consoleFixRounds(input.MaxFixRounds)
	if err != nil {
		return nil, 400, err
	}
	idle := ""
	if input.RunIdleTimeout != nil {
		idle = *input.RunIdleTimeout
	}
	if duration, err := time.ParseDuration(idle); err != nil || duration <= 0 {
		return nil, 400, errors.New(lang.Text(lang.Current(), "명령 무출력 한도는 0보다 큰 시간이어야 합니다. 예: 30m"))
	}
	humanWait := ""
	if input.HumanWait != nil {
		humanWait = *input.HumanWait
	}
	if duration, err := time.ParseDuration(humanWait); err != nil || duration <= 0 {
		return nil, 400, errors.New(lang.Text(lang.Current(), "답변 대기 제한 시간은 0보다 큰 시간이어야 합니다. 예: 20m"))
	}
	if err := config.SaveLimits(settingsPath(), input.MaxParallel, input.CompactionPercent, idle, humanWait, maxFixRounds); err != nil {
		return nil, 500, err
	}
	c.wakeEngine(c.home, target.Wake)
	cfg, err := config.Load(projectConfigPath(c.home))
	if err != nil {
		return nil, 500, err
	}
	return consoleRow{"max_parallel_tasks": input.MaxParallel, "compaction_percent": input.CompactionPercent, "run_idle_timeout": idle, "human_wait": humanWait, "max_fix_rounds": cfg.Limits.MaxFixRounds}, 200, nil
}

func consoleFixRounds(data json.RawMessage) (*int, error) {
	if len(data) == 0 {
		return nil, nil
	}
	var value int
	if json.Unmarshal(data, &value) != nil || value <= 0 {
		return nil, errors.New(lang.Text(lang.Current(), "수정 round 수는 양의 정수여야 합니다."))
	}
	return &value, nil
}

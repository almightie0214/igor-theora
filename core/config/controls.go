package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

type Controls struct {
	Tokens   int64  `json:"max_tokens"`
	Cost     string `json:"max_cost_usd"`
	Seconds  int64  `json:"max_seconds"`
	Landing  string `json:"landing_mode"`
	Conflict string `json:"on_check_conflict"`
}
type Price struct {
	Date   string `json:"date"`
	Input  string `json:"input"`
	Cached string `json:"cached_input"`
	Write  string `json:"cache_write"`
	Output string `json:"output"`
}
type Prices map[string]Price

var decimal = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,6})?$`)

func Micros(s string) (int64, error) {
	a, b, _ := strings.Cut(s, ".")
	if decimal.MatchString(s) {
		n, err := strconv.ParseInt(a+b+strings.Repeat("0", 6-len(b)), 10, 64)
		if err == nil {
			return n, nil
		}
	}
	return 0, lang.Errorf("달러 금액 %q은 소수 여섯 자리 이내의 음이 아닌 십진 문자열이어야 합니다", s)
}
func (c *Controls) Merge(raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return lang.Errorf("Task 통제 설정은 객체여야 합니다")
	}
	for key, value := range fields {
		switch key {
		case "max_tokens", "max_seconds", "max_cost_usd", "landing_mode", "on_check_conflict":
		default:
			return lang.Errorf("알 수 없는 Task 설정 %q", key)
		}
		if string(value) == "null" {
			return lang.Errorf("%s 값을 지정하세요", key)
		}
	}
	next := *c
	if err := json.Unmarshal(raw, &next); err != nil {
		return lang.Errorf("Task 설정 형식 오류: %w", err)
	}
	if next.Tokens < 0 || next.Seconds < 0 || next.Seconds > math.MaxInt64/int64(time.Second) {
		return lang.Errorf("토큰 또는 실행 시간 상한이 범위를 벗어났습니다")
	}
	for _, mode := range []string{next.Landing, next.Conflict} {
		if mode != "auto" && mode != "review" {
			return lang.Errorf("반영 방식은 auto 또는 review만 가능합니다")
		}
	}
	if _, err := Micros(next.Cost); err != nil {
		return err
	}
	*c = next
	return nil
}
func TaskSettings(home string) (Controls, Prices, error) {
	var file struct {
		Defaults json.RawMessage `json:"task_defaults"`
		Prices   json.RawMessage `json:"task_prices"`
	}
	c := Controls{Cost: "0", Landing: "auto", Conflict: "auto"}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &file, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return c, nil, err
	}
	if err = c.Merge(file.Defaults); err != nil {
		return c, nil, err
	}
	prices := Prices{}
	if file.Prices != nil {
		d := json.NewDecoder(bytes.NewReader(file.Prices))
		d.DisallowUnknownFields()
		if err = d.Decode(&prices); err != nil || prices == nil {
			return c, nil, lang.Errorf("task_prices 단가 형식 오류")
		}
	}
	for key, p := range prices {
		provider, model, _ := strings.Cut(key, "/")
		if _, err = time.Parse("2006-01-02", p.Date); err != nil || provider == "" || model == "" {
			return c, nil, lang.Errorf("제공자/모델 또는 기준일 오류: %s", key)
		}
		for _, s := range []string{p.Input, p.Cached, p.Write, p.Output} {
			if _, err = Micros(s); err != nil {
				return c, nil, err
			}
		}
	}
	return c, prices, nil
}

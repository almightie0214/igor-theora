package config

import (
	"fmt"
	"math"
	"net/url"
	"strings"
)

type Judge struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	URL      string `json:"url,omitempty"`
	// USDPerMillionInput is nil when omitted; an explicit 0 prices a free server.
	USDPerMillionInput *float64 `json:"usd_per_million_input,omitempty"`
	// MonthlyUSDCap 0 or omitted means no cap.
	MonthlyUSDCap float64 `json:"monthly_usd_cap,omitempty"`
}

// DefaultJudgeUSDPerMillionInput is the 2026-10 published Jev input price.
const DefaultJudgeUSDPerMillionInput = 0.042

// Cost estimates judge spend from input tokens only; output is free. A nil
// judge uses the default price so recorded usage stays priced after opt-out.
func (j *Judge) Cost(inputTokens int64) float64 {
	price := DefaultJudgeUSDPerMillionInput
	if j != nil && j.USDPerMillionInput != nil {
		price = *j.USDPerMillionInput
	}
	return float64(inputTokens) * price / 1000000
}

// Capped reports whether a configured monthly cap is reached by this month's input.
func (j *Judge) Capped(monthInputTokens int64) bool {
	return j != nil && j.MonthlyUSDCap > 0 && j.Cost(monthInputTokens) >= j.MonthlyUSDCap
}

func validateModelSettings(c Config) error {
	if err := validateJudge(c.Judge); err != nil {
		return err
	}
	return validateShownModels(c.Models.Shown)
}

func validateJudge(j *Judge) error {
	if j == nil {
		return nil
	}
	if j.Provider != "typesafe" {
		return fmt.Errorf("judge.provider must be typesafe")
	}
	if strings.TrimSpace(j.Model) == "" {
		return fmt.Errorf("judge.model must not be empty")
	}
	if err := validateJudgePrices(j); err != nil {
		return err
	}
	if j.URL == "" {
		return nil
	}
	u, err := url.Parse(j.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("judge.url must be an absolute http or https URL without credentials or fragment")
	}
	return nil
}

func validateJudgePrices(j *Judge) error {
	if p := j.USDPerMillionInput; p != nil && (math.IsNaN(*p) || math.IsInf(*p, 0) || *p < 0) {
		return fmt.Errorf("judge.usd_per_million_input must be a finite number >= 0")
	}
	if math.IsNaN(j.MonthlyUSDCap) || math.IsInf(j.MonthlyUSDCap, 0) || j.MonthlyUSDCap < 0 {
		return fmt.Errorf("judge.monthly_usd_cap must be a finite number >= 0")
	}
	return nil
}

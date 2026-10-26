package config

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
)

type Judge struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	URL      string `json:"url,omitempty"`
	// A pointer distinguishes the default price from an explicitly free server.
	USDPerMillionInput *float64 `json:"usd_per_million_input,omitempty"`
	MonthlyUSDCap      float64  `json:"monthly_usd_cap,omitempty"`
}

const DefaultJudgeUSDPerMillionInput = 0.042

// Output is free; keep recorded usage priced even after the judge is disabled.
func (j *Judge) Cost(inputTokens int64) float64 {
	price := DefaultJudgeUSDPerMillionInput
	if j != nil && j.USDPerMillionInput != nil {
		price = *j.USDPerMillionInput
	}
	return float64(inputTokens) * price / 1000000
}

func (j *Judge) Capped(monthInputTokens int64) bool {
	return j != nil && j.IsJev() && j.MonthlyUSDCap > 0 && j.Cost(monthInputTokens) >= j.MonthlyUSDCap
}

func (j *Judge) IsJev() bool {
	return j == nil || j.Provider == "typesafe" && j.URL == ""
}

func (j *Judge) ModelID() string {
	if j == nil {
		return "typesafe:jev-preview"
	}
	prefix := j.Provider
	if prefix == "typesafe" && j.URL != "" {
		prefix = "local"
	}
	return prefix + ":" + j.Model
}

func SaveJudge(path string, judge Judge, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	if err := validateJudge(&judge); err != nil {
		return "", err
	}
	fields, err := configFields(data)
	if err != nil {
		return "", err
	}
	values := make(map[string]json.RawMessage)
	if raw := fields["judge"]; raw != nil {
		if err := json.Unmarshal(raw, &values); err != nil {
			return "", err
		}
	}
	if values == nil {
		values = make(map[string]json.RawMessage)
	}
	for key, value := range map[string]string{"provider": judge.Provider, "model": judge.Model, "url": judge.URL} {
		values[key], _ = json.Marshal(value)
	}
	if judge.URL == "" {
		delete(values, "url")
	}
	fields["judge"] = rawConfig(values)
	return writeConfig(path, rawConfig(fields))
}

func validateModelSettings(c Config) error {
	if err := validateJudge(c.Judge); err != nil {
		return err
	}
	return c.Models.validate()
}

func validateJudge(j *Judge) error {
	if j == nil {
		return nil
	}
	if j.Provider != "typesafe" && !slices.Contains(Providers, j.Provider) {
		return fmt.Errorf("judge.provider must be typesafe or one of %s", strings.Join(Providers, ", "))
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
	if j.Provider != "typesafe" {
		return fmt.Errorf("judge.url is only allowed for typesafe")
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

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
	MonthlyUSDCap      float64  `json:"monthly_usd_cap"`
}

const DefaultJudgeUSDPerMillionInput = 0.042
const DefaultJudgeMonthlyUSDCap = 5

// Output is free; keep recorded usage priced even after the judge is disabled.
func (j *Judge) Cost(inputTokens int64) float64 {
	price := DefaultJudgeUSDPerMillionInput
	if j != nil && j.USDPerMillionInput != nil {
		price = *j.USDPerMillionInput
	}
	return float64(inputTokens) * price / 1000000
}

func (j *Judge) Capped(monthInputTokens int64) bool {
	capUSD := float64(DefaultJudgeMonthlyUSDCap)
	if j != nil {
		capUSD = j.MonthlyUSDCap
	}
	return j.IsJev() && capUSD > 0 && j.Cost(monthInputTokens) >= capUSD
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

func SaveJudge(path string, judge Judge, revision string) (string, bool, error) {
	return saveJudge(path, judge, revision, writeConfig)
}

func saveJudge(path string, judge Judge, revision string, write func(string, []byte) (string, error)) (string, bool, error) {
	if err := validateJudge(&judge); err != nil {
		return "", false, err
	}
	changes := map[string]json.RawMessage{"url": nil}
	var err error
	for key, value := range map[string]string{"provider": judge.Provider, "model": judge.Model, "url": judge.URL} {
		if key == "url" && value == "" {
			continue
		}
		changes[key], err = json.Marshal(value)
		if err != nil {
			return "", false, err
		}
	}
	return saveJudgeMembers(path, revision, changes, write)
}

func SaveJudgeCap(path string, capUSD float64, revision string) (string, bool, error) {
	if err := validateJudgePrices(&Judge{MonthlyUSDCap: capUSD}); err != nil {
		return "", false, err
	}
	raw, err := json.Marshal(capUSD)
	if err != nil {
		return "", false, err
	}
	return saveJudgeMembers(path, revision, map[string]json.RawMessage{"monthly_usd_cap": raw}, writeConfig)
}

func saveJudgeMembers(path, revision string, changes map[string]json.RawMessage, write func(string, []byte) (string, error)) (string, bool, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return "", false, err
	}
	if rolesRevision(data) != revision {
		return "", false, ErrConfigChanged
	}
	fields, err := configFields(data)
	if err != nil {
		return "", false, err
	}
	// An explicit judge object needs its selection; omitted objects use defaults.
	if fields["judge"] == nil {
		fields["judge"] = json.RawMessage(`{"provider":"typesafe","model":"jev-preview"}`)
	}
	fields["judge"], err = replaceConfigMembers(fields["judge"], changes)
	if err != nil {
		return "", false, err
	}
	candidate := rawConfig(fields)
	next, err := Parse(path, candidate)
	if err != nil {
		return "", false, err
	}
	before, priorErr := Parse(path, data)
	changed := priorErr != nil || !sameJudge(before.Judge, next.Judge)
	revision, err = write(path, candidate)
	if err != nil {
		return "", false, err
	}
	return revision, changed, nil
}

func sameJudge(a, b *Judge) bool {
	if a == nil || b == nil {
		return a.IsJev() && b.IsJev() && a.ModelID() == b.ModelID()
	}
	return a.Provider == b.Provider && a.Model == b.Model && a.URL == b.URL && a.MonthlyUSDCap == b.MonthlyUSDCap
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
	if slices.Contains(CLIProviders, j.Provider) {
		return fmt.Errorf("judge.provider does not support CLI providers")
	}
	if j.Provider != "typesafe" && j.Provider != "google" && !slices.Contains(Providers, j.Provider) {
		return fmt.Errorf("judge.provider must be typesafe, google or one of %s", strings.Join(Providers, ", "))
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
	return validateServiceURL("judge.url", j.URL)
}

func validateServiceURL(key, value string) error {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("%s must be an absolute http or https URL without credentials or fragment", key)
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

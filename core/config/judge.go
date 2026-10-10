package config

import (
	"fmt"
	"net/url"
	"strings"
)

type Judge struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	URL      string `json:"url,omitempty"`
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
	if j.URL == "" {
		return nil
	}
	u, err := url.Parse(j.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("judge.url must be an absolute http or https URL without credentials or fragment")
	}
	return nil
}

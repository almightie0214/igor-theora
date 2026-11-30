package config

import (
	"fmt"
	"strings"
)

type Retrieval struct {
	Method   string `json:"method"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	URL      string `json:"url,omitempty"`
}

func validateRetrieval(r *Retrieval) error {
	if r == nil {
		return nil
	}
	if r.Method != "decision" && r.Method != "embedding" {
		return fmt.Errorf("retrieval.method must be decision or embedding")
	}
	if r.URL != "" && r.Provider != "local" {
		return fmt.Errorf("retrieval.url is only allowed for local")
	}
	switch r.Provider {
	case "":
		if r.Method == "embedding" {
			return fmt.Errorf("retrieval.provider is required for embedding")
		}
	case "gemini":
		if r.Model == "" {
			r.Model = "gemini-embedding-001"
		}
		if strings.TrimSpace(r.Model) == "" {
			return fmt.Errorf("retrieval.model must not be empty")
		}
	case "local":
		if strings.TrimSpace(r.Model) == "" {
			return fmt.Errorf("retrieval.model is required for local")
		}
		return validateServiceURL("retrieval.url", r.URL)
	default:
		return fmt.Errorf("retrieval.provider must be gemini or local")
	}
	return nil
}

func SaveRetrieval(path string, retrieval Retrieval, revision string) (string, bool, error) {
	if err := validateRetrieval(&retrieval); err != nil {
		return "", false, err
	}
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
	changes, err := memberChanges(map[string]any{"method": retrieval.Method, "provider": retrieval.Provider, "model": retrieval.Model, "url": retrieval.URL})
	if err != nil {
		return "", false, err
	}
	fields["retrieval"], err = replaceConfigMembers(fields["retrieval"], changes)
	if err != nil {
		return "", false, err
	}
	candidate := rawConfig(fields)
	next, err := Parse(path, candidate)
	if err != nil {
		return "", false, err
	}
	before, priorErr := Parse(path, data)
	changed := priorErr != nil || before.Retrieval == nil || *before.Retrieval != *next.Retrieval
	revision, err = writeConfig(path, candidate)
	if err != nil {
		return "", false, err
	}
	return revision, changed, nil
}

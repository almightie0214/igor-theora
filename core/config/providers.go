package config

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The base includes the API version and any reverse proxy prefix, not the operation.
type CustomProvider struct {
	ID      string   `json:"id"`
	BaseURL string   `json:"base_url,omitempty"`
	Format  string   `json:"format,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	// ContextWindow is for the models whose size the server does not tell.
	ContextWindow int `json:"context_window,omitempty"`
}

type ProviderSettings struct {
	Custom []CustomProvider `json:"custom_providers"`
}

var customID = regexp.MustCompile(`^(custom|acp):[a-z0-9][a-z0-9_-]{0,63}$`)

func (s ProviderSettings) Validate() error {
	if s.Custom == nil {
		return lang.Errorf("custom_providers 목록이 필요합니다")
	}
	seen := map[string]bool{}
	for i, p := range s.Custom {
		if !customID.MatchString(p.ID) || seen[p.ID] {
			return lang.Errorf("%d번째 사용자 지정 ID가 올바르지 않거나 중복됩니다 (custom: 또는 acp: 뒤 영문 소문자·숫자로 시작, -와 _ 포함 최대 64자)", i+1)
		}
		seen[p.ID] = true
		if err := p.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (p CustomProvider) validate() error {
	if strings.HasPrefix(p.ID, "acp:") {
		if strings.TrimSpace(p.Command) == "" || strings.ContainsAny(p.Command, "\x00\r\n") || p.BaseURL != "" || p.Format != "" || p.ContextWindow != 0 || (!filepath.IsAbs(p.Command) && strings.ContainsAny(p.Command, `/\`)) {
			return lang.Errorf("%s: ACP 실행 파일 이름 또는 절대 경로가 필요합니다", p.ID)
		}
		for _, arg := range p.Args {
			if strings.ContainsRune(arg, 0) {
				return lang.Errorf("%s: 잘못된 ACP 인자", p.ID)
			}
		}
		return nil
	}
	return p.validateAPI()
}

func (p CustomProvider) validateAPI() error {
	if p.Command != "" || p.Args != nil {
		return lang.Errorf("%s: API에 실행 명령을 지정할 수 없습니다", p.ID)
	}
	base, err := url.Parse(p.BaseURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Hostname() == "" || base.User != nil || strings.ContainsAny(p.BaseURL, "?#{}\\ \t\r\n") {
		return lang.Errorf("%s: 인증 정보, 쿼리, 프래그먼트 없는 HTTP(S) 기본 주소가 필요합니다", p.ID)
	}
	switch p.Format {
	case "responses", "chat_completions", "messages", "gemini":
	default:
		return lang.Errorf("%s: 지원하지 않는 API 규격입니다", p.ID)
	}
	if p.ContextWindow < 0 {
		return lang.Errorf("%s: 한 번에 읽는 크기는 0보다 큰 토큰 수여야 합니다", p.ID)
	}
	return nil
}

func ReadProviders(home string) (ProviderSettings, error) {
	s := ProviderSettings{Custom: []CustomProvider{}}
	_, err := fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &s, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	return s, s.Validate()
}

func SaveProviders(home string, s ProviderSettings) error {
	return saveSetting(home, "custom_providers", s.Custom)
}

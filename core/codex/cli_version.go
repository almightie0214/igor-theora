package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type cliRelease struct{ repo, prefix, floor, format string }

func cliVersions() map[string]cliRelease {
	return map[string]cliRelease{"claude": {"anthropics/claude-code", "v", "2.1.292", "claude-cli/%s (external, cli)"}}
}

// CLIUserAgent formats a listed provider's UA, using its floor for an empty
// version. An empty result means the provider does not check CLI versions.
func CLIUserAgent(provider, version string) string {
	row, ok := cliVersions()[provider]
	if !ok {
		return ""
	}
	if !validCLIVersion(version) {
		version = row.floor
	}
	return fmt.Sprintf(row.format, version)
}

func validCLIVersion(version string) bool {
	return regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(version)
}

func higherCLIVersion(next, current string) bool {
	if !validCLIVersion(next) {
		return false
	}
	if !validCLIVersion(current) {
		return true
	}
	a, b := strings.Split(next, "."), strings.Split(current, ".")
	for i := range a {
		a[i], b[i] = strings.TrimLeft(a[i], "0"), strings.TrimLeft(b[i], "0")
		if len(a[i]) != len(b[i]) {
			return len(a[i]) > len(b[i])
		}
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func userAgentVersion(provider, ua string) string {
	row, ok := cliVersions()[provider]
	if !ok {
		return ""
	}
	parts := strings.Split(row.format, "%s")
	if !strings.HasPrefix(ua, parts[0]) || !strings.HasSuffix(ua, parts[1]) {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(ua, parts[0]), parts[1])
}

// LatestCLIVersion queries an unauthenticated GitHub release. The optional base
// URL is for local HTTP tests; production uses api.github.com.
func LatestCLIVersion(ctx context.Context, provider string, baseURLs ...string) (string, error) {
	row, ok := cliVersions()[provider]
	if !ok {
		return "", errors.New("provider has no CLI release")
	}
	base := "https://api.github.com"
	if len(baseURLs) > 0 {
		base = baseURLs[0]
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+row.repo+"/releases/latest", nil)
	if err != nil {
		return "", errors.New("invalid CLI release endpoint")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := newHTTPClient(10 * time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("CLI release request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("CLI release HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return "", errors.New("read CLI release failed")
	}
	if len(data) > 65536 {
		return "", errors.New("CLI release exceeds 64 KiB")
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if json.Unmarshal(data, &release) != nil || !strings.HasPrefix(release.Tag, row.prefix) {
		return "", errors.New("invalid CLI release tag")
	}
	version := strings.TrimPrefix(release.Tag, row.prefix)
	if !validCLIVersion(version) {
		return "", errors.New("invalid CLI release version")
	}
	return version, nil
}

// SetUserAgent serializes UA writes with refresh and Reload. A replaced login
// wins over this update; a disconnected file is never recreated.
func (a *Auth) SetUserAgent(value string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.APIKey != "" {
		return nil
	}
	if !validCLIVersion(userAgentVersion(a.Provider, value)) {
		return errors.New("invalid CLI user agent")
	}
	current, err := LoadAuth(a.path)
	if err != nil {
		return &ErrProviderRejected{Body: "cannot read authentication before saving user agent", Cause: err}
	}
	if current.RefreshToken != a.RefreshToken {
		return a.adopt(current)
	}
	if !higherCLIVersion(userAgentVersion(a.Provider, value), userAgentVersion(current.Provider, current.UserAgent)) {
		return a.adopt(current)
	}
	current.UserAgent = value
	if err := saveAuth(current); err != nil {
		return err
	}
	return a.adopt(current)
}

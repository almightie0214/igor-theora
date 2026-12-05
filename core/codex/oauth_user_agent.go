package codex

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Claude's OAuth API identifies the client by release version. Login retains
// the last known minimum when the release service cannot be reached.
func claudeOAuthUserAgent(ctx context.Context, releaseBase string) string {
	const floor = "2.1.292"
	version := floor
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseBase+"/repos/anthropics/claude-code/releases/latest", nil)
	if err == nil {
		req.Header.Set("Accept", "application/vnd.github+json")
		client := NewHTTPClient(10 * time.Second)
		defer client.CloseIdleConnections()
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				version = releaseVersion(resp.Body, floor)
			}
		}
	}
	return "claude-cli/" + version + " (external, cli)"
}

var versionTag = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)

func releaseVersion(body io.Reader, floor string) string {
	data, err := io.ReadAll(io.LimitReader(body, 65537))
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &release) != nil {
		return floor
	}
	parts := versionTag.FindStringSubmatch(release.Tag)
	if parts == nil {
		return floor
	}
	minimum := strings.Split(floor, ".")
	for i, part := range parts[1:] {
		a, b := strings.TrimLeft(part, "0"), strings.TrimLeft(minimum[i], "0")
		if len(a) < len(b) || len(a) == len(b) && a < b {
			return floor
		}
		if a != b {
			return release.Tag[1:]
		}
	}
	return floor
}

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
)

const codexReleaseURL = "https://registry.npmjs.org/@openai/codex/latest"

var (
	codexVersion     versionSource
	versionNumber    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	ErrClientVersion = errors.New("클라이언트 버전 조회 실패")
)

// Only callers sharing the same fetch see its failure.
type versionFetch struct {
	done    chan struct{}
	version string
	err     error
}

type versionSource struct {
	mu      sync.Mutex
	version string
	loading *versionFetch
}

var codexPlatform = sync.OnceValue(platformInfo)

func (s *versionSource) load(ctx context.Context, client *http.Client, refresh bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	if !refresh && s.version != "" {
		defer s.mu.Unlock()
		return s.version, nil
	}
	pending := s.loading
	if pending == nil {
		pending = &versionFetch{done: make(chan struct{})}
		s.loading = pending
		go s.fetchVersion(context.WithoutCancel(ctx), client, pending)
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-pending.done:
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return pending.version, pending.err
	}
}

func (s *versionSource) fetchVersion(ctx context.Context, client *http.Client, pending *versionFetch) {
	version, err := s.fetch(ctx, client)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.version = version
	} else if s.version == "" {
		pending.err = fmt.Errorf("%w (%s): %v", ErrClientVersion, codexReleaseURL, err)
	}
	pending.version = s.version
	s.loading = nil
	close(pending.done)
}

func (s *versionSource) fetch(ctx context.Context, client *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, codexReleaseURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return npmVersion(data)
}

func npmVersion(data []byte) (string, error) {
	var release struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return "", err
	}
	if !versionNumber.MatchString(release.Version) {
		return "", errors.New("version 형식 오류 (X.Y.Z)")
	}
	return release.Version, nil
}

func (c *Client) setHeaders(req *http.Request, run string) {
	if c.auth.Provider == "codex" {
		if run != "" {
			req.Header.Set("session_id", run)
		}
		req.Header.Set("User-Agent", "codex_cli_rs/"+c.version+" ("+codexPlatform()+") unknown")
	}
}

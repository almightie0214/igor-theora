package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func Login(ctx context.Context, dir, name string, in io.Reader, out io.Writer) error {
	p, ok := codex.ProviderByID(name)
	if !ok {
		return errors.New("알 수 없는 provider")
	}
	if !p.KeyOnly {
		return LoginSubscription(ctx, dir, name, nil, func(url, code string) error {
			_, err := fmt.Fprintln(out, url)
			if err == nil && code != "" {
				_, err = fmt.Fprintln(out, code)
			}
			return err
		})
	}
	if p.ServiceAccount {
		fmt.Fprintln(out, "Enter Vertex service account JSON:")
		var service json.RawMessage
		if json.NewDecoder(in).Decode(&service) != nil {
			return codex.ErrAuthFileInvalid
		}
		return RegisterKey(ctx, dir, name, "", service)
	}
	fmt.Fprintf(out, "Enter %s API key:\n", p.Name)
	key, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return RegisterKey(ctx, dir, name, key, nil)
}

var ErrEmptyKey = errors.New("API 키가 비어 있습니다")

func RegisterKey(ctx context.Context, dir, name, key string, service json.RawMessage) error {
	key = strings.TrimSpace(key)
	if key == "" && len(service) == 0 {
		return ErrEmptyKey
	}
	auth := &codex.Auth{Provider: name, APIKey: key, ServiceAccount: service}
	return register(ctx, dir, auth)
}

func LoginSubscription(ctx context.Context, dir, name string, client *http.Client, show func(url, code string) error) error {
	p, ok := codex.ProviderByID(name)
	if !ok || p.KeyOnly {
		return errors.New("구독 로그인을 지원하지 않는 provider")
	}
	var auth *codex.Auth
	var err error
	if name == "xai" {
		if client == nil {
			client = codex.NewHTTPClient(30 * time.Second)
			defer client.CloseIdleConnections()
		}
		auth, err = codex.LoginDevice(ctx, client, show)
	} else {
		config := codex.CodexLoginConfig()
		if name == "claude" {
			config = codex.ClaudeLoginConfig()
		}
		auth, err = codex.Login(ctx, codex.LoginOptions{Config: config, Client: client, Show: show})
	}
	if err != nil {
		return err
	}
	return register(ctx, dir, auth)
}

func register(ctx context.Context, dir string, auth *codex.Auth) (err error) {
	if err := auth.Validate(); err != nil {
		return err
	}
	// Keep credentials outside sandbox profile read grants.
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	provider := auth.Provider
	order, _, err := readOrder(dir)
	if err != nil {
		return err
	}
	files, highest, err := accountFiles(dir, provider, order)
	if err != nil {
		return err
	}
	keys, same := existingAccounts(files, provider, auth)
	if same != nil {
		return replace(ctx, same.path, auth)
	}
	if highest == math.MaxInt {
		return errors.New("account numbers exhausted")
	}
	ending := suffix(highest + 1)
	for _, file := range files {
		if file.name == provider+ending {
			return fmt.Errorf("%w. 기존 계정의 이름 %q을 바꾼 뒤 다시 시도하세요", ErrDuplicateName, provider+ending)
		}
	}
	base := filepath.Join(dir, provider+"-auth"+ending)
	marker, err := os.OpenFile(base+".used", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := marker.Close(); err != nil {
		return err
	}
	dest := base + ".json"
	if err := auth.Save(dest); err != nil {
		return err
	}
	order.keys[provider] = append(keys, provider+ending)
	if err := writeOrder(dir, order); err != nil {
		return errors.Join(err, os.Remove(dest))
	}
	return nil
}

// existingAccounts returns the registered keys, or the file already holding
// this account so that a new login replaces its credential in place.
func existingAccounts(files []accountFile, provider string, auth *codex.Auth) ([]string, *accountFile) {
	var keys []string
	for _, f := range files {
		other, err := codex.LoadAuth(f.path)
		if err == nil && other.Provider == provider {
			if auth.IsAPIKey() && other.IsAPIKey() && auth.KeyIdentity() == other.KeyIdentity() ||
				auth.AccountID != "" && auth.AccountID == other.AccountID || auth.Email != "" && auth.Email == other.Email {
				return nil, &f
			}
		}
		keys = append(keys, f.key)
	}
	return keys, nil
}

// replace keeps the account's number and order. It holds the refresh lock so
// an in-flight token exchange adopts the new login instead of overwriting it.
func replace(ctx context.Context, path string, auth *codex.Auth) (err error) {
	release, err := codex.LockFile(ctx, path+".lock")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	return auth.Save(path)
}

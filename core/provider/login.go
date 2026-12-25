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
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func Login(ctx context.Context, dir string, p codex.Provider, in io.Reader, out io.Writer) error {
	if p.Transport() == "cli" {
		return loginCLI(ctx, dir, p, out)
	}
	language := config.CurrentLanguage()
	if p.ServiceAccount {
		fmt.Fprintln(out, language.Say("Vertex 서비스 계정 JSON을 입력하세요:"))
		var service json.RawMessage
		if json.NewDecoder(in).Decode(&service) != nil {
			return codex.ErrAuthFileInvalid
		}
		return RegisterKey(ctx, dir, p, "", service)
	}
	fmt.Fprintln(out, p.Name, language.Say("API 키를 입력하세요:"))
	key, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return RegisterKey(ctx, dir, p, key, nil)
}

var ErrEmptyKey = lang.Errorf("API 키가 비어 있습니다")

func RegisterKey(ctx context.Context, dir string, p codex.Provider, key string, service json.RawMessage) (err error) {
	if p.Transport() == "cli" {
		return codex.ErrAuthFileInvalid
	}
	key = strings.TrimSpace(key)
	if p.KeyOnly && key == "" && len(service) == 0 {
		return ErrEmptyKey
	}
	auth := &codex.Auth{Provider: p.ID, APIKey: key, ServiceAccount: service, BaseURL: p.BaseURL, Format: p.Format}
	return register(ctx, dir, p, auth)
}

func LoginSubscription(ctx context.Context, dir, name string, device bool, client *http.Client, show func(string, string) error) error {
	if !codex.IsSubscription(name) || device && name != "codex" {
		return lang.Errorf("지원하지 않는 구독 로그인 방식입니다")
	}
	if client == nil {
		client = codex.NewHTTPClient(120 * time.Second)
		defer client.CloseIdleConnections()
	}
	opts := codex.LoginOptions{Provider: name, Client: client, Show: show, Language: config.CurrentLanguage()}
	login := codex.Login
	if device {
		login = codex.LoginDevice
	}
	auth, err := login(ctx, opts)
	if err != nil {
		return err
	}
	p, _ := codex.ProviderByID(name)
	return register(ctx, dir, p, auth)
}

func register(ctx context.Context, dir string, p codex.Provider, auth *codex.Auth) (err error) {
	if err := auth.Validate(p); err != nil {
		return err
	}
	// Keep credentials outside sandbox profile read grants.
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	return saveAccount(dir, p, auth)
}

func saveAccount(dir string, p codex.Provider, auth *codex.Auth) error {
	provider := auth.Provider
	order, err := readOrderForUpdate(dir)
	if err != nil {
		return err
	}
	files, highest, err := accountFiles(dir, p, order)
	if err != nil {
		return err
	}
	if same := existingAccount(files, p, auth); same != nil {
		return auth.Save(same.path)
	}
	if highest == math.MaxInt {
		return errors.New("account numbers exhausted")
	}
	base := credentialBase(dir, p, highest+1)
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
	err = appendAccount(dir, p, order, accountKey(provider, highest+1))
	if err == nil {
		err = writeOrder(dir, order)
	}
	if err != nil {
		return errors.Join(err, os.Remove(dest))
	}
	return nil
}

// existingAccount is the file already holding this account, so that a new login replaces its credential in place.
func existingAccount(files []accountFile, p codex.Provider, auth *codex.Auth) *accountFile {
	for _, f := range files {
		if other, err := codex.LoadAuth(f.path, p); err == nil && auth.KeyIdentity() == other.KeyIdentity() {
			return &f
		}
	}
	return nil
}

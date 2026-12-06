package provider

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

func Login(ctx context.Context, dir, name string, in io.Reader, out io.Writer) (err error) {
	provider, ok := codex.ProviderByID(name)
	if !ok {
		return fmt.Errorf("unknown API provider %q", name)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp := filepath.Join(dir, "login-"+rand.Text()+".tmp")
	defer func() {
		if rm := os.Remove(temp); rm != nil && !errors.Is(rm, os.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}()
	if err := authenticate(ctx, provider, temp, in, out); err != nil {
		return err
	}
	auth, err := codex.LoadAuth(temp)
	if err != nil {
		return err
	}
	if auth.Provider != name {
		return errors.New("login result provider mismatch")
	}
	// Serialize the duplicate check and the accounts.json read-modify-write across providers.
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	return register(ctx, dir, name, temp, auth)
}

func authenticate(ctx context.Context, p codex.Provider, path string, in io.Reader, out io.Writer) error {
	if p.KeyOnly {
		auth := &codex.Auth{Provider: p.ID}
		if p.ServiceAccount {
			fmt.Fprintln(out, "Enter Vertex service account JSON:")
			if json.NewDecoder(in).Decode(&auth.ServiceAccount) != nil {
				return codex.ErrAuthFileInvalid
			}
		} else {
			fmt.Fprintf(out, "Enter %s API key:\n", p.Name)
			key, err := bufio.NewReader(in).ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			auth.APIKey = strings.TrimSpace(key)
			if auth.APIKey == "" {
				return errors.New("empty API key")
			}
		}
		data, err := json.Marshal(auth)
		if err != nil {
			return err
		}
		return fileio.WriteFile(path, data, 0600)
	}
	if p.ID == "xai" {
		_, err := codex.LoginDevice(ctx, codex.DeviceOptions{Path: path, Show: func(url, code string) error {
			_, err := fmt.Fprintf(out, "%s\n%s\n", url, code)
			return err
		}})
		return err
	}
	profile := codex.CodexLoginConfig()
	if p.ID == "claude" {
		profile = codex.ClaudeLoginConfig()
	}
	_, err := codex.Login(ctx, codex.LoginOptions{Config: profile, Path: path, Out: out})
	return err
}

func register(ctx context.Context, dir, provider, temp string, auth *codex.Auth) error {
	order, err := readOrder(dir)
	if err != nil {
		return err
	}
	files, highest, err := accountFiles(dir, provider, order)
	if err != nil {
		return err
	}
	keys, same := existingAccounts(files, provider, auth)
	if same != nil {
		return replace(ctx, temp, same.path)
	}
	if highest == math.MaxInt {
		return errors.New("account numbers exhausted")
	}
	ending := suffix(highest + 1)
	base := filepath.Join(dir, provider+"-auth"+ending)
	marker, err := os.OpenFile(base+".used", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := marker.Close(); err != nil {
		return err
	}
	dest := base + ".json"
	if err := fileio.Rename(temp, dest); err != nil {
		return err
	}
	order[provider] = append(keys, provider+ending)
	data, err := json.Marshal(order)
	if err == nil {
		err = fileio.WriteFile(filepath.Join(dir, "accounts.json"), append(data, '\n'), 0600)
	}
	if err != nil {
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
func replace(ctx context.Context, temp, path string) (err error) {
	release, err := codex.LockFile(ctx, path+".lock")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	return fileio.Rename(temp, path)
}

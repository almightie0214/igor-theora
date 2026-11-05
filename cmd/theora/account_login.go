package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

var accountProviders = func() (ids []string) {
	for _, p := range codex.Providers {
		ids = append(ids, p.ID)
	}
	return ids
}()

var errInvalidAccount = errors.New("invalid account")
var errAccountNumberExhausted = errors.New("account number exhausted")

func addAccount(ctx context.Context, provider, project string, run func(context.Context, string) error) error {
	return addAccountCreate(ctx, provider, project, run, createMarker)
}

func addAccountCreate(ctx context.Context, provider, project string, run func(context.Context, string) error, create func(string, string, int) error) error {
	return loginAccount(ctx, provider, "", project, run, create)
}

func loginAccount(ctx context.Context, provider, account, project string, run func(context.Context, string) error, create func(string, string, int) error) error {
	if !loginProviderName(provider) {
		return errors.New("invalid login provider")
	}
	dir := settingsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if account != "" {
		if _, err := subscriptionAccountPath(dir, provider, account); err != nil {
			return err
		}
	}
	temp, err := loginTempPath(dir)
	if err != nil {
		return err
	}
	if err := run(ctx, temp); err != nil {
		return errors.Join(err, removeLoginTemp(temp))
	}
	if err := acceptLoggedInAccount(ctx, dir, provider, account, temp, create); err != nil {
		return errors.Join(err, removeLoginTemp(temp))
	}
	return nil
}

func loginProviderName(provider string) bool {
	_, ok := codex.ProviderByID(provider)
	return ok
}

func loginTempPath(dir string) (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("create login temporary name: %w", err)
	}
	// Login writes this path itself, so the name must not already exist.
	return filepath.Join(dir, "login-"+hex.EncodeToString(buf[:])+".tmp"), nil
}

func removeLoginTemp(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func acceptLoggedInAccount(ctx context.Context, dir, provider, account, temp string, create func(string, string, int) error) error {
	auth, err := codex.LoadAuth(temp)
	if err != nil {
		return err
	}
	if auth.Provider != provider {
		return errors.New("login result provider mismatch")
	}
	if err := os.Chmod(temp, 0600); err != nil {
		return err
	}
	if account != "" {
		return replaceLoggedInAccount(ctx, dir, provider, account, temp, auth)
	}
	if name, dup := duplicateAccount(dir, provider, "", auth); dup {
		if auth.IsAPIKey() {
			return removeLoginTemp(temp)
		}
		return fmt.Errorf("account_already_registered: %s", name)
	}
	doc, err := loadOrderDoc(dir)
	if err != nil {
		return err
	}
	keys := orderAccounts(accountFiles(dir, provider), doc, provider)
	n, err := claimAccountNumber(dir, provider, create)
	if err != nil {
		return err
	}
	dest := filepath.Join(dir, accountFileName(provider, n, ".json"))
	if err := renameExclusive(temp, dest); err != nil {
		return err
	}
	doc[provider] = append(keys, accountKey(provider, n))
	if err := writeOrderDoc(dir, doc); err != nil {
		// The claimed number stays used: a later account must not reuse it (§8.4).
		return errors.Join(err, removeLoginTemp(dest))
	}
	return nil
}

func subscriptionAccountPath(dir, provider, key string) (string, error) {
	_, n, ok := accountNumberFromKey(provider, key)
	if !ok {
		return "", errInvalidAccount
	}
	path := filepath.Join(dir, accountFileName(provider, n, ".json"))
	auth, err := codex.LoadAuth(path)
	if err != nil || auth.Provider != provider || auth.IsAPIKey() {
		return "", errInvalidAccount
	}
	return path, nil
}

func replaceLoggedInAccount(ctx context.Context, dir, provider, key, temp string, incoming *codex.Auth) (err error) {
	_, n, ok := accountNumberFromKey(provider, key)
	if !ok || incoming.IsAPIKey() {
		return errInvalidAccount
	}
	path := filepath.Join(dir, accountFileName(provider, n, ".json"))
	release, err := codex.LockFile(ctx, path+".lock")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	if _, err := subscriptionAccountPath(dir, provider, key); err != nil {
		return err
	}
	if name, dup := duplicateAccount(dir, provider, key, incoming); dup {
		return fmt.Errorf("account_already_registered: %s", name)
	}
	return fileio.Rename(temp, path)
}

func accountFileName(provider string, n int, suffix string) string {
	if n == 1 {
		return provider + "-auth" + suffix
	}
	return fmt.Sprintf("%s-auth-%d%s", provider, n, suffix)
}

func accountKey(provider string, n int) string {
	if n == 1 {
		return provider
	}
	return fmt.Sprintf("%s-%d", provider, n)
}

func duplicateAccount(dir, provider, except string, incoming *codex.Auth) (string, bool) {
	for _, key := range accountFiles(dir, provider) {
		if key == except {
			continue
		}
		_, n, _ := accountNumberFromKey(provider, key)
		existing, err := codex.LoadAuth(filepath.Join(dir, accountFileName(provider, n, ".json")))
		if err != nil || existing.Provider != provider {
			continue
		}
		if sameAccountIdentity(incoming, existing) {
			return existing.DisplayName(key), true
		}
	}
	return "", false
}

func sameAccountIdentity(incoming, existing *codex.Auth) bool {
	if incoming.IsAPIKey() && existing.IsAPIKey() {
		return incoming.APIKey == existing.APIKey && incoming.WorkspaceID == existing.WorkspaceID
	}
	if incoming.AccountID != "" && incoming.AccountID == existing.AccountID {
		return true
	}
	return incoming.Email != "" && incoming.Email == existing.Email
}

func claimAccountNumber(dir, provider string, create func(string, string, int) error) (int, error) {
	n, err := nextAccountNumber(dir, provider)
	if err != nil {
		return 0, err
	}
	for {
		err := create(dir, provider, n)
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return 0, err
		}
		n, err = nextRepresentableAccount(n)
		if err != nil {
			return 0, err
		}
	}
}

func nextAccountNumber(dir, provider string) (int, error) {
	max := 0
	for _, key := range accountFiles(dir, provider) {
		_, n, ok := accountNumberFromKey(provider, key)
		if ok && n > max {
			max = n
		}
	}
	for _, n := range usedAccountNumbers(dir, provider) {
		if n > max {
			max = n
		}
	}
	return nextRepresentableAccount(max)
}

func nextRepresentableAccount(n int) (int, error) {
	if n == math.MaxInt {
		return 0, errAccountNumberExhausted
	}
	return n + 1, nil
}

func createMarker(dir, provider string, n int) error {
	file, err := os.OpenFile(filepath.Join(dir, accountFileName(provider, n, ".used")), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(file.Chmod(0600), file.Close())
}

func ensureMarker(dir, provider string, n int) error {
	err := createMarker(dir, provider, n)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

func renameExclusive(temp, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return errors.New("account file already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := fileio.Rename(temp, dest); err != nil {
		return fmt.Errorf("store account file: %w", err)
	}
	return nil
}

func loadOrderDoc(dir string) (accountOrderDoc, error) {
	data, err := fileio.ReadFile(filepath.Join(dir, "accounts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return accountOrderDoc{}, nil
	}
	if err != nil {
		return nil, err
	}
	doc, err := parseAccountOrder(data)
	if err != nil {
		// A malformed order is read as absent, the same as a missing file (§8.4).
		return accountOrderDoc{}, nil
	}
	return doc, nil
}

func removeAccountOrder(dir, provider, key string) error {
	doc, err := loadOrderDoc(dir)
	if err != nil {
		return err
	}
	next := make([]string, 0, len(doc[provider]))
	found := false
	for _, item := range doc[provider] {
		if item == key {
			found = true
		} else {
			next = append(next, item)
		}
	}
	if !found {
		return nil
	}
	if len(next) == 0 {
		delete(doc, provider)
	} else {
		doc[provider] = next
	}
	return writeOrderDoc(dir, doc)
}

func writeOrderDoc(dir string, doc accountOrderDoc) error {
	return writeConfigJSON(dir, "accounts.json", doc)
}

func writeConfigJSON(dir, name string, value any) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return fileio.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0600)
}

func logoutAccount(project, provider, key string) (err error) {
	if key == "" {
		key = provider
	}
	_, n, ok := accountNumberFromKey(provider, key)
	if !loginProviderName(provider) || !ok {
		return errInvalidAccount
	}
	dir := settingsDir()
	path := filepath.Join(dir, accountFileName(provider, n, ".json"))
	session, portal := portalSessionPath(dir, provider, key)
	if portal {
		release, lockErr := lockPortalSession(context.Background(), session)
		if lockErr != nil {
			return lockErr
		}
		defer func() {
			if release() != nil {
				err = errors.Join(err, errPortalSessionWrite)
			}
		}()
	}
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errInvalidAccount
		}
		return err
	}
	if err := ensureMarker(dir, provider, n); err != nil {
		return err
	}
	if err := codex.Logout(path); err != nil {
		return err
	}
	if portal {
		if err := removeLoginTemp(session); err != nil {
			return errPortalSessionWrite
		}
		if err := os.RemoveAll(portalProfilePath(session)); err != nil {
			return errBrowserProfile
		}
	}
	return removeAccountOrder(dir, provider, key)
}

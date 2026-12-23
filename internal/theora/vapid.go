package theora

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

var rawURL = base64.RawURLEncoding

type vapidKey struct {
	private *ecdsa.PrivateKey
	public  string
}

type keyFile struct {
	Public  string `json:"public_key"`
	Private string `json:"private_key"`
}

func loadVAPID(profile string) (vapidKey, error) {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return vapidKey{}, err
	}
	path := filepath.Join(dir, "console-vapid.json")
	var saved keyFile
	_, err = fileio.ReadJSON(path, &saved, false)
	if errors.Is(err, os.ErrNotExist) {
		if err := fileio.EnsurePrivateDirectory(dir); err != nil {
			return vapidKey{}, err
		}
		key, err := createVAPID(path)
		if !errors.Is(err, os.ErrExist) {
			return key, err
		}
		// Another console sharing this profile published its key first.
		_, err = fileio.ReadJSON(path, &saved, false)
		if err != nil {
			return vapidKey{}, err
		}
	} else if err != nil {
		return vapidKey{}, err
	}
	scalar, err := rawURL.DecodeString(saved.Private)
	if err != nil {
		return vapidKey{}, fmt.Errorf("%s: %w", path, err)
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), scalar)
	if err != nil {
		return vapidKey{}, fmt.Errorf("%s: %w", path, err)
	}
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return vapidKey{}, err
	}
	if rawURL.EncodeToString(public) != saved.Public {
		return vapidKey{}, lang.Errorf("%s: VAPID 공개 키가 개인 키와 일치하지 않음", path)
	}
	return vapidKey{key, saved.Public}, nil
}

func createVAPID(path string) (vapidKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return vapidKey{}, err
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return vapidKey{}, err
	}
	scalar, err := key.Bytes()
	if err != nil {
		return vapidKey{}, err
	}
	saved := keyFile{rawURL.EncodeToString(pub), rawURL.EncodeToString(scalar)}
	data, err := json.Marshal(saved)
	if err != nil {
		return vapidKey{}, err
	}
	created, err := fileio.WriteNewFile(path, data, 0600)
	if err == nil && !created {
		return vapidKey{}, os.ErrExist
	}
	return vapidKey{key, saved.Public}, err
}

func (k vapidKey) authorization(audience, origin string) (string, error) {
	header := rawURL.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	data, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{audience, time.Now().Add(12 * time.Hour).Unix(), origin})
	if err != nil {
		return "", err
	}
	payload := header + "." + rawURL.EncodeToString(data)
	hash := sha256.Sum256([]byte(payload))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, hash[:])
	if err != nil {
		return "", err
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return fmt.Sprintf("vapid t=%s.%s, k=%s", payload, rawURL.EncodeToString(sig[:]), k.public), nil
}

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"
)

func pushPublicKey(key *ecdsa.PrivateKey) string {
	return base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), key.X, key.Y))
}

func pushToken(key *ecdsa.PrivateKey, audience, subject string, now time.Time) (string, error) {
	if key == nil || key.Curve != elliptic.P256() || key.D == nil || key.X == nil || key.Y == nil || !key.Curve.IsOnCurve(key.X, key.Y) || key.D.Sign() <= 0 || key.D.Cmp(key.Curve.Params().N) >= 0 {
		return "", errors.New("invalid push signing key")
	}
	x, y := key.Curve.ScalarBaseMult(key.D.Bytes())
	if x.Cmp(key.X) != 0 || y.Cmp(key.Y) != 0 {
		return "", errors.New("invalid push signing key")
	}
	payload, err := json.Marshal(struct {
		Audience string `json:"aud"`
		Expiry   int64  `json:"exp"`
		Subject  string `json:"sub"`
	}{audience, now.Add(12 * time.Hour).Unix(), subject})
	if err != nil {
		return "", errors.New("push token encoding failed")
	}
	encode := base64.RawURLEncoding.EncodeToString
	input := encode([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + encode(payload)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", errors.New("push signing failed")
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return input + "." + encode(signature), nil
}

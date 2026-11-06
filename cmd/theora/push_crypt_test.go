package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func pushVectorBytes(t *testing.T, value string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func checkPushCryptVector(t *testing.T) {
	// RFC 8291 section 5 and appendix A, including the 86-byte header.
	ephemeral, err := ecdh.P256().NewPrivateKey(pushVectorBytes(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	public := pushVectorBytes(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	auth := pushVectorBytes(t, "BTBZMqHH6r4Tts7J_aSIgg")
	salt := pushVectorBytes(t, "DGv6ra1nlYgDCS1FRnbzlw")
	got, err := encryptPush([]byte("When I grow up, I want to be a watermelon"), public, auth, ephemeral, salt)
	want := pushVectorBytes(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("RFC 8291 ciphertext mismatch: %x (%v)", got, err)
	}
}

func checkPushPayload(t *testing.T, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time) {
	receiver, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth, salt := make([]byte, 16), make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	t.Run("encrypted request", func(t *testing.T) {
		for _, topic := range []string{"", "AbCdEfGhIjKlMnOpQrStUvWxYz0123-_"} {
			plaintext := []byte(`{"url":"/design/1","title":"대화","body":"답변","tag":"chat-1"}`)
			body, err := encryptPush(plaintext, receiver.PublicKey().Bytes(), auth, ephemeral, salt)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			tr := pushTestTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("Topic") != topic || r.Header.Get("TTL") != "86400" {
					t.Fatalf("headers: %v", r.Header)
				}
				checkPushAuth(t, r.Header.Get("Authorization"), key, origin, now)
				wire, err := io.ReadAll(r.Body)
				if err != nil || r.ContentLength != int64(len(body)) || !bytes.Equal(wire, body) {
					t.Fatalf("request body: %v", err)
				}
				if got := decryptPushTest(t, wire, receiver, auth); !bytes.Equal(got, plaintext) {
					t.Fatalf("plaintext: %q", got)
				}
				return &http.Response{StatusCode: 201, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			got, err := sendPush(context.Background(), tr, key, endpoint, origin, now, &pushPayload{Body: body, Topic: topic})
			if got != pushAccepted || err != nil || calls != 1 {
				t.Fatalf("send: %v %v calls=%d", got, err, calls)
			}
		}
	})
	t.Run("plaintext limit", func(t *testing.T) {
		for _, length := range []int{0, 3993, 3994} {
			plaintext := bytes.Repeat([]byte("x"), length)
			got, err := encryptPush(plaintext, receiver.PublicKey().Bytes(), auth, ephemeral, salt)
			if length > 3993 {
				if err == nil {
					t.Fatal("oversize plaintext accepted")
				}
			} else if err != nil || len(got) != length+103 || !bytes.Equal(decryptPushTest(t, got, receiver, auth), plaintext) {
				t.Fatalf("length %d: %v", length, err)
			}
		}
	})
	checkPushBadTopics(t, key, endpoint, origin, now)
}

func checkPushBadTopics(t *testing.T, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time) {
	t.Run("invalid topics", func(t *testing.T) {
		for _, topic := range []string{strings.Repeat("a", 33), "with space", "with=padding", "plus+", "slash/", "line\r\nbreak", "비ASCII"} {
			called := false
			tr := pushTestTransport(func(*http.Request) (*http.Response, error) {
				called = true
				return nil, errors.New("unexpected transport")
			})
			result, err := sendPush(context.Background(), tr, key, endpoint, origin, now, &pushPayload{Body: []byte("ciphertext"), Topic: topic})
			if err == nil || err.Error() != "invalid push topic" || result != pushFailed || called {
				t.Fatalf("topic %q: %v %v called=%v", topic, result, err, called)
			}
		}
	})
}

func decryptPushTest(t *testing.T, body []byte, receiver *ecdh.PrivateKey, auth []byte) []byte {
	t.Helper()
	if len(body) < 103 || binary.BigEndian.Uint32(body[16:20]) != 4096 || body[20] != 65 {
		t.Fatal("invalid aes128gcm header")
	}
	sender, err := ecdh.P256().NewPublicKey(body[21:86])
	if err != nil {
		t.Fatal(err)
	}
	shared, err := receiver.ECDH(sender)
	if err != nil {
		t.Fatal(err)
	}
	// Independently expand the RFC's one-block HMAC steps on the receiver side.
	mac := func(secret, value []byte) []byte {
		h := hmac.New(sha256.New, secret)
		h.Write(value)
		return h.Sum(nil)
	}
	info := append([]byte("WebPush: info\x00"), receiver.PublicKey().Bytes()...)
	info = append(info, sender.Bytes()...)
	ikm := mac(mac(auth, shared), append(info, 1))
	prk := mac(body[:16], ikm)
	cek := mac(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))[:16]
	nonce := mac(prk, []byte("Content-Encoding: nonce\x00\x01"))[:12]
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, nonce, body[86:], nil)
	if err != nil || len(plain) == 0 || plain[len(plain)-1] != 2 {
		t.Fatalf("invalid encrypted record: %v", err)
	}
	return plain[:len(plain)-1]
}

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
)

func pushKeys(p256dh, auth string) (*ecdh.PublicKey, []byte, error) {
	decode := base64.RawURLEncoding.Strict().DecodeString
	public, publicErr := decode(p256dh)
	secret, secretErr := decode(auth)
	if publicErr != nil || secretErr != nil || len(public) != 65 || len(secret) != 16 || base64.RawURLEncoding.EncodeToString(public) != p256dh || base64.RawURLEncoding.EncodeToString(secret) != auth {
		return nil, nil, errors.New("invalid push input")
	}
	key, err := ecdh.P256().NewPublicKey(public)
	if err != nil {
		return nil, nil, errors.New("invalid push input")
	}
	return key, secret, nil
}

// The caller supplies a fresh ephemeral key and salt for every message.
func encryptPush(plaintext, publicKey, auth []byte, ephemeral *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plaintext) > 3993 || len(auth) != 16 || len(salt) != 16 || ephemeral == nil || ephemeral.Curve() != ecdh.P256() {
		return nil, errors.New("invalid push encryption input")
	}
	receiver, err := ecdh.P256().NewPublicKey(publicKey)
	if err != nil {
		return nil, errors.New("invalid push encryption input")
	}
	shared, err := ephemeral.ECDH(receiver)
	if err != nil {
		return nil, errors.New("push encryption failed")
	}
	sender := ephemeral.PublicKey().Bytes()
	info := append([]byte("WebPush: info\x00"), publicKey...)
	info = append(info, sender...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 86)
	copy(header, salt)
	binary.BigEndian.PutUint32(header[16:20], 4096)
	header[20] = 65
	copy(header[21:], sender)
	record := make([]byte, len(plaintext)+1)
	copy(record, plaintext)
	record[len(plaintext)] = 2
	return gcm.Seal(header, nonce, record, nil), nil
}

package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"strings"
)

type Box struct{ aead cipher.AEAD }

func FromFile(path string) (*Box, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = []byte(strings.TrimSpace(string(data)))
	if len(data) < 32 {
		return nil, errors.New("environment encryption key must contain at least 32 characters")
	}
	sum := sha256.Sum256(data)
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

func (b *Box) Encrypt(value string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := b.aead.Seal(nil, nonce, []byte(value), nil)
	payload := append(nonce, sealed...)
	return base64.RawStdEncoding.EncodeToString(payload), nil
}

func (b *Box) Decrypt(value string) (string, error) {
	payload, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil {
		return "", err
	}
	if len(payload) < b.aead.NonceSize() {
		return "", errors.New("invalid encrypted secret")
	}
	plain, err := b.aead.Open(nil, payload[:b.aead.NonceSize()], payload[b.aead.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

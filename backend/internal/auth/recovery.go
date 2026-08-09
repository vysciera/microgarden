package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"strings"
)

func GenerateRecoveryKey() string {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	raw := strings.TrimRight(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), "=")
	raw = strings.ToUpper(raw)
	groups := []string{"MG"}
	for len(raw) > 0 {
		n := 4
		if len(raw) < n {
			n = len(raw)
		}
		groups = append(groups, raw[:n])
		raw = raw[n:]
	}
	return strings.Join(groups, "-")
}

func NormalizeRecoveryKey(key string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(key), " ", ""))
}
func HashRecoveryKey(key string) string {
	sum := sha256.Sum256([]byte(NormalizeRecoveryKey(key)))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
}
func CheckRecoveryKey(encoded, key string) bool {
	actual := HashRecoveryKey(key)
	if len(actual) != len(encoded) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(encoded)) == 1
}
func EqualSecret(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return hmac.Equal([]byte(a), []byte(b))
}

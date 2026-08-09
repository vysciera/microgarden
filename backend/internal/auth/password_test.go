package auth

import (
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "correct horse battery staple") {
		t.Fatal("correct password was rejected")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password was accepted")
	}
}

func TestPasswordMinimumLength(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected a minimum-length error")
	}
}

func TestPasswordRehashDetection(t *testing.T) {
	current, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if NeedsPasswordRehash(current) {
		t.Fatal("current password hash unexpectedly requires rehashing")
	}

	legacy := strings.Replace(current, "$600000$", "$210000$", 1)
	if !NeedsPasswordRehash(legacy) {
		t.Fatal("legacy password hash should require rehashing")
	}
}

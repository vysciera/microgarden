package secretbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"), 0600); err != nil {
		t.Fatal(err)
	}
	box, err := FromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := box.Encrypt("private-value")
	if err != nil {
		t.Fatal(err)
	}
	if encrypted == "private-value" {
		t.Fatal("secret was not encrypted")
	}
	plain, err := box.Decrypt(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "private-value" {
		t.Fatalf("plain = %q", plain)
	}
}

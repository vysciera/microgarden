package httpapi

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, contents := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractStaticArchive(t *testing.T) {
	archive := makeZip(t, map[string]string{"index.html": "<h1>garden</h1>", "assets/app.js": "console.log('ok')"})
	destination := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractStaticArchive(archive, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, "index.html")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, "assets", "app.js")); err != nil {
		t.Fatal(err)
	}
}

func TestExtractStaticArchiveRejectsTraversal(t *testing.T) {
	archive := makeZip(t, map[string]string{"index.html": "ok", "../escape.txt": "bad"})
	destination := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractStaticArchive(archive, destination); err == nil {
		t.Fatal("expected traversal entry to be rejected")
	}
}

func TestExtractStaticArchiveRequiresRootIndex(t *testing.T) {
	archive := makeZip(t, map[string]string{"dist/index.html": "ok"})
	destination := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractStaticArchive(archive, destination); err == nil {
		t.Fatal("expected missing root index.html to be rejected")
	}
}

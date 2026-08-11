package httpapi

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeContainerTestZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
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

func TestValidateContainerArchiveAcceptsRootDockerfile(t *testing.T) {
	archive := writeContainerTestZip(t, map[string]string{
		"Dockerfile": "FROM scratch\n",
		"app.txt":    "ok",
	})
	if err := validateContainerArchive(archive); err != nil {
		t.Fatalf("valid root container archive rejected: %v", err)
	}
}

func TestValidateContainerArchiveAcceptsSingleEnclosingDirectory(t *testing.T) {
	archive := writeContainerTestZip(t, map[string]string{
		"void-exchange/Dockerfile": "FROM scratch\n",
		"void-exchange/app.txt":    "ok",
	})
	if err := validateContainerArchive(archive); err != nil {
		t.Fatalf("valid wrapped container archive rejected: %v", err)
	}
}

func TestValidateContainerArchiveRejectsTraversalAndMissingDockerfile(t *testing.T) {
	unsafe := writeContainerTestZip(t, map[string]string{"../Dockerfile": "FROM scratch\n"})
	if err := validateContainerArchive(unsafe); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected unsafe path rejection, got %v", err)
	}
	missing := writeContainerTestZip(t, map[string]string{"project/main.go": "package main"})
	if err := validateContainerArchive(missing); err == nil || !strings.Contains(err.Error(), "Dockerfile") {
		t.Fatalf("expected Dockerfile rejection, got %v", err)
	}
}

func TestLocalBuildImageRefIsDeterministic(t *testing.T) {
	got := localBuildImageRef("app_aaaaaaaaaaaaaaaaaaaaaaaa", "rel_bbbbbbbbbbbbbbbbbbbbbbbb")
	want := "microgarden.local/aaaaaaaaaaaaaaaaaaaaaaaa:bbbbbbbbbbbbbbbbbbbbbbbb"
	if got != want {
		t.Fatalf("local image ref = %q, want %q", got, want)
	}
}

func TestValidateContainerArchiveAllowsMacOSMetadata(t *testing.T) {
	path := writeContainerTestZip(t, map[string]string{
		"project/Dockerfile":            "FROM scratch\n",
		"project/.dockerignore":         "tmp\n",
		"project/.DS_Store":             "metadata",
		"__MACOSX/project/._Dockerfile": "metadata",
	})
	if err := validateContainerArchive(path); err != nil {
		t.Fatalf("validate archive with macOS metadata: %v", err)
	}
}

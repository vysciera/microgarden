package httpapi

import (
	"path/filepath"
	"testing"

	"microgarden/internal/store"
)

func TestRuntimeArtifactPathUsesDataRootRelativeReleasePath(t *testing.T) {
	s := &Server{config: Config{ReleaseDir: "/srv/microgarden/releases"}}
	release := store.Release{Kind: "static", ArtifactPath: "/srv/microgarden/releases/app_abc/rel_def/site"}
	got := s.runtimeArtifactPath(release)
	want := filepath.Join("releases", "app_abc", "rel_def", "site")
	if got != want {
		t.Fatalf("runtime artifact path = %q, want %q", got, want)
	}
}

func TestRuntimeArtifactPathDoesNotRewriteOutsideReleaseRoot(t *testing.T) {
	s := &Server{config: Config{ReleaseDir: "/srv/microgarden/releases"}}
	release := store.Release{Kind: "static", ArtifactPath: "/tmp/outside/site"}
	if got := s.runtimeArtifactPath(release); got != release.ArtifactPath {
		t.Fatalf("outside path unexpectedly rewritten to %q", got)
	}
}

func TestRuntimeArtifactPathRewritesContainerSourceZIP(t *testing.T) {
	s := &Server{config: Config{ReleaseDir: "/srv/microgarden/releases"}}
	release := store.Release{Kind: "container", ArtifactPath: "/srv/microgarden/releases/app_abc/container_xyz/source.zip"}
	got := s.runtimeArtifactPath(release)
	want := filepath.Join("releases", "app_abc", "container_xyz", "source.zip")
	if got != want {
		t.Fatalf("runtime artifact path = %q, want %q", got, want)
	}
}

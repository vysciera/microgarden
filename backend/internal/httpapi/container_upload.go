package httpapi

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"microgarden/internal/store"
)

const (
	maxContainerArchiveBytes = 256 << 20
	maxContainerExtractBytes = 1 << 30
	maxContainerFiles        = 50000
)

func (s *Server) uploadContainerRelease(w http.ResponseWriter, r *http.Request, _ store.User) {
	applicationID := r.PathValue("id")
	app, err := s.store.ApplicationByID(applicationID)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, "container ZIP uploads are only available for container applications")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxContainerArchiveBytes+(2<<20))
	if err := r.ParseMultipartForm(maxContainerArchiveBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or oversized container release upload")
		return
	}
	version := strings.TrimSpace(r.FormValue("version"))
	notes := strings.TrimSpace(r.FormValue("notes"))
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "a ZIP release file is required")
		return
	}
	defer file.Close()
	if header.Size > maxContainerArchiveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "container release archive is too large")
		return
	}

	releaseBase := filepath.Join(s.config.ReleaseDir, applicationID)
	if err := os.MkdirAll(releaseBase, 0o700); err != nil {
		s.internalError(w, err)
		return
	}
	token, err := randomToken(10)
	if err != nil {
		s.internalError(w, err)
		return
	}
	root := filepath.Join(releaseBase, "container-"+token)
	if err := os.MkdirAll(root, 0o700); err != nil {
		s.internalError(w, err)
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(root)
		}
	}()

	archivePath := filepath.Join(root, "source.zip")
	archive, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		s.internalError(w, err)
		return
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(archive, hasher), io.LimitReader(file, maxContainerArchiveBytes+1))
	closeErr := archive.Close()
	if copyErr != nil || closeErr != nil {
		s.internalError(w, errors.Join(copyErr, closeErr))
		return
	}
	if written > maxContainerArchiveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "container release archive is too large")
		return
	}
	if err := validateContainerArchive(archivePath); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	digest := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	item, err := s.store.CreateRelease(applicationID, store.ReleaseInput{Version: version, ArtifactPath: archivePath, Digest: digest, Notes: notes})
	if err != nil {
		handleStoreError(w, err)
		return
	}
	cleanup = false
	writeJSON(w, http.StatusCreated, map[string]any{"release": item})
}

func validateContainerArchive(archivePath string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return errors.New("container release must be a valid ZIP archive")
	}
	defer reader.Close()
	if len(reader.File) == 0 {
		return errors.New("container release archive is empty")
	}
	if len(reader.File) > maxContainerFiles {
		return fmt.Errorf("container release contains more than %d files", maxContainerFiles)
	}

	var total uint64
	dockerfiles := map[string]bool{}
	topLevels := map[string]bool{}
	rootFiles := false
	for _, entry := range reader.File {
		if strings.Contains(entry.Name, "\\") {
			return errors.New("container release contains an unsafe path")
		}
		name := filepath.Clean(filepath.FromSlash(entry.Name))
		if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
			return errors.New("container release contains an unsafe path")
		}
		if ignorableContainerArchiveEntry(name) {
			continue
		}
		mode := entry.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 || (!entry.FileInfo().IsDir() && !mode.IsRegular()) {
			return errors.New("container release may contain only regular files and directories")
		}
		if !entry.FileInfo().IsDir() {
			total += entry.UncompressedSize64
			if total > maxContainerExtractBytes {
				return errors.New("container release expands beyond the allowed size")
			}
		}
		parts := strings.Split(filepath.ToSlash(name), "/")
		if len(parts) > 0 && parts[0] != "." {
			topLevels[parts[0]] = true
		}
		if len(parts) == 1 && !entry.FileInfo().IsDir() {
			rootFiles = true
		}
		if filepath.ToSlash(name) == "Dockerfile" {
			dockerfiles["root"] = true
		} else if len(parts) == 2 && parts[1] == "Dockerfile" {
			dockerfiles[parts[0]] = true
		}
	}
	if dockerfiles["root"] {
		return nil
	}
	if rootFiles || len(topLevels) != 1 {
		return errors.New("container release must contain Dockerfile at the ZIP root or inside one top-level directory")
	}
	for top := range topLevels {
		if dockerfiles[top] {
			return nil
		}
	}
	return errors.New("container release must contain Dockerfile at the ZIP root or inside one top-level directory")
}

func ignorableContainerArchiveEntry(name string) bool {
	slash := filepath.ToSlash(filepath.Clean(name))
	return slash == "__MACOSX" || strings.HasPrefix(slash, "__MACOSX/") || filepath.Base(slash) == ".DS_Store"
}

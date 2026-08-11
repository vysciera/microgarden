package httpapi

import (
	"archive/zip"
	"crypto/rand"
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
	maxStaticArchiveBytes = 64 << 20
	maxStaticExtractBytes = 256 << 20
	maxStaticFiles        = 10000
)

func (s *Server) uploadStaticRelease(w http.ResponseWriter, r *http.Request, _ store.User) {
	applicationID := r.PathValue("id")
	app, err := s.store.ApplicationByID(applicationID)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "static" {
		writeError(w, http.StatusConflict, "static release uploads are only available for static applications")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxStaticArchiveBytes+(2<<20))
	if err := r.ParseMultipartForm(maxStaticArchiveBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or oversized static release upload")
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
	if header.Size > maxStaticArchiveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "static release archive is too large")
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
	root := filepath.Join(releaseBase, "static-"+token)
	site := filepath.Join(root, "site")
	if err := os.MkdirAll(site, 0o755); err != nil {
		s.internalError(w, err)
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(root)
		}
	}()

	archivePath := filepath.Join(root, "release.zip")
	archive, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		s.internalError(w, err)
		return
	}
	written, copyErr := io.Copy(archive, io.LimitReader(file, maxStaticArchiveBytes+1))
	closeErr := archive.Close()
	if copyErr != nil || closeErr != nil {
		s.internalError(w, errors.Join(copyErr, closeErr))
		return
	}
	if written > maxStaticArchiveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "static release archive is too large")
		return
	}
	if err := extractStaticArchive(archivePath, site); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = os.Remove(archivePath)

	item, err := s.store.CreateRelease(applicationID, store.ReleaseInput{Version: version, ArtifactPath: site, Notes: notes})
	if err != nil {
		handleStoreError(w, err)
		return
	}
	cleanup = false
	writeJSON(w, http.StatusCreated, map[string]any{"release": item})
}

func extractStaticArchive(archivePath, destination string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return errors.New("static release must be a valid ZIP archive")
	}
	defer reader.Close()
	if len(reader.File) == 0 {
		return errors.New("static release archive is empty")
	}
	if len(reader.File) > maxStaticFiles {
		return fmt.Errorf("static release contains more than %d files", maxStaticFiles)
	}
	var total int64
	foundIndex := false
	cleanDestination := filepath.Clean(destination)
	for _, entry := range reader.File {
		name := filepath.Clean(filepath.FromSlash(entry.Name))
		if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
			return errors.New("static release contains an unsafe path")
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return errors.New("static release may not contain symbolic links")
		}
		target := filepath.Join(cleanDestination, name)
		rel, err := filepath.Rel(cleanDestination, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return errors.New("static release contains a path outside its archive root")
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if filepath.ToSlash(name) == "index.html" {
			foundIndex = true
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		source, err := entry.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			source.Close()
			return err
		}
		remaining := int64(maxStaticExtractBytes) - total
		if remaining <= 0 {
			output.Close()
			source.Close()
			return errors.New("static release expands beyond the allowed size")
		}
		count, copyErr := io.Copy(output, io.LimitReader(source, remaining+1))
		closeErr := errors.Join(output.Close(), source.Close())
		if copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
		total += count
		if total > maxStaticExtractBytes {
			return errors.New("static release expands beyond the allowed size")
		}
	}
	if err := filepath.Walk(cleanDestination, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return os.Chmod(path, 0o755)
		}
		return os.Chmod(path, 0o644)
	}); err != nil {
		return err
	}
	if !foundIndex {
		return errors.New("static release must contain index.html at the ZIP root")
	}
	return nil
}

func randomToken(bytesCount int) (string, error) {
	value := make([]byte, bytesCount)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func (s *Server) removeReleaseArtifact(applicationID, artifactPath string) error {
	base := filepath.Clean(filepath.Join(s.config.ReleaseDir, applicationID))
	site := filepath.Clean(artifactPath)
	rel, err := filepath.Rel(base, site)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return errors.New("refusing to remove release artifact outside application release directory")
	}
	root := filepath.Dir(site)
	relRoot, err := filepath.Rel(base, root)
	if err != nil || relRoot == "." || relRoot == ".." || strings.HasPrefix(relRoot, ".."+string(os.PathSeparator)) || filepath.IsAbs(relRoot) {
		return errors.New("refusing to remove release root outside application release directory")
	}
	return os.RemoveAll(root)
}

func (s *Server) removeApplicationReleaseArtifacts(applicationID string) error {
	if applicationID == "" || strings.ContainsAny(applicationID, `/\`) {
		return errors.New("invalid application id for release cleanup")
	}
	base := filepath.Clean(s.config.ReleaseDir)
	target := filepath.Clean(filepath.Join(base, applicationID))
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return errors.New("refusing to remove release artifacts outside release directory")
	}
	return os.RemoveAll(target)
}

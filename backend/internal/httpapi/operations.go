package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"microgarden/internal/store"
)

func (s *Server) applicationStorage(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, "storage statistics are available only for container applications")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	value, err := s.microflower.Storage(ctx, app.ID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"storage": value})
}

func (s *Server) createApplicationSnapshot(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, "snapshots are available only for container applications")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, err := s.microflower.Snapshot(ctx, app.ID, "manual")
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) restoreApplicationSnapshot(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.DesiredState != "stopped" {
		writeError(w, http.StatusConflict, "stop the application before restoring a data snapshot")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, err := s.microflower.RestoreSnapshot(ctx, app.ID, r.PathValue("snapshot"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

type resetDataPayload struct {
	SnapshotFirst bool `json:"snapshot_first"`
}

func (s *Server) resetApplicationData(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, "data reset is available only for container applications")
		return
	}
	var payload resetDataPayload
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, err := s.microflower.ResetData(ctx, app.ID, payload.SnapshotFirst)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) listApplicationDeployments(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	items, err := s.store.ListDeployments(r.PathValue("id"), 100)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deployments": items})
}

type rollbackPayload struct {
	RestoreData bool `json:"restore_data"`
}

func (s *Server) rollbackDeployment(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	deployment, err := s.store.DeploymentByID(app.ID, r.PathValue("deployment"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if deployment.PreviousReleaseID == "" {
		writeError(w, http.StatusConflict, "this deployment has no previous release to roll back to")
		return
	}
	var payload rollbackPayload
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &payload); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	restoreID := ""
	if payload.RestoreData {
		if deployment.SnapshotID == "" {
			writeError(w, http.StatusConflict, "this deployment has no pre-deploy data snapshot")
			return
		}
		restoreID = deployment.SnapshotID
	}
	originalRelease := app.ActiveReleaseID
	if _, err := s.store.ActivateRelease(app.ID, deployment.PreviousReleaseID); err != nil {
		handleStoreError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, queueErr := s.ReconcileRuntime(ctx, app.ID, restoreID)
	if queueErr != nil {
		if originalRelease != "" {
			_, _ = s.store.ActivateRelease(app.ID, originalRelease)
		}
		writeError(w, http.StatusServiceUnavailable, queueErr.Error())
		return
	}
	message := "release rollback queued"
	if payload.RestoreData {
		message += " with pre-deploy data restore"
	}
	_, _ = s.store.RecordDeployment(store.DeploymentInput{ApplicationID: app.ID, Action: "rollback", Status: "queued", ReleaseID: deployment.PreviousReleaseID, PreviousReleaseID: deployment.ReleaseID, SnapshotID: deployment.SnapshotID, Message: message + "; job " + job.ID})
	updated, _ := s.store.ApplicationByID(app.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{"application": updated, "job": job, "message": message})
}

func (s *Server) cleanupRuntime(w http.ResponseWriter, r *http.Request, _ store.User) {
	_, knownImages, err := s.runtimeSpecs()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, err := s.microflower.Cleanup(ctx, knownImages)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

type clonePayload struct {
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	PrimaryDomain     string `json:"primary_domain"`
	CopyConfiguration bool   `json:"copy_configuration"`
	CopyActiveRelease bool   `json:"copy_active_release"`
}

func (s *Server) cloneApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	source, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	var payload clonePayload
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.isManagementDomain(payload.PrimaryDomain) {
		writeError(w, http.StatusConflict, "application domain cannot use the Microgarden management hostname")
		return
	}
	clone, err := s.store.CreateApplication(store.ApplicationInput{
		Name: payload.Name, Slug: payload.Slug, Description: source.Description, RuntimeType: source.RuntimeType, Visibility: source.Visibility,
		PrimaryDomain: payload.PrimaryDomain, PersistentPath: source.PersistentPath, HealthPath: source.HealthPath, HealthTimeoutSeconds: source.HealthTimeoutSeconds,
	})
	if err != nil {
		handleStoreError(w, err)
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = s.store.DeleteApplication(clone.ID)
			_ = s.removeApplicationReleaseArtifacts(clone.ID)
		}
	}()
	if payload.CopyConfiguration {
		if err := s.store.CloneApplicationConfig(source.ID, clone.ID); err != nil {
			s.internalError(w, err)
			return
		}
	}
	if payload.CopyActiveRelease && source.ActiveReleaseID != "" {
		release, err := s.store.ReleaseByID(source.ID, source.ActiveReleaseID)
		if err != nil {
			handleStoreError(w, err)
			return
		}
		input := store.ReleaseInput{Version: release.Version, ImageRef: release.ImageRef, Digest: release.Digest, Notes: "cloned from " + source.Name}
		if release.Kind == "static" {
			artifact, err := s.cloneStaticArtifact(source.ID, clone.ID, release.ArtifactPath)
			if err != nil {
				s.internalError(w, err)
				return
			}
			input.ArtifactPath = artifact
		} else if release.Kind == "container" && release.ArtifactPath != "" {
			artifact, err := s.cloneContainerArtifact(source.ID, clone.ID, release.ArtifactPath)
			if err != nil {
				s.internalError(w, err)
				return
			}
			input.ArtifactPath = artifact
		}
		newRelease, err := s.store.CreateRelease(clone.ID, input)
		if err != nil {
			handleStoreError(w, err)
			return
		}
		if _, err := s.store.ActivateRelease(clone.ID, newRelease.ID); err != nil {
			handleStoreError(w, err)
			return
		}
	}
	cleanup = false
	clone, _ = s.store.ApplicationByID(clone.ID)
	_, _ = s.store.RecordDeployment(store.DeploymentInput{ApplicationID: clone.ID, Action: "clone", Status: "success", ReleaseID: clone.ActiveReleaseID, Message: "application cloned from " + source.ID + "; persistent data starts empty"})
	writeJSON(w, http.StatusCreated, map[string]any{"application": clone, "runtime_error": s.reconcileAfterMutation(clone.ID)})
}

func (s *Server) cloneStaticArtifact(sourceApplicationID, destinationApplicationID, sourceSite string) (string, error) {
	sourceBase := filepath.Clean(filepath.Join(s.config.ReleaseDir, sourceApplicationID))
	sourceSite = filepath.Clean(sourceSite)
	rel, err := filepath.Rel(sourceBase, sourceSite)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("static release artifact is outside its application release directory")
	}
	token, err := randomToken(10)
	if err != nil {
		return "", err
	}
	destination := filepath.Join(s.config.ReleaseDir, destinationApplicationID, "clone-"+token, "site")
	if err := copyDirectory(sourceSite, destination); err != nil {
		_ = os.RemoveAll(filepath.Dir(destination))
		return "", err
	}
	return destination, nil
}

func copyDirectory(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to clone static symlink %s", rel)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported static artifact %s", rel)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := errors.Join(in.Close(), out.Close())
		return errors.Join(copyErr, closeErr)
	})
}
func (s *Server) cloneContainerArtifact(sourceApplicationID, destinationApplicationID, sourceArchive string) (string, error) {
	sourceBase := filepath.Clean(filepath.Join(s.config.ReleaseDir, sourceApplicationID))
	sourceArchive = filepath.Clean(sourceArchive)
	rel, err := filepath.Rel(sourceBase, sourceArchive)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", errors.New("container source artifact is outside its application release directory")
	}
	info, err := os.Stat(sourceArchive)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("container source artifact is not a regular file")
	}
	token, err := randomToken(10)
	if err != nil {
		return "", err
	}
	destinationRoot := filepath.Join(s.config.ReleaseDir, destinationApplicationID, "clone-"+token)
	if err := os.MkdirAll(destinationRoot, 0o700); err != nil {
		return "", err
	}
	destination := filepath.Join(destinationRoot, "source.zip")
	in, err := os.Open(sourceArchive)
	if err != nil {
		_ = os.RemoveAll(destinationRoot)
		return "", err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		in.Close()
		_ = os.RemoveAll(destinationRoot)
		return "", err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := errors.Join(in.Close(), out.Close())
	if copyErr != nil || closeErr != nil {
		_ = os.RemoveAll(destinationRoot)
		return "", errors.Join(copyErr, closeErr)
	}
	return destination, nil
}

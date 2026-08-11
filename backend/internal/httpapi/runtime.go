package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"microgarden/internal/microflowerclient"
	"microgarden/internal/microflowerproto"
	"microgarden/internal/store"
)

func (s *Server) runtimeSpecs() ([]microflowerproto.ApplicationSpec, []string, error) {
	applications, err := s.store.ListApplications()
	if err != nil {
		return nil, nil, err
	}
	specs := make([]microflowerproto.ApplicationSpec, 0, len(applications))
	knownImages := []string{}
	for _, app := range applications {
		domains, err := s.store.ListDomains(app.ID)
		if err != nil {
			return nil, nil, err
		}
		releases, err := s.store.ListReleases(app.ID)
		if err != nil {
			return nil, nil, err
		}
		configuration, err := s.store.ApplicationConfigValues(app.ID)
		if err != nil {
			return nil, nil, err
		}
		spec := microflowerproto.ApplicationSpec{
			ID: app.ID, Name: app.Name, RuntimeType: app.RuntimeType, DesiredState: app.DesiredState, Visibility: app.Visibility,
			PersistentPath: app.PersistentPath, HealthPath: app.HealthPath, HealthTimeoutSeconds: app.HealthTimeoutSeconds,
			Domains: make([]microflowerproto.DomainSpec, 0, len(domains)),
		}
		for _, domain := range domains {
			spec.Domains = append(spec.Domains, microflowerproto.DomainSpec{Hostname: domain.Hostname, Primary: domain.Primary, Enabled: domain.Enabled})
		}
		hasher := sha256.New()
		if app.RuntimeType == "container" {
			_, _ = hasher.Write([]byte("PERSISTENT_PATH\x00" + app.PersistentPath + "\x00"))
		}
		for _, domain := range domains {
			if domain.Primary && domain.Enabled {
				_, _ = hasher.Write([]byte("MICROGARDEN_PRIMARY_DOMAIN\x00" + domain.Hostname + "\x00"))
				break
			}
		}
		for _, entry := range configuration {
			value := entry.Value
			hashValue := entry.Value
			if entry.Kind == "secret" || entry.Kind == "secret_file" {
				if s.config.SecretBox == nil {
					return nil, nil, errors.New("application secret encryption is not configured")
				}
				value, err = s.config.SecretBox.Decrypt(entry.Value)
				if err != nil {
					return nil, nil, err
				}
			}
			if entry.Kind == "secret_file" {
				spec.SecretFiles = append(spec.SecretFiles, microflowerproto.SecretFileSpec{Name: entry.Name, Value: value})
			} else {
				spec.Environment = append(spec.Environment, microflowerproto.EnvironmentSpec{Name: entry.Name, Value: value})
			}
			_, _ = hasher.Write([]byte(entry.Kind + "\x00" + entry.Name + "\x00" + hashValue + "\x00"))
		}
		spec.ConfigHash = hex.EncodeToString(hasher.Sum(nil))
		for _, release := range releases {
			if release.Kind == "container" && release.ImageRef != "" {
				image := release.ImageRef
				if release.Digest != "" && !strings.Contains(image, "@") {
					image += "@" + release.Digest
				}
				knownImages = append(knownImages, image)
			} else if release.Kind == "container" && release.ArtifactPath != "" {
				knownImages = append(knownImages, localBuildImageRef(app.ID, release.ID))
			}
			if release.Active {
				spec.Release = &microflowerproto.ReleaseSpec{ID: release.ID, Kind: release.Kind, ImageRef: release.ImageRef, ArtifactPath: s.runtimeArtifactPath(release), Digest: release.Digest, Version: release.Version}
			}
		}
		specs = append(specs, spec)
	}
	return specs, knownImages, nil
}

func (s *Server) runtimeArtifactPath(release store.Release) string {
	if strings.TrimSpace(release.ArtifactPath) == "" {
		return ""
	}
	base := filepath.Clean(s.config.ReleaseDir)
	target := filepath.Clean(release.ArtifactPath)
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return release.ArtifactPath
	}
	// Microflower interprets relative paths beneath its host-side DATA_ROOT. This
	// avoids leaking the control-plane container's /srv/microgarden path into the
	// host runtime contract.
	return filepath.Join("releases", rel)
}

func localBuildImageRef(applicationID, releaseID string) string {
	applicationID = strings.TrimPrefix(strings.TrimSpace(applicationID), "app_")
	releaseID = strings.TrimPrefix(strings.TrimSpace(releaseID), "rel_")
	return "microgarden.local/" + applicationID + ":" + releaseID
}

func (s *Server) ReconcileRuntime(ctx context.Context, targetApplicationID, restoreSnapshotID string) (microflowerproto.Job, error) {
	if s.microflower == nil || !s.microflower.Configured() {
		return microflowerproto.Job{}, microflowerclient.ErrUnavailable
	}
	specs, knownImages, err := s.runtimeSpecs()
	if err != nil {
		return microflowerproto.Job{}, err
	}
	return s.microflower.Reconcile(ctx, specs, knownImages, s.config.SiteAddress, targetApplicationID, restoreSnapshotID)
}

func (s *Server) recordMicroflowerJobResults(items []microflowerproto.Job) {
	for _, job := range items {
		if job.Result != nil {
			for _, event := range job.Result.DeploymentEvents {
				if _, err := s.store.RecordDeployment(store.DeploymentInput{ID: event.ID, ApplicationID: event.ApplicationID, Action: event.Action, Status: event.Status, ReleaseID: event.ReleaseID, PreviousReleaseID: event.PreviousReleaseID, SnapshotID: event.SnapshotID, ConfigHash: event.ConfigHash, PreviousConfigHash: event.PreviousConfigHash, ContainerID: event.ContainerID, Message: event.Message}); err != nil {
					s.config.Logger.Warn("record async deployment event", "job", job.ID, "application", event.ApplicationID, "error", err)
				}
			}
		}
		if job.ApplicationID == "" || (job.Status != "succeeded" && job.Status != "failed" && job.Status != "cancelled") {
			continue
		}
		app, err := s.store.ApplicationByID(job.ApplicationID)
		if err != nil {
			continue
		}
		input := store.DeploymentInput{ID: "dep_" + job.ID, ApplicationID: job.ApplicationID, Status: job.Status, ReleaseID: app.ActiveReleaseID, Message: job.Message}
		if job.Status != "succeeded" {
			if strings.TrimSpace(job.Error) != "" {
				input.Message = job.Error
			}
			switch job.Kind {
			case "restart":
				input.Action = "restart"
			case "snapshot":
				input.Action = "snapshot"
			case "restore":
				input.Action = "restore"
			case "reset-data":
				input.Action = "reset-data"
			default:
				continue
			}
		} else {
			if job.Result == nil {
				continue
			}
			switch job.Kind {
			case "restart":
				if job.Result.Runtime == nil {
					continue
				}
				input.Action = "restart"
				input.ContainerID = job.Result.Runtime.ContainerID
			case "snapshot":
				if job.Result.Snapshot == nil {
					continue
				}
				input.Action = "snapshot"
				input.SnapshotID = job.Result.Snapshot.ID
			case "restore":
				if job.Result.Snapshot == nil {
					continue
				}
				input.Action = "restore"
				input.SnapshotID = job.Result.Snapshot.ID
			case "reset-data":
				if job.Result.DataReset == nil {
					continue
				}
				input.Action = "reset-data"
				input.SnapshotID = job.Result.DataReset.SnapshotID
			default:
				continue
			}
		}
		if _, err := s.store.RecordDeployment(input); err != nil {
			s.config.Logger.Warn("record async job result", "job", job.ID, "application", job.ApplicationID, "error", err)
		}
	}
}

func (s *Server) HarvestJobResults(ctx context.Context) error {
	if s.microflower == nil || !s.microflower.Configured() {
		return microflowerclient.ErrUnavailable
	}
	items, err := s.microflower.Jobs(ctx, "", 200)
	if err != nil {
		return err
	}
	s.recordMicroflowerJobResults(items)
	return nil
}

func (s *Server) reconcileAfterMutation(applicationID string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := s.ReconcileRuntime(ctx, applicationID, "")
	if err != nil {
		if strings.Contains(err.Error(), "active job") || strings.Contains(err.Error(), "already active") {
			return ""
		}
		if !errors.Is(err, microflowerclient.ErrUnavailable) {
			s.config.Logger.Warn("runtime reconciliation queue failed", "error", err)
		}
		return err.Error()
	}
	return ""
}

func (s *Server) runtimeAgentHealth(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	health, err := s.microflower.Health(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"runtime_agent": map[string]any{"status": "disconnected", "error": err.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runtime_agent": health})
}

func (s *Server) applicationRuntime(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	status, err := s.microflower.Status(ctx, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"runtime": map[string]any{"application_id": r.PathValue("id"), "state": "unknown", "error": err.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runtime": status})
}

func (s *Server) restartApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.DesiredState != "running" {
		writeError(w, http.StatusConflict, "application desired state must be running before restart")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	job, err := s.microflower.Restart(ctx, app.ID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) applicationJobs(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.microflower.Jobs(ctx, r.PathValue("id"), limit)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.recordMicroflowerJobResults(items)
	writeJSON(w, http.StatusOK, map[string]any{"jobs": items})
}

func (s *Server) microflowerJobs(w http.ResponseWriter, r *http.Request, _ store.User) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.microflower.Jobs(ctx, "", limit)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.recordMicroflowerJobResults(items)
	writeJSON(w, http.StatusOK, map[string]any{"jobs": items})
}

func (s *Server) microflowerJob(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	item, err := s.microflower.Job(ctx, r.PathValue("job"))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.recordMicroflowerJobResults([]microflowerproto.Job{item})
	writeJSON(w, http.StatusOK, map[string]any{"job": item})
}

func (s *Server) microflowerJobEvents(w http.ResponseWriter, r *http.Request, _ store.User) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.microflower.JobEvents(ctx, r.PathValue("job"), after, limit)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": items})
}

func (s *Server) cancelMicroflowerJob(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	item, err := s.microflower.CancelJob(ctx, r.PathValue("job"))
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": item})
}

func (s *Server) applicationLogs(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	logs, err := s.microflower.Logs(ctx, r.PathValue("id"), tail)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

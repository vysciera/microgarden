package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"microgarden/internal/agentproto"
	"microgarden/internal/runtimeclient"
	"microgarden/internal/store"
)

func (s *Server) runtimeSpecs() ([]agentproto.ApplicationSpec, error) {
	applications, err := s.store.ListApplications()
	if err != nil {
		return nil, err
	}
	specs := make([]agentproto.ApplicationSpec, 0, len(applications))
	for _, app := range applications {
		domains, err := s.store.ListDomains(app.ID)
		if err != nil {
			return nil, err
		}
		releases, err := s.store.ListReleases(app.ID)
		if err != nil {
			return nil, err
		}
		configuration, err := s.store.ApplicationConfigValues(app.ID)
		if err != nil {
			return nil, err
		}
		spec := agentproto.ApplicationSpec{
			ID:             app.ID,
			Name:           app.Name,
			RuntimeType:    app.RuntimeType,
			DesiredState:   app.DesiredState,
			Visibility:     app.Visibility,
			PersistentPath: app.PersistentPath,
			Domains:        make([]agentproto.DomainSpec, 0, len(domains)),
		}
		for _, domain := range domains {
			spec.Domains = append(spec.Domains, agentproto.DomainSpec{Hostname: domain.Hostname, Primary: domain.Primary, Enabled: domain.Enabled})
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
			if entry.Kind == "secret" || entry.Kind == "secret_file" {
				if s.config.SecretBox == nil {
					return nil, errors.New("application secret encryption is not configured")
				}
				value, err = s.config.SecretBox.Decrypt(entry.Value)
				if err != nil {
					return nil, err
				}
			}
			if entry.Kind == "secret_file" {
				spec.SecretFiles = append(spec.SecretFiles, agentproto.SecretFileSpec{Name: entry.Name, Value: value})
			} else {
				spec.Environment = append(spec.Environment, agentproto.EnvironmentSpec{Name: entry.Name, Value: value})
			}
			_, _ = hasher.Write([]byte(entry.Kind + "\x00" + entry.Name + "\x00" + value + "\x00"))
		}
		spec.ConfigHash = hex.EncodeToString(hasher.Sum(nil))
		for _, release := range releases {
			if release.Active {
				spec.Release = &agentproto.ReleaseSpec{ID: release.ID, Kind: release.Kind, ImageRef: release.ImageRef, ArtifactPath: release.ArtifactPath, Digest: release.Digest, Version: release.Version}
				break
			}
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func (s *Server) ReconcileRuntime(ctx context.Context) (agentproto.ReconcileResponse, error) {
	if s.agent == nil || !s.agent.Configured() {
		return agentproto.ReconcileResponse{}, runtimeclient.ErrUnavailable
	}
	specs, err := s.runtimeSpecs()
	if err != nil {
		return agentproto.ReconcileResponse{}, err
	}
	return s.agent.Reconcile(ctx, specs)
}

func (s *Server) reconcileAfterMutation(applicationID string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := s.ReconcileRuntime(ctx)
	if err != nil {
		if !errors.Is(err, runtimeclient.ErrUnavailable) {
			s.config.Logger.Warn("runtime reconciliation failed", "error", err)
		}
		return err.Error()
	}
	if applicationID != "" {
		for _, status := range result.Statuses {
			if status.ApplicationID == applicationID && status.Error != "" {
				return status.Error
			}
		}
	}
	return result.RouteError
}

func (s *Server) runtimeAgentHealth(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	health, err := s.agent.Health(ctx)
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
	status, err := s.agent.Status(ctx, r.PathValue("id"))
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
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	status, err := s.agent.Restart(ctx, app.ID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runtime": status})
}

func (s *Server) applicationLogs(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	logs, err := s.agent.Logs(ctx, r.PathValue("id"), tail)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

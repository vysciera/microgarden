package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"microgarden/internal/store"
)

type applicationPayload struct {
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	Description    string `json:"description"`
	RuntimeType    string `json:"runtime_type"`
	Visibility     string `json:"visibility"`
	PrimaryDomain  string `json:"primary_domain"`
	PersistentPath string `json:"persistent_path"`
}

func applicationInput(p applicationPayload) store.ApplicationInput {
	return store.ApplicationInput{Name: p.Name, Slug: p.Slug, Description: p.Description, RuntimeType: p.RuntimeType, Visibility: p.Visibility, PrimaryDomain: p.PrimaryDomain, PersistentPath: p.PersistentPath}
}
func (s *Server) summary(w http.ResponseWriter, r *http.Request, _ store.User) {
	value, err := s.store.Summary()
	if err != nil {
		s.internalError(w, err)
		return
	}
	runtimeAgent := map[string]any{"status": "disconnected"}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	if health, err := s.agent.Health(ctx); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"summary": value, "runtime_agent": health})
		return
	} else {
		runtimeAgent["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": value, "runtime_agent": runtimeAgent})
}
func (s *Server) listApplications(w http.ResponseWriter, _ *http.Request, _ store.User) {
	items, err := s.store.ListApplications()
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applications": items})
}
func (s *Server) getApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	domains, _ := s.store.ListDomains(app.ID)
	releases, _ := s.store.ListReleases(app.ID)
	configuration, _ := s.store.ListApplicationConfig(app.ID)
	runtime := map[string]any{"application_id": app.ID, "state": "unknown"}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if status, err := s.agent.Status(ctx, app.ID); err == nil {
		app.RuntimeStatus = status.State
		writeJSON(w, http.StatusOK, map[string]any{"application": app, "domains": domains, "releases": releases, "configuration": configuration, "runtime": status})
		return
	} else {
		runtime["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app, "domains": domains, "releases": releases, "configuration": configuration, "runtime": runtime})
}
func (s *Server) createApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p applicationPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.isManagementDomain(p.PrimaryDomain) {
		writeError(w, http.StatusConflict, "application domain cannot use the Microgarden management hostname")
		return
	}
	app, err := s.store.CreateApplication(applicationInput(p))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"application": app, "runtime_error": s.reconcileAfterMutation(app.ID)})
}
func (s *Server) updateApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p applicationPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.isManagementDomain(p.PrimaryDomain) {
		writeError(w, http.StatusConflict, "application domain cannot use the Microgarden management hostname")
		return
	}
	app, err := s.store.UpdateApplication(r.PathValue("id"), applicationInput(p))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app, "runtime_error": s.reconcileAfterMutation(app.ID)})
}
func (s *Server) deleteApplication(w http.ResponseWriter, r *http.Request, _ store.User) {
	applicationID := r.PathValue("id")
	if err := s.store.DeleteApplication(applicationID); err != nil {
		handleStoreError(w, err)
		return
	}
	if err := s.removeApplicationReleaseArtifacts(applicationID); err != nil {
		s.config.Logger.Warn("remove application release artifacts", "application", applicationID, "error", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "application deleted", "runtime_error": s.reconcileAfterMutation("")})
}

type statePayload struct {
	State string `json:"state"`
}

func (s *Server) setApplicationState(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p statePayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	app, err := s.store.SetDesiredState(r.PathValue("id"), p.State)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app, "runtime_error": s.reconcileAfterMutation(app.ID)})
}

type domainPayload struct {
	Hostname string `json:"hostname"`
	Primary  bool   `json:"primary"`
}

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request, _ store.User) {
	items, err := s.store.ListDomains(r.PathValue("id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"domains": items})
}
func (s *Server) addDomain(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p domainPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.isManagementDomain(p.Hostname) {
		writeError(w, http.StatusConflict, "application domain cannot use the Microgarden management hostname")
		return
	}
	item, err := s.store.AddDomain(r.PathValue("id"), p.Hostname, p.Primary)
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"domain": item, "runtime_error": s.reconcileAfterMutation(r.PathValue("id"))})
}
func (s *Server) setPrimaryDomain(w http.ResponseWriter, r *http.Request, _ store.User) {
	if err := s.store.SetPrimaryDomain(r.PathValue("id"), r.PathValue("domain")); err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "primary domain updated", "runtime_error": s.reconcileAfterMutation(r.PathValue("id"))})
}
func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request, _ store.User) {
	if err := s.store.DeleteDomain(r.PathValue("id"), r.PathValue("domain")); err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "domain deleted", "runtime_error": s.reconcileAfterMutation(r.PathValue("id"))})
}

type releasePayload struct {
	Version      string `json:"version"`
	ImageRef     string `json:"image_ref"`
	ArtifactPath string `json:"artifact_path"`
	Digest       string `json:"digest"`
	Notes        string `json:"notes"`
}

func (s *Server) listReleases(w http.ResponseWriter, r *http.Request, _ store.User) {
	items, err := s.store.ListReleases(r.PathValue("id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"releases": items})
}
func (s *Server) createRelease(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType == "static" {
		writeError(w, http.StatusUnprocessableEntity, "static releases must be uploaded as ZIP archives")
		return
	}
	var p releasePayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.store.CreateRelease(app.ID, store.ReleaseInput{Version: p.Version, ImageRef: p.ImageRef, ArtifactPath: p.ArtifactPath, Digest: p.Digest, Notes: p.Notes})
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"release": item})
}
func (s *Server) activateRelease(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ActivateRelease(r.PathValue("id"), r.PathValue("release"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app, "runtime_error": s.reconcileAfterMutation(app.ID)})
}
func (s *Server) deleteRelease(w http.ResponseWriter, r *http.Request, _ store.User) {
	item, err := s.store.ReleaseByID(r.PathValue("id"), r.PathValue("release"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if err := s.store.DeleteRelease(r.PathValue("id"), r.PathValue("release")); err != nil {
		handleStoreError(w, err)
		return
	}
	if item.Kind == "static" && item.ArtifactPath != "" {
		if err := s.removeStaticReleaseArtifact(item.ApplicationID, item.ArtifactPath); err != nil {
			s.config.Logger.Warn("remove static release artifact", "release", item.ID, "error", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "release deleted"})
}

func handleStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrSlugTaken):
		writeError(w, http.StatusConflict, "slug is already in use")
	case errors.Is(err, store.ErrDomainTaken):
		writeError(w, http.StatusConflict, "domain is already assigned")
	case errors.Is(err, store.ErrVersionTaken):
		writeError(w, http.StatusConflict, "release version already exists")
	case errors.Is(err, store.ErrActiveRelease):
		writeError(w, http.StatusConflict, "active release cannot be deleted")
	case errors.Is(err, store.ErrRuntimeLocked):
		writeError(w, http.StatusConflict, "runtime type cannot change after release records exist")
	case errors.Is(err, store.ErrPrimaryDomain):
		writeError(w, http.StatusConflict, "primary domain cannot be deleted; make another domain primary first")
	default:
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "must") || strings.Contains(message, "require") || strings.Contains(message, "invalid") {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func (s *Server) isManagementDomain(hostname string) bool {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
	management := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s.config.SiteAddress), "."))
	return host == management || strings.HasSuffix(host, "."+management)
}

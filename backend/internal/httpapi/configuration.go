package httpapi

import (
	"net/http"

	"microgarden/internal/store"
)

type configPayload struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func (s *Server) listApplicationConfig(w http.ResponseWriter, r *http.Request, _ store.User) {
	if _, err := s.store.ApplicationByID(r.PathValue("id")); err != nil {
		handleStoreError(w, err)
		return
	}
	items, err := s.store.ListApplicationConfig(r.PathValue("id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configuration": items})
}

func (s *Server) upsertApplicationConfig(w http.ResponseWriter, r *http.Request, _ store.User) {
	app, err := s.store.ApplicationByID(r.PathValue("id"))
	if err != nil {
		handleStoreError(w, err)
		return
	}
	if app.RuntimeType != "container" {
		writeError(w, http.StatusConflict, "application configuration is available only for container runtimes")
		return
	}
	var p configPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	value := p.Value
	if p.Kind == "secret" || p.Kind == "secret_file" {
		if s.config.SecretBox == nil {
			writeError(w, http.StatusServiceUnavailable, "application secret encryption is not configured")
			return
		}
		encrypted, err := s.config.SecretBox.Encrypt(value)
		if err != nil {
			s.internalError(w, err)
			return
		}
		value = encrypted
	}
	item, err := s.store.UpsertApplicationConfig(app.ID, store.ApplicationConfigInput{Name: p.Name, Kind: p.Kind, Value: value})
	if err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configuration": item, "runtime_error": s.reconcileAfterMutation(app.ID)})
}

func (s *Server) deleteApplicationConfig(w http.ResponseWriter, r *http.Request, _ store.User) {
	if err := s.store.DeleteApplicationConfig(r.PathValue("id"), r.PathValue("config")); err != nil {
		handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "configuration removed", "runtime_error": s.reconcileAfterMutation(r.PathValue("id"))})
}

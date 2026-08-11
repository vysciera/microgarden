package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"microgarden/internal/store"
)

type infrastructureContentPayload struct {
	ID      string `json:"id,omitempty"`
	Content string `json:"content"`
}

func (s *Server) microflowerHealth(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	health, err := s.microflower.Health(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"microflower": map[string]any{"status": "disconnected", "error": err.Error()}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"microflower": health})
}

func (s *Server) listInfrastructureStacks(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	value, err := s.microflower.Stacks(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (s *Server) getInfrastructureStack(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	value, err := s.microflower.Stack(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stack": value})
}

func (s *Server) createInfrastructureStack(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p infrastructureContentPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p.ID = strings.TrimSpace(p.ID)
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	value, err := s.microflower.CreateStack(ctx, p.ID, p.Content)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"stack": value})
}

func (s *Server) saveInfrastructureCompose(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p infrastructureContentPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	value, err := s.microflower.SaveStackCompose(ctx, r.PathValue("id"), p.Content)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stack": value})
}

func (s *Server) infrastructureStackAction(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	var output string
	var err error
	switch r.PathValue("action") {
	case "apply":
		value, callErr := s.microflower.ApplyStack(ctx, r.PathValue("id"))
		output, err = value.Output, callErr
	case "stop":
		value, callErr := s.microflower.StopStack(ctx, r.PathValue("id"))
		output, err = value.Output, callErr
	case "restart":
		value, callErr := s.microflower.RestartStack(ctx, r.PathValue("id"))
		output, err = value.Output, callErr
	default:
		writeError(w, http.StatusNotFound, "unknown infrastructure action")
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": output})
}

func (s *Server) infrastructureStackLogs(w http.ResponseWriter, r *http.Request, _ store.User) {
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	logs, err := s.microflower.StackLogs(ctx, r.PathValue("id"), tail)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) infrastructureCaddy(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	value, err := s.microflower.CaddyFiles(ctx)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (s *Server) saveInfrastructureCaddy(w http.ResponseWriter, r *http.Request, _ store.User) {
	var p infrastructureContentPayload
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	value, err := s.microflower.SaveCaddyFile(ctx, strings.TrimSpace(p.ID), p.Content)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": value})
}

func (s *Server) reloadInfrastructureCaddy(w http.ResponseWriter, r *http.Request, _ store.User) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	value, err := s.microflower.ReloadCaddy(ctx)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

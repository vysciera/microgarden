package runtimeagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"microgarden/internal/agentproto"
)

type HTTPServer struct {
	agent  *Agent
	logger *slog.Logger
	mux    *http.ServeMux
}

func NewHTTPServer(agent *Agent, logger *slog.Logger) *HTTPServer {
	if logger == nil {
		logger = slog.Default()
	}
	s := &HTTPServer{agent: agent, logger: logger, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /v1/health", s.health)
	s.mux.HandleFunc("POST /v1/reconcile", s.reconcile)
	s.mux.HandleFunc("GET /v1/applications/{id}/status", s.status)
	s.mux.HandleFunc("POST /v1/applications/{id}/restart", s.restart)
	s.mux.HandleFunc("GET /v1/applications/{id}/logs", s.logs)
	s.mux.HandleFunc("GET /v1/applications/{id}/storage", s.storage)
	s.mux.HandleFunc("POST /v1/applications/{id}/snapshots", s.snapshot)
	s.mux.HandleFunc("POST /v1/applications/{id}/snapshots/{snapshot}/restore", s.restoreSnapshot)
	s.mux.HandleFunc("POST /v1/cleanup", s.cleanup)
	return s
}

func (s *HTTPServer) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		s.mux.ServeHTTP(w, r)
	})
}

func (s *HTTPServer) health(w http.ResponseWriter, r *http.Request) {
	writeAgentJSON(w, http.StatusOK, s.agent.Health(r.Context()))
}

func (s *HTTPServer) reconcile(w http.ResponseWriter, r *http.Request) {
	var request agentproto.ReconcileRequest
	if err := decodeAgentJSON(r, &request); err != nil {
		writeAgentError(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	result := s.agent.Reconcile(ctx, request.Applications, request.KnownImages)
	writeAgentJSON(w, http.StatusOK, result)
}

func (s *HTTPServer) status(w http.ResponseWriter, r *http.Request) {
	value, err := s.agent.Status(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAgentError(w, http.StatusNotFound, err)
		return
	}
	writeAgentJSON(w, http.StatusOK, value)
}

func (s *HTTPServer) restart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	value, err := s.agent.Restart(ctx, r.PathValue("id"))
	if err != nil {
		writeAgentError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAgentJSON(w, http.StatusOK, value)
}

func (s *HTTPServer) logs(w http.ResponseWriter, r *http.Request) {
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail < 1 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	value, err := s.agent.Logs(r.Context(), r.PathValue("id"), tail)
	if err != nil {
		writeAgentError(w, http.StatusNotFound, err)
		return
	}
	writeAgentJSON(w, http.StatusOK, agentproto.LogsResponse{ApplicationID: r.PathValue("id"), Logs: value})
}

func (s *HTTPServer) storage(w http.ResponseWriter, r *http.Request) {
	value, err := s.agent.Storage(r.PathValue("id"))
	if err != nil {
		writeAgentError(w, http.StatusNotFound, err)
		return
	}
	writeAgentJSON(w, http.StatusOK, value)
}

func (s *HTTPServer) snapshot(w http.ResponseWriter, r *http.Request) {
	var request agentproto.SnapshotRequest
	if r.ContentLength != 0 {
		if err := decodeAgentJSON(r, &request); err != nil {
			writeAgentError(w, http.StatusBadRequest, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	value, err := s.agent.Snapshot(ctx, r.PathValue("id"), request.Reason)
	if err != nil {
		writeAgentError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAgentJSON(w, http.StatusCreated, value)
}

func (s *HTTPServer) restoreSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	value, err := s.agent.RestoreSnapshot(ctx, r.PathValue("id"), r.PathValue("snapshot"))
	if err != nil {
		writeAgentError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAgentJSON(w, http.StatusOK, value)
}

func (s *HTTPServer) cleanup(w http.ResponseWriter, r *http.Request) {
	var request agentproto.CleanupRequest
	if err := decodeAgentJSON(r, &request); err != nil {
		writeAgentError(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	writeAgentJSON(w, http.StatusOK, s.agent.Cleanup(ctx, request.KnownImages))
}

func decodeAgentJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain one JSON value")
		}
		return err
	}
	return nil
}

func writeAgentJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAgentError(w http.ResponseWriter, status int, err error) {
	message := strings.TrimSpace(err.Error())
	if message == "" {
		message = http.StatusText(status)
	}
	writeAgentJSON(w, status, map[string]string{"error": message})
}

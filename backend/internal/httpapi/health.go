package httpapi

import (
	"context"
	"net/http"
	"os"
	"time"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "microgarden", "version": s.config.Version, "commit": s.config.Commit, "uptime_seconds": int64(time.Since(s.startedAt).Seconds())})
}
func (s *Server) ready(w http.ResponseWriter, _ *http.Request) {
	if err := s.store.IntegrityCheck(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "database": err.Error()})
		return
	}
	file, err := os.CreateTemp(s.config.DataDir, ".ready-")
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "storage": "not writable"})
		return
	}
	name := file.Name()
	_ = file.Close()
	_ = os.Remove(name)
	microflower := map[string]any{"status": "disconnected"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if health, err := s.microflower.Health(ctx); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "schema_version": s.store.SchemaVersion(), "microflower": health, "runtime_agent": health})
		return
	} else {
		microflower["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "schema_version": s.store.SchemaVersion(), "microflower": microflower, "runtime_agent": microflower})
}

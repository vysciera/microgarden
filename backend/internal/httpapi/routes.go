package httpapi

import (
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"microgarden/internal/auth"
	"microgarden/internal/microflowerclient"
	"microgarden/internal/secretbox"
	"microgarden/internal/store"
)

type Config struct {
	SetupToken        string
	AppEnv            string
	DataDir           string
	ReleaseDir        string
	BaseURL           string
	SiteAddress       string
	Logger            *slog.Logger
	StaticFS          fs.FS
	Version           string
	Commit            string
	MicroflowerSocket string
	SecretBox         *secretbox.Box
}

type Server struct {
	config      Config
	store       *store.Store
	sessions    *auth.SessionManager
	mux         *http.ServeMux
	startedAt   time.Time
	limiter     *rateLimiter
	microflower *microflowerclient.Client
}

func New(config Config, st *store.Store, sessions *auth.SessionManager) *Server {
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.Version == "" {
		config.Version = "1.0.0"
	}
	if config.Commit == "" {
		config.Commit = "unknown"
	}
	s := &Server{config: config, store: st, sessions: sessions, mux: http.NewServeMux(), startedAt: time.Now().UTC(), limiter: newRateLimiter(), microflower: microflowerclient.New(config.MicroflowerSocket)}
	s.routes()
	return s
}
func (s *Server) Handler() http.Handler {
	return s.recoverPanic(s.securityHeaders(s.csrfCookie(s.logRequests(s.mux))))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.health)
	s.mux.HandleFunc("GET /api/healthz", s.health)
	s.mux.HandleFunc("GET /api/readyz", s.ready)
	s.mux.HandleFunc("GET /api/session", s.getSession)
	s.mux.HandleFunc("POST /api/register", s.rateLimit("register", 5, 15*time.Minute, s.requireCSRF(s.register)))
	s.mux.HandleFunc("POST /api/login", s.rateLimit("login", 8, 15*time.Minute, s.requireCSRF(s.login)))
	s.mux.HandleFunc("POST /api/logout", s.requireCSRF(s.logout))
	s.mux.HandleFunc("POST /api/password-reset/verify", s.rateLimit("password-reset-verify", 6, 15*time.Minute, s.requireCSRF(s.passwordResetVerify)))
	s.mux.HandleFunc("POST /api/password-reset", s.rateLimit("password-reset", 4, 15*time.Minute, s.requireCSRF(s.passwordReset)))

	s.mux.HandleFunc("GET /api/summary", s.requireUser(s.summary))
	s.mux.HandleFunc("GET /api/microflower", s.requireUser(s.microflowerHealth))
	s.mux.HandleFunc("POST /api/microflower/cleanup", s.requireCSRF(s.requireUser(s.cleanupRuntime)))
	// v1.0 compatibility aliases; remove after all deployed clients use /api/microflower.
	s.mux.HandleFunc("GET /api/runtime-agent", s.requireUser(s.runtimeAgentHealth))
	s.mux.HandleFunc("POST /api/runtime-agent/cleanup", s.requireCSRF(s.requireUser(s.cleanupRuntime)))
	s.mux.HandleFunc("GET /api/infrastructure/stacks", s.requireUser(s.listInfrastructureStacks))
	s.mux.HandleFunc("POST /api/infrastructure/stacks", s.requireCSRF(s.requireUser(s.createInfrastructureStack)))
	s.mux.HandleFunc("GET /api/infrastructure/stacks/{id}", s.requireUser(s.getInfrastructureStack))
	s.mux.HandleFunc("PUT /api/infrastructure/stacks/{id}/compose", s.requireCSRF(s.requireUser(s.saveInfrastructureCompose)))
	s.mux.HandleFunc("POST /api/infrastructure/stacks/{id}/{action}", s.requireCSRF(s.requireUser(s.infrastructureStackAction)))
	s.mux.HandleFunc("GET /api/infrastructure/stacks/{id}/logs", s.requireUser(s.infrastructureStackLogs))
	s.mux.HandleFunc("GET /api/infrastructure/caddy", s.requireUser(s.infrastructureCaddy))
	s.mux.HandleFunc("PUT /api/infrastructure/caddy", s.requireCSRF(s.requireUser(s.saveInfrastructureCaddy)))
	s.mux.HandleFunc("POST /api/infrastructure/caddy/reload", s.requireCSRF(s.requireUser(s.reloadInfrastructureCaddy)))
	s.mux.HandleFunc("GET /api/applications", s.requireUser(s.listApplications))
	s.mux.HandleFunc("POST /api/applications", s.requireCSRF(s.requireUser(s.createApplication)))
	s.mux.HandleFunc("GET /api/applications/{id}", s.requireUser(s.getApplication))
	s.mux.HandleFunc("PUT /api/applications/{id}", s.requireCSRF(s.requireUser(s.updateApplication)))
	s.mux.HandleFunc("DELETE /api/applications/{id}", s.requireCSRF(s.requireUser(s.deleteApplication)))
	s.mux.HandleFunc("POST /api/applications/{id}/clone", s.requireCSRF(s.requireUser(s.cloneApplication)))
	s.mux.HandleFunc("POST /api/applications/{id}/state", s.requireCSRF(s.requireUser(s.setApplicationState)))
	s.mux.HandleFunc("GET /api/applications/{id}/runtime", s.requireUser(s.applicationRuntime))
	s.mux.HandleFunc("POST /api/applications/{id}/restart", s.requireCSRF(s.requireUser(s.restartApplication)))
	s.mux.HandleFunc("GET /api/applications/{id}/logs", s.requireUser(s.applicationLogs))
	s.mux.HandleFunc("GET /api/applications/{id}/jobs", s.requireUser(s.applicationJobs))
	s.mux.HandleFunc("POST /api/applications/{id}/data/reset", s.requireCSRF(s.requireUser(s.resetApplicationData)))
	s.mux.HandleFunc("GET /api/jobs", s.requireUser(s.microflowerJobs))
	s.mux.HandleFunc("GET /api/jobs/{job}", s.requireUser(s.microflowerJob))
	s.mux.HandleFunc("GET /api/jobs/{job}/events", s.requireUser(s.microflowerJobEvents))
	s.mux.HandleFunc("POST /api/jobs/{job}/cancel", s.requireCSRF(s.requireUser(s.cancelMicroflowerJob)))
	s.mux.HandleFunc("GET /api/applications/{id}/domains", s.requireUser(s.listDomains))
	s.mux.HandleFunc("POST /api/applications/{id}/domains", s.requireCSRF(s.requireUser(s.addDomain)))
	s.mux.HandleFunc("PUT /api/applications/{id}/domains/{domain}/primary", s.requireCSRF(s.requireUser(s.setPrimaryDomain)))
	s.mux.HandleFunc("DELETE /api/applications/{id}/domains/{domain}", s.requireCSRF(s.requireUser(s.deleteDomain)))
	s.mux.HandleFunc("GET /api/applications/{id}/configuration", s.requireUser(s.listApplicationConfig))
	s.mux.HandleFunc("POST /api/applications/{id}/configuration", s.requireCSRF(s.requireUser(s.upsertApplicationConfig)))
	s.mux.HandleFunc("DELETE /api/applications/{id}/configuration/{config}", s.requireCSRF(s.requireUser(s.deleteApplicationConfig)))
	s.mux.HandleFunc("POST /api/applications/{id}/configuration/import", s.requireCSRF(s.requireUser(s.importApplicationEnv)))
	s.mux.HandleFunc("GET /api/applications/{id}/configuration/export", s.requireUser(s.exportApplicationEnv))
	s.mux.HandleFunc("GET /api/applications/{id}/storage", s.requireUser(s.applicationStorage))
	s.mux.HandleFunc("POST /api/applications/{id}/snapshots", s.requireCSRF(s.requireUser(s.createApplicationSnapshot)))
	s.mux.HandleFunc("POST /api/applications/{id}/snapshots/{snapshot}/restore", s.requireCSRF(s.requireUser(s.restoreApplicationSnapshot)))
	s.mux.HandleFunc("GET /api/applications/{id}/deployments", s.requireUser(s.listApplicationDeployments))
	s.mux.HandleFunc("POST /api/applications/{id}/deployments/{deployment}/rollback", s.requireCSRF(s.requireUser(s.rollbackDeployment)))
	s.mux.HandleFunc("GET /api/applications/{id}/releases", s.requireUser(s.listReleases))
	s.mux.HandleFunc("POST /api/applications/{id}/releases", s.requireCSRF(s.requireUser(s.createRelease)))
	s.mux.HandleFunc("POST /api/applications/{id}/releases/static", s.requireCSRF(s.requireUser(s.uploadStaticRelease)))
	s.mux.HandleFunc("POST /api/applications/{id}/releases/container", s.requireCSRF(s.requireUser(s.uploadContainerRelease)))
	s.mux.HandleFunc("PUT /api/applications/{id}/releases/{release}/activate", s.requireCSRF(s.requireUser(s.activateRelease)))
	s.mux.HandleFunc("DELETE /api/applications/{id}/releases/{release}", s.requireCSRF(s.requireUser(s.deleteRelease)))

	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "API route not found")
	})
	s.mux.HandleFunc("/", s.serveSPA)
}

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	if s.config.StaticFS == nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>microgarden</title><link rel="icon" href="/microgarden-favicon.jpg" type="image/jpeg"><link rel="alternate icon" href="/favicon.ico"><style>html,body{margin:0;width:100%;height:100%;background:#fff}body{display:grid;place-items:center}.o{display:grid;justify-items:center;gap:12px;font:16px "Courier New",Courier,monospace;color:#111}.o img{display:block;width:auto;height:auto}</style></head><body><div class="o"><img src="/him.png" alt=""><div>yeah?</div></div></body></html>`))
		return
	}
	if r.URL.Path == "/him.png" {
		data, err := fs.ReadFile(s.config.StaticFS, "him.png")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(data)
		return
	}
	requested := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if requested == "." || requested == "" {
		requested = "index.html"
	}
	if data, err := fs.ReadFile(s.config.StaticFS, requested); err == nil {
		if kind := mime.TypeByExtension(path.Ext(requested)); kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		if requested != "index.html" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		_, _ = w.Write(data)
		return
	}
	data, err := fs.ReadFile(s.config.StaticFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

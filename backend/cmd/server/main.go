package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"microgarden/internal/auth"
	"microgarden/internal/httpapi"
	"microgarden/internal/secretbox"
	"microgarden/internal/store"
)

//go:embed webdist/*
var embeddedFrontend embed.FS

var (
	version = "1.3.0"
	commit  = "unknown"
)

type backupManifest struct {
	Version   int               `json:"version"`
	CreatedAt time.Time         `json:"created_at"`
	Files     map[string]string `json:"files"`
}

func main() {
	syscall.Umask(0o077)
	logger := configureLogger()
	dataDir := env("DATA_DIR", "./data")
	releaseDir := env("RELEASES_DIR", filepath.Join(filepath.Dir(dataDir), "releases"))
	databasePath := filepath.Join(dataDir, "microgarden.sqlite")

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "verify-backup":
			if len(os.Args) < 3 {
				fatal(logger, "verify-backup requires a backup directory")
			}
			if err := verifyBackup(os.Args[2]); err != nil {
				logger.Error("backup verification failed", "error", err)
				os.Exit(1)
			}
			logger.Info("backup verified", "path", os.Args[2])
			return
		case "restore-backup":
			if len(os.Args) < 3 {
				fatal(logger, "restore-backup requires a backup directory")
			}
			if err := restoreBackup(dataDir, os.Args[2]); err != nil {
				logger.Error("backup restore failed", "error", err)
				os.Exit(1)
			}
			logger.Info("backup restored", "path", os.Args[2])
			return
		case "backup":
			st, err := store.Open(databasePath)
			if err != nil {
				fatal(logger, "open database: "+err.Error())
			}
			defer st.Close()
			root := filepath.Join(dataDir, "backups")
			if len(os.Args) > 2 {
				root = os.Args[2]
			}
			path, err := createBackup(st, root)
			if err != nil {
				logger.Error("backup failed", "error", err)
				os.Exit(1)
			}
			logger.Info("backup complete", "path", path)
			return
		default:
			fatal(logger, "unknown command: "+os.Args[1])
		}
	}

	appEnv := strings.ToLower(env("APP_ENV", "development"))
	if appEnv != "development" && appEnv != "test" && appEnv != "production" {
		fatal(logger, "APP_ENV must be development, test, or production")
	}
	production := appEnv == "production"
	addr := env("ADDR", ":8080")
	baseURL := strings.TrimSpace(os.Getenv("BASE_URL"))
	siteAddress := strings.TrimSpace(os.Getenv("SITE_ADDRESS"))
	secret := os.Getenv("SESSION_SECRET")
	setupToken := os.Getenv("SETUP_TOKEN")
	microflowerSocket := env("MICROFLOWER_SOCKET", "/run/microflower/microflower.sock")
	envKeyFile := env("ENV_KEY_FILE", "/run/secrets/env_key")
	cookieSecure := boolEnv("COOKIE_SECURE", production)

	if production {
		if len(secret) < 32 {
			fatal(logger, "SESSION_SECRET must contain at least 32 characters in production")
		}
		parsed, err := url.Parse(baseURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
			fatal(logger, "BASE_URL must be an HTTPS origin without a path, query, or fragment")
		}
		if siteAddress == "" || strings.Contains(siteAddress, "://") || strings.ContainsAny(siteAddress, "/?#") {
			fatal(logger, "SITE_ADDRESS must contain only the deployed hostname")
		}
		if !strings.EqualFold(parsed.Hostname(), siteAddress) {
			fatal(logger, "SITE_ADDRESS must match the hostname in BASE_URL")
		}
		if !cookieSecure {
			fatal(logger, "COOKIE_SECURE must be true in production")
		}
	} else {
		if len(secret) < 32 {
			secret = "development-only-session-secret-change-me"
			logger.Warn("using development session secret")
		}
		if baseURL == "" {
			baseURL = defaultBaseURL(addr)
		}
	}

	for _, dir := range []string{dataDir, filepath.Join(dataDir, "backups"), releaseDir} {
		if err := ensureWritableDirectory(dir); err != nil {
			fatal(logger, fmt.Sprintf("%s is not writable: %v", dir, err))
		}
	}

	st, err := store.Open(databasePath)
	if err != nil {
		fatal(logger, "open database: "+err.Error())
	}
	defer st.Close()
	if production && st.UserCount() == 0 && len(setupToken) < 24 {
		fatal(logger, "SETUP_TOKEN must contain at least 24 characters until the owner account is created")
	}

	box, err := secretbox.FromFile(envKeyFile)
	if err != nil {
		if production {
			fatal(logger, "load environment encryption key: "+err.Error())
		}
		logger.Warn("application secrets disabled", "error", err)
	}
	sessions, err := auth.NewSessionManager(secret, cookieSecure)
	if err != nil {
		fatal(logger, "configure sessions: "+err.Error())
	}
	sessions.SetLifetime(durationEnv("SESSION_DURATION", 30*24*time.Hour))
	staticFS, err := fs.Sub(embeddedFrontend, "webdist")
	if err != nil {
		fatal(logger, "load embedded frontend: "+err.Error())
	}
	server := httpapi.New(httpapi.Config{SetupToken: setupToken, AppEnv: appEnv, DataDir: dataDir, ReleaseDir: releaseDir, BaseURL: baseURL, SiteAddress: siteAddress, Logger: logger, StaticFS: staticFS, Version: version, Commit: commit, MicroflowerSocket: microflowerSocket, SecretBox: box}, st, sessions)

	httpServer := &http.Server{Addr: addr, Handler: server.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, WriteTimeout: 20 * time.Minute, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 1 << 20}
	ctx, cancelBackups := context.WithCancel(context.Background())
	defer cancelBackups()
	backupInterval := durationEnv("BACKUP_INTERVAL", 24*time.Hour)
	backupRetention := intEnv("BACKUP_RETENTION", 3)
	if backupInterval > 0 {
		go automaticBackups(ctx, logger, st, filepath.Join(dataDir, "backups"), backupInterval, backupRetention)
	}
	runtimeInterval := durationEnv("RUNTIME_RECONCILE_INTERVAL", 20*time.Second)
	if runtimeInterval > 0 {
		go automaticRuntimeReconcile(ctx, logger, server, runtimeInterval)
	}

	errorsChannel := make(chan error, 1)
	go func() {
		logger.Info("microgarden listening", "address", addr, "data_dir", dataDir, "version", version, "commit", commit)
		errorsChannel <- httpServer.ListenAndServe()
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case signalValue := <-signals:
		logger.Info("shutdown requested", "signal", signalValue.String())
	case err := <-errorsChannel:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
		return
	}
	cancelBackups()
	shutdownContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownContext); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		_ = httpServer.Close()
		os.Exit(1)
	}
}

func automaticRuntimeReconcile(ctx context.Context, logger *slog.Logger, server *httpapi.Server, interval time.Duration) {
	reconcile := func() {
		reconcileCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := server.HarvestJobResults(reconcileCtx); err != nil {
			logger.Debug("runtime job harvest unavailable", "error", err)
		}
		job, err := server.ReconcileRuntime(reconcileCtx, "", "")
		if err != nil {
			logger.Debug("runtime reconciliation unavailable", "error", err)
			return
		}
		logger.Debug("runtime reconciliation queued", "job", job.ID)
	}
	reconcile()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reconcile()
		}
	}
}

func configureLogger() *slog.Logger {
	options := &slog.HandlerOptions{Level: slog.LevelInfo}
	if strings.EqualFold(os.Getenv("LOG_FORMAT"), "text") {
		return slog.New(slog.NewTextHandler(os.Stdout, options))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, options))
}
func fatal(logger *slog.Logger, message string) { logger.Error(message); os.Exit(1) }
func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func boolEnv(name string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
func intEnv(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}
func durationEnv(name string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}
func defaultBaseURL(addr string) string {
	host := strings.TrimPrefix(addr, ":")
	if host == "" {
		host = "8080"
	}
	return "http://localhost:" + host
}

func ensureWritableDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(path, ".write-test-")
	if err != nil {
		return err
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}

func createBackup(st *store.Store, root string) (string, error) {
	if err := st.IntegrityCheck(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	name := "microgarden-" + time.Now().UTC().Format("20060102T150405Z")
	final := filepath.Join(root, name)
	if err := os.Mkdir(final, 0o700); err != nil {
		return "", err
	}
	dbPath := filepath.Join(final, "microgarden.sqlite")
	if err := st.Backup(dbPath); err != nil {
		_ = os.RemoveAll(final)
		return "", err
	}
	sum, err := sha256File(dbPath)
	if err != nil {
		_ = os.RemoveAll(final)
		return "", err
	}
	manifest := backupManifest{Version: 1, CreatedAt: time.Now().UTC(), Files: map[string]string{"microgarden.sqlite": sum}}
	contents, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(final, "manifest.json"), contents, 0o600); err != nil {
		_ = os.RemoveAll(final)
		return "", err
	}
	return final, nil
}
func verifyBackup(root string) error {
	contents, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		return err
	}
	var manifest backupManifest
	if err := json.Unmarshal(contents, &manifest); err != nil {
		return err
	}
	if manifest.Version != 1 {
		return errors.New("unsupported backup manifest version")
	}
	for name, expected := range manifest.Files {
		actual, err := sha256File(filepath.Join(root, name))
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("checksum mismatch for %s", name)
		}
	}
	return nil
}
func restoreBackup(dataDir, root string) error {
	if err := verifyBackup(root); err != nil {
		return err
	}
	source := filepath.Join(root, "microgarden.sqlite")
	target := filepath.Join(dataDir, "microgarden.sqlite")
	temporary := target + ".restore"
	if err := copyFile(source, temporary); err != nil {
		return err
	}
	if err := os.Chmod(temporary, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, target)
}
func sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
func automaticBackups(ctx context.Context, logger *slog.Logger, st *store.Store, root string, interval time.Duration, retention int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			path, err := createBackup(st, root)
			if err != nil {
				logger.Error("automatic backup failed", "error", err)
				continue
			}
			logger.Info("automatic backup complete", "path", path)
			pruneBackups(root, retention)
		}
	}
}
func pruneBackups(root string, retention int) {
	if retention < 1 {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	items := []item{}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "microgarden-") {
			continue
		}
		info, err := entry.Info()
		if err == nil {
			items = append(items, item{entry.Name(), info.ModTime()})
		}
	}
	for len(items) > retention {
		oldest := 0
		for i := 1; i < len(items); i++ {
			if items[i].mod.Before(items[oldest].mod) {
				oldest = i
			}
		}
		_ = os.RemoveAll(filepath.Join(root, items[oldest].name))
		items = append(items[:oldest], items[oldest+1:]...)
	}
}

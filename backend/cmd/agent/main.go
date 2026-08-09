package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"microgarden/internal/runtimeagent"
)

var version = "1.0.0"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	socket := env("AGENT_SOCKET", "/run/microgarden/agent.sock")
	_ = os.Remove(socket)
	if err := os.MkdirAll(filepathDir(socket), 0o750); err != nil {
		fatal(logger, "create agent socket directory", err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		fatal(logger, "listen on agent socket", err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0o660); err != nil {
		fatal(logger, "set agent socket permissions", err)
	}
	if gid := intEnv("AGENT_SOCKET_GID", 10001); gid >= 0 {
		if err := os.Chown(socket, 0, gid); err != nil {
			fatal(logger, "set agent socket ownership", err)
		}
	}

	agent, err := runtimeagent.New(runtimeagent.Config{
		DockerSocket:       env("DOCKER_SOCKET", "/var/run/docker.sock"),
		DataRoot:           env("DATA_ROOT", "/srv/microgarden"),
		DockerDataRoot:     env("DOCKER_DATA_ROOT", env("DATA_ROOT", "/srv/microgarden")),
		StaticImage:        strings.TrimSpace(os.Getenv("STATIC_IMAGE")),
		GHCRUsername:       strings.TrimSpace(os.Getenv("GHCR_USERNAME")),
		GHCRTokenFile:      strings.TrimSpace(os.Getenv("GHCR_TOKEN_FILE")),
		CaddyAdminSocket:   env("CADDY_ADMIN_SOCKET", "/run/caddy-admin/admin.sock"),
		CaddyAdminConfig:   env("CADDY_ADMIN_CONFIG", "/run/caddy-admin/admin.sock"),
		SiteAddress:        env("SITE_ADDRESS", "apps.survanity.com"),
		ManagementUpstream: env("MANAGEMENT_UPSTREAM", "app:8080"),
		CaddyContainer:     env("CADDY_CONTAINER", "microgarden-caddy"),
		MemoryLimitBytes:   int64Env("RUNTIME_MEMORY_BYTES", 512*1024*1024),
		NanoCPUs:           int64Env("RUNTIME_NANO_CPUS", 1_000_000_000),
		PidsLimit:          int64Env("RUNTIME_PIDS_LIMIT", 256),
		SnapshotRetention:  intEnv("RUNTIME_SNAPSHOT_RETENTION", 5),
		CleanupInterval:    durationEnv("RUNTIME_CLEANUP_INTERVAL", time.Hour),
		Logger:             logger,
		Version:            version,
	})
	if err != nil {
		fatal(logger, "configure runtime agent", err)
	}
	startup, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	if err := agent.Start(startup); err != nil {
		cancelStartup()
		fatal(logger, "connect to Docker", err)
	}
	cancelStartup()

	server := &http.Server{Handler: runtimeagent.NewHTTPServer(agent, logger).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 60 * time.Second}
	errorsChannel := make(chan error, 1)
	go func() {
		logger.Info("microgarden runtime agent listening", "socket", socket, "version", version)
		errorsChannel <- server.Serve(listener)
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case signalValue := <-signals:
		logger.Info("shutdown requested", "signal", signalValue.String())
	case err := <-errorsChannel:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(logger, "runtime agent stopped", err)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	_ = os.Remove(socket)
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func intEnv(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func int64Env(name string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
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
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func filepathDir(path string) string {
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "."
	}
	return path[:index]
}

func fatal(logger *slog.Logger, message string, err error) {
	logger.Error(message, "error", err)
	os.Exit(1)
}

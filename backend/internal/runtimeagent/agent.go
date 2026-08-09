package runtimeagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"microgarden/internal/agentproto"
)

var applicationIDPattern = regexp.MustCompile(`^app_[a-f0-9]{24}$`)

type Config struct {
	DockerSocket       string
	DataRoot           string
	DockerDataRoot     string
	StaticImage        string
	GHCRUsername       string
	GHCRTokenFile      string
	CaddyAdminSocket   string
	CaddyAdminConfig   string
	SiteAddress        string
	ManagementUpstream string
	CaddyContainer     string
	MemoryLimitBytes   int64
	NanoCPUs           int64
	PidsLimit          int64
	Logger             *slog.Logger
	Version            string
}

type Agent struct {
	config       Config
	docker       *dockerClient
	caddy        *caddyClient
	mu           sync.Mutex
	statuses     map[string]agentproto.RuntimeStatus
	specs        map[string]agentproto.ApplicationSpec
	reconciledAt time.Time
}

func New(config Config) (*Agent, error) {
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.DockerSocket == "" {
		config.DockerSocket = "/var/run/docker.sock"
	}
	if config.DataRoot == "" {
		config.DataRoot = "/srv/microgarden"
	}
	if config.DockerDataRoot == "" {
		config.DockerDataRoot = config.DataRoot
	}
	config.GHCRUsername = strings.TrimSpace(config.GHCRUsername)
	config.GHCRTokenFile = strings.TrimSpace(config.GHCRTokenFile)
	if config.GHCRUsername != "" && config.GHCRTokenFile == "" {
		return nil, errors.New("GHCR_TOKEN_FILE is required when GHCR_USERNAME is configured")
	}
	if config.CaddyAdminSocket == "" {
		config.CaddyAdminSocket = "/run/caddy-admin/admin.sock"
	}
	if config.CaddyAdminConfig == "" {
		config.CaddyAdminConfig = config.CaddyAdminSocket
	}
	if config.ManagementUpstream == "" {
		config.ManagementUpstream = "app:8080"
	}
	if config.CaddyContainer == "" {
		config.CaddyContainer = "microgarden-caddy"
	}
	if config.MemoryLimitBytes <= 0 {
		config.MemoryLimitBytes = 512 * 1024 * 1024
	}
	if config.NanoCPUs <= 0 {
		config.NanoCPUs = 1_000_000_000
	}
	if config.PidsLimit <= 0 {
		config.PidsLimit = 256
	}
	if config.Version == "" {
		config.Version = "dev"
	}
	if !validHostname(config.SiteAddress) {
		return nil, errors.New("SITE_ADDRESS must be a valid management hostname")
	}
	for _, directory := range []string{config.DataRoot, filepath.Join(config.DataRoot, "applications"), filepath.Join(config.DataRoot, "releases")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	return &Agent{
		config:   config,
		docker:   newDockerClient(config.DockerSocket),
		caddy:    newCaddyClient(config.CaddyAdminSocket),
		statuses: map[string]agentproto.RuntimeStatus{},
		specs:    map[string]agentproto.ApplicationSpec{},
	}, nil
}

func (a *Agent) Start(ctx context.Context) error {
	if err := a.docker.negotiate(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(a.config.StaticImage) == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return fmt.Errorf("determine agent container: %w", err)
		}
		container, err := a.docker.inspectContainer(ctx, hostname)
		if err != nil {
			return errors.New("STATIC_IMAGE is not set and the agent image could not be determined from Docker")
		}
		a.config.StaticImage = strings.TrimSpace(container.Config.Image)
		if a.config.StaticImage == "" {
			return errors.New("STATIC_IMAGE is not set and the agent container has no image reference")
		}
	}
	return nil
}

func (a *Agent) Health(ctx context.Context) agentproto.AgentHealth {
	a.mu.Lock()
	defer a.mu.Unlock()
	value := agentproto.AgentHealth{
		Status:        "connected",
		Version:       a.config.Version,
		DockerVersion: a.docker.version,
		DockerAPI:     a.docker.apiVersion,
		Applications:  len(a.specs),
		ReconciledAt:  a.reconciledAt,
	}
	if a.config.GHCRUsername != "" {
		value.Registries = []string{"ghcr.io"}
	}
	if a.docker.apiVersion == "" {
		value.Status = "degraded"
		value.Error = "docker API has not been negotiated"
	}
	return value
}

func (a *Agent) Reconcile(ctx context.Context, specs []agentproto.ApplicationSpec) agentproto.ReconcileResponse {
	a.mu.Lock()
	defer a.mu.Unlock()

	response := agentproto.ReconcileResponse{ReconciledAt: time.Now().UTC()}
	nextSpecs := make(map[string]agentproto.ApplicationSpec, len(specs))
	statuses := make(map[string]agentproto.RuntimeStatus, len(specs))
	wanted := make(map[string]bool, len(specs))

	for _, spec := range specs {
		if err := validateSpec(spec); err != nil {
			statuses[spec.ID] = agentproto.RuntimeStatus{ApplicationID: spec.ID, DesiredState: spec.DesiredState, State: "failed", Error: err.Error()}
			continue
		}
		nextSpecs[spec.ID] = spec
		wanted[spec.ID] = true
		status := a.reconcileApplication(ctx, spec)
		statuses[spec.ID] = status
	}

	if err := a.pruneContainers(ctx, wanted); err != nil {
		a.config.Logger.Error("prune managed containers", "error", err)
	}
	if err := a.pruneNetworks(ctx, wanted); err != nil {
		a.config.Logger.Error("prune managed networks", "error", err)
	}

	caddyfile := renderCaddyfile(a.config.CaddyAdminConfig, a.config.SiteAddress, a.config.ManagementUpstream, specs, statuses)
	if err := a.caddy.loadCaddyfile(ctx, caddyfile); err != nil {
		response.RouteError = err.Error()
		a.config.Logger.Error("reload Caddy routes", "error", err)
	}

	a.statuses = statuses
	a.specs = nextSpecs
	a.reconciledAt = response.ReconciledAt
	for _, status := range statuses {
		response.Statuses = append(response.Statuses, status)
	}
	sort.Slice(response.Statuses, func(i, j int) bool { return response.Statuses[i].ApplicationID < response.Statuses[j].ApplicationID })
	return response
}

func (a *Agent) reconcileApplication(ctx context.Context, spec agentproto.ApplicationSpec) agentproto.RuntimeStatus {
	status := agentproto.RuntimeStatus{ApplicationID: spec.ID, DesiredState: spec.DesiredState, State: "stopped"}
	name := containerName(spec.ID)
	network := networkName(spec.ID)

	if spec.DesiredState == "stopped" {
		container, err := a.docker.inspectContainer(ctx, name)
		if err != nil {
			if isDockerNotFound(err) {
				return status
			}
			status.State, status.Error = "failed", err.Error()
			return status
		}
		if container.State.Running {
			status.State = "stopping"
			if err := a.docker.stopContainer(ctx, name, 15); err != nil {
				status.State, status.Error = "failed", err.Error()
				return status
			}
		}
		return a.inspectStatus(ctx, spec, false)
	}

	if spec.Release == nil {
		status.State = "failed"
		status.Error = "running applications require an active release"
		return status
	}
	if err := a.docker.ensureApplicationNetwork(ctx, network, spec.ID, a.config.CaddyContainer); err != nil {
		status.State, status.Error = "failed", err.Error()
		return status
	}

	image, binds, command, err := a.runtimeDefinition(spec)
	if err != nil {
		status.State, status.Error = "failed", err.Error()
		return status
	}
	container, inspectErr := a.docker.inspectContainer(ctx, name)
	if inspectErr != nil && !isDockerNotFound(inspectErr) {
		status.State, status.Error = "failed", inspectErr.Error()
		return status
	}

	imageReady := inspectErr == nil
	if isDockerNotFound(inspectErr) {
		status.State = "pulling"
		credential, err := a.registryCredential(image)
		if err != nil {
			status.State, status.Error = "failed", err.Error()
			return status
		}
		if err := a.docker.pullImage(ctx, image, credential); err != nil && !a.docker.imageExists(ctx, image) {
			status.State, status.Error = "failed", err.Error()
			return status
		}
		imageReady = true
	}

	if spec.RuntimeType == "container" && imageReady {
		imageInfo, err := a.docker.inspectImage(ctx, image)
		if err != nil {
			status.State, status.Error = "failed", "inspect container image volumes: "+err.Error()
			return status
		}
		warnings, volumeErr := assessDeclaredVolumes(imageInfo.Config.Volumes, spec.PersistentPath)
		status.Warnings = warnings
		if volumeErr != nil {
			if inspectErr == nil && container.State.Running {
				current := a.inspectStatus(ctx, spec, false)
				current.Error = volumeErr.Error()
				current.Warnings = warnings
				return current
			}
			status.State, status.Error = "failed", volumeErr.Error()
			return status
		}
	}

	if inspectErr == nil && !containerMatches(container, spec, image) {
		if container.State.Running {
			_ = a.docker.stopContainer(ctx, name, 15)
		}
		if err := a.docker.removeContainer(ctx, name, true); err != nil {
			status.State, status.Error = "failed", err.Error()
			return status
		}
		inspectErr = &dockerError{StatusCode: 404}
	}
	if isDockerNotFound(inspectErr) {
		status.State = "creating"
		payload := a.containerPayload(spec, image, network, binds, command)
		if err := a.docker.createContainer(ctx, name, payload); err != nil {
			status.State, status.Error = "failed", err.Error()
			return status
		}
		if len(spec.SecretFiles) > 0 {
			if err := a.docker.copySecretFiles(ctx, name, spec.SecretFiles); err != nil {
				_ = a.docker.removeContainer(ctx, name, true)
				status.State, status.Error = "failed", "install secret files: "+err.Error()
				return status
			}
		}
	}
	container, err = a.docker.inspectContainer(ctx, name)
	if err != nil {
		status.State, status.Error = "failed", err.Error()
		return status
	}
	if !container.State.Running {
		status.State = "starting"
		if err := a.docker.startContainer(ctx, name); err != nil {
			status.State, status.Error = "failed", err.Error()
			return status
		}
	}
	return a.inspectStatus(ctx, spec, false)
}

func (a *Agent) runtimeDefinition(spec agentproto.ApplicationSpec) (string, []string, []string, error) {
	release := spec.Release
	if release.Kind != spec.RuntimeType {
		return "", nil, nil, errors.New("active release kind does not match application runtime")
	}
	switch spec.RuntimeType {
	case "static":
		root, err := a.safeStaticPath(spec.ID, release.ArtifactPath)
		if err != nil {
			return "", nil, nil, err
		}
		if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
			return "", nil, nil, errors.New("static release must contain index.html at its root")
		}
		dockerRoot, err := a.dockerHostPath(root)
		if err != nil {
			return "", nil, nil, err
		}
		return a.config.StaticImage, []string{dockerRoot + ":/site:ro"}, nil, nil
	case "container":
		image := strings.TrimSpace(release.ImageRef)
		if image == "" {
			return "", nil, nil, errors.New("container release has no image reference")
		}
		if digest := strings.TrimSpace(release.Digest); digest != "" && !strings.Contains(image, "@") {
			if !strings.HasPrefix(digest, "sha256:") {
				return "", nil, nil, errors.New("release digest must use sha256:<digest>")
			}
			image += "@" + digest
		}
		dataPath := filepath.Join(a.config.DataRoot, "applications", spec.ID, "data")
		if err := os.MkdirAll(dataPath, 0o777); err != nil {
			return "", nil, nil, err
		}
		if err := os.Chmod(dataPath, 0o777); err != nil {
			return "", nil, nil, err
		}
		dockerDataPath, err := a.dockerHostPath(dataPath)
		if err != nil {
			return "", nil, nil, err
		}
		return image, []string{dockerDataPath + ":" + spec.PersistentPath}, nil, nil
	default:
		return "", nil, nil, errors.New("unsupported runtime type")
	}
}

func (a *Agent) containerPayload(spec agentproto.ApplicationSpec, image, network string, binds, command []string) map[string]any {
	labels := map[string]string{
		"io.microgarden.managed":         "true",
		"io.microgarden.application":     spec.ID,
		"io.microgarden.release":         spec.Release.ID,
		"io.microgarden.runtime":         spec.RuntimeType,
		"io.microgarden.config-hash":     spec.ConfigHash,
		"io.microgarden.persistent-path": spec.PersistentPath,
	}
	config := map[string]any{
		"Image":        image,
		"Labels":       labels,
		"ExposedPorts": map[string]any{"8080/tcp": map[string]any{}},
		"HostConfig": map[string]any{
			"NetworkMode":    network,
			"Binds":          binds,
			"ReadonlyRootfs": true,
			"CapDrop":        []string{"ALL"},
			"SecurityOpt":    []string{"no-new-privileges:true"},
			"Memory":         a.config.MemoryLimitBytes,
			"NanoCpus":       a.config.NanoCPUs,
			"PidsLimit":      a.config.PidsLimit,
			"Tmpfs":          map[string]string{"/tmp": "rw,noexec,nosuid,size=67108864,mode=1777"},
			"RestartPolicy":  map[string]any{"Name": "no", "MaximumRetryCount": 0},
		},
	}
	if spec.RuntimeType == "static" {
		config["Entrypoint"] = []string{"/usr/local/bin/microgarden-static"}
		config["Env"] = []string{"ADDR=:8080", "SITE_ROOT=/site", "HOME=/tmp", "TMPDIR=/tmp"}
	} else {
		env := make([]string, 0, len(spec.Environment)+4)
		for _, item := range spec.Environment {
			env = append(env, item.Name+"="+item.Value)
		}
		for _, item := range spec.SecretFiles {
			env = append(env, item.Name+"_FILE=/run/microgarden-secrets/"+strings.ToLower(item.Name))
		}
		env = append(env,
			"MICROGARDEN_APP_ID="+spec.ID,
			"MICROGARDEN_RELEASE_ID="+spec.Release.ID,
			"MICROGARDEN_RELEASE_VERSION="+spec.Release.Version,
		)
		for _, domain := range spec.Domains {
			if domain.Primary && domain.Enabled {
				env = append(env, "MICROGARDEN_PRIMARY_DOMAIN="+domain.Hostname)
				break
			}
		}
		config["Env"] = env
	}
	if len(command) > 0 {
		config["Cmd"] = command
	}
	return config
}

func (a *Agent) inspectStatus(ctx context.Context, spec agentproto.ApplicationSpec, withStats bool) agentproto.RuntimeStatus {
	status := agentproto.RuntimeStatus{ApplicationID: spec.ID, DesiredState: spec.DesiredState, State: "unknown", PersistentPath: spec.PersistentPath}
	container, err := a.docker.inspectContainer(ctx, containerName(spec.ID))
	if err != nil {
		if isDockerNotFound(err) {
			if spec.DesiredState == "stopped" {
				status.State = "stopped"
			} else {
				status.State = "failed"
				status.Error = "runtime container is missing"
			}
			return status
		}
		status.State, status.Error = "failed", err.Error()
		return status
	}
	status.ContainerID = shortID(container.ID)
	status.State = container.State.Status
	status.RestartCount = container.RestartCount
	status.Image = container.Config.Image
	status.ReleaseID = container.Config.Labels["io.microgarden.release"]
	if container.State.Health != nil {
		status.Health = container.State.Health.Status
	} else if container.State.Running {
		status.Health = "unknown"
	}
	if parsed, err := time.Parse(time.RFC3339Nano, container.State.StartedAt); err == nil && !parsed.IsZero() && container.State.Running {
		status.StartedAt = &parsed
	}
	if container.State.Error != "" {
		status.Error = container.State.Error
	}
	if container.State.Running && withStats {
		if memory, cpu, err := a.docker.stats(ctx, containerName(spec.ID)); err == nil {
			status.MemoryBytes, status.CPUPercent = memory, cpu
		}
	}
	return status
}

func (a *Agent) Status(ctx context.Context, applicationID string) (agentproto.RuntimeStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	spec, ok := a.specs[applicationID]
	if !ok {
		return agentproto.RuntimeStatus{}, errors.New("application has not been reconciled")
	}
	status := a.inspectStatus(ctx, spec, true)
	if previous, ok := a.statuses[applicationID]; ok {
		status.Warnings = append([]string(nil), previous.Warnings...)
		if status.Error == "runtime container is missing" && previous.Error != "" {
			status.State = previous.State
			status.Error = previous.Error
		}
	}
	a.statuses[applicationID] = status
	return status, nil
}

func (a *Agent) Restart(ctx context.Context, applicationID string) (agentproto.RuntimeStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	spec, ok := a.specs[applicationID]
	if !ok {
		return agentproto.RuntimeStatus{}, errors.New("application has not been reconciled")
	}
	if spec.DesiredState != "running" {
		return agentproto.RuntimeStatus{}, errors.New("cannot restart an application whose desired state is stopped")
	}
	if err := a.docker.restartContainer(ctx, containerName(applicationID), 15); err != nil {
		return agentproto.RuntimeStatus{}, err
	}
	status := a.inspectStatus(ctx, spec, true)
	a.statuses[applicationID] = status
	return status, nil
}

func (a *Agent) Logs(ctx context.Context, applicationID string, tail int) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.specs[applicationID]; !ok {
		return "", errors.New("application has not been reconciled")
	}
	return a.docker.logs(ctx, containerName(applicationID), tail)
}

func (a *Agent) pruneContainers(ctx context.Context, wanted map[string]bool) error {
	containers, err := a.docker.listManagedContainers(ctx)
	if err != nil {
		return err
	}
	for _, container := range containers {
		applicationID := container.Labels["io.microgarden.application"]
		if applicationID != "" && !wanted[applicationID] {
			_ = a.docker.stopContainer(ctx, container.ID, 10)
			if err := a.docker.removeContainer(ctx, container.ID, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Agent) pruneNetworks(ctx context.Context, wanted map[string]bool) error {
	networks, err := a.docker.listManagedNetworks(ctx)
	if err != nil {
		return err
	}
	for _, network := range networks {
		applicationID := network.Labels["io.microgarden.application"]
		if applicationID != "" && !wanted[applicationID] {
			if err := a.docker.removeApplicationNetwork(ctx, network.Name, a.config.CaddyContainer); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Agent) safeStaticPath(applicationID, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("static release has no artifact path")
	}
	base := filepath.Join(a.config.DataRoot, "releases", applicationID)
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(a.config.DataRoot, raw)
	}
	baseResolved, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", errors.New("application release directory does not exist")
	}
	targetResolved, err := filepath.EvalSymlinks(raw)
	if err != nil {
		return "", errors.New("static release artifact path does not exist")
	}
	rel, err := filepath.Rel(baseResolved, targetResolved)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." || filepath.IsAbs(rel) {
		return "", errors.New("static release path escapes its application release directory")
	}
	return targetResolved, nil
}

func (a *Agent) dockerHostPath(path string) (string, error) {
	dataRoot := a.config.DataRoot
	if resolved, err := filepath.EvalSymlinks(dataRoot); err == nil {
		dataRoot = resolved
	}
	rel, err := filepath.Rel(dataRoot, path)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", errors.New("runtime path escapes data root")
	}
	return filepath.Join(a.config.DockerDataRoot, rel), nil
}

func (a *Agent) registryCredential(image string) (*registryCredential, error) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(image)), "ghcr.io/") {
		return nil, nil
	}
	if a.config.GHCRUsername == "" {
		return nil, nil
	}
	token, err := os.ReadFile(a.config.GHCRTokenFile)
	if err != nil {
		return nil, fmt.Errorf("read GHCR credential: %w", err)
	}
	password := strings.TrimSpace(string(token))
	if password == "" {
		return nil, errors.New("GHCR credential file is empty")
	}
	return &registryCredential{
		Username:      a.config.GHCRUsername,
		Password:      password,
		ServerAddress: "ghcr.io",
	}, nil
}

func validateSpec(spec agentproto.ApplicationSpec) error {
	if !applicationIDPattern.MatchString(spec.ID) {
		return errors.New("invalid application id")
	}
	if spec.RuntimeType != "static" && spec.RuntimeType != "container" {
		return errors.New("invalid runtime type")
	}
	if spec.DesiredState != "running" && spec.DesiredState != "stopped" {
		return errors.New("invalid desired state")
	}
	if spec.Visibility != "public" && spec.Visibility != "unlisted" && spec.Visibility != "private" {
		return errors.New("invalid visibility")
	}
	if spec.RuntimeType == "container" {
		if err := validatePersistentMountPath(spec.PersistentPath); err != nil {
			return err
		}
	}
	for _, domain := range spec.Domains {
		if !validHostname(domain.Hostname) {
			return fmt.Errorf("invalid application domain %q", domain.Hostname)
		}
	}
	for _, item := range spec.Environment {
		if item.Name == "" || strings.ContainsAny(item.Name, "=\x00") {
			return fmt.Errorf("invalid environment variable name %q", item.Name)
		}
		if strings.IndexByte(item.Value, 0) >= 0 {
			return fmt.Errorf("environment variable %q contains a NUL byte", item.Name)
		}
	}
	for _, item := range spec.SecretFiles {
		if item.Name == "" || strings.ContainsAny(item.Name, "=\x00/") {
			return fmt.Errorf("invalid secret-file name %q", item.Name)
		}
	}
	return nil
}

func assessDeclaredVolumes(volumes map[string]any, persistentPath string) ([]string, error) {
	if len(volumes) == 0 {
		return nil, nil
	}
	declared := make([]string, 0, len(volumes))
	for volume := range volumes {
		volume = path.Clean(strings.TrimSpace(volume))
		if volume != "." && strings.HasPrefix(volume, "/") {
			declared = append(declared, volume)
		}
	}
	sort.Strings(declared)
	if len(declared) == 0 {
		return nil, nil
	}

	managed := false
	unmanaged := make([]string, 0, len(declared))
	for _, volume := range declared {
		if volume == persistentPath {
			managed = true
			continue
		}
		unmanaged = append(unmanaged, volume)
	}

	if !managed {
		message := fmt.Sprintf(
			"container image declares persistent volume(s) %s, but Microgarden is configured to persist %s; set the application's persistent path to the image volume before starting",
			strings.Join(declared, ", "),
			persistentPath,
		)
		migrationNote := fmt.Sprintf(
			"if an existing container already stores state at %s in an anonymous Docker volume, migrate that data into Microgarden's managed application data directory before applying the persistent-path change",
			strings.Join(declared, ", "),
		)
		return []string{message, migrationNote}, errors.New(message)
	}
	if len(unmanaged) > 0 {
		message := fmt.Sprintf(
			"container image declares additional unmanaged volume(s) %s; Microgarden v0.4.1 manages one persistent container path (%s) and will not create anonymous state volumes",
			strings.Join(unmanaged, ", "),
			persistentPath,
		)
		return []string{message}, errors.New(message)
	}
	return nil, nil
}

func validatePersistentMountPath(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") || strings.IndexByte(value, 0) >= 0 || strings.ContainsAny(value, "\r\n\t") {
		return errors.New("persistent path must be an absolute Linux container path")
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == "/" || cleaned != value || len(cleaned) > 240 {
		return errors.New("persistent path must be a clean, dedicated application data directory")
	}
	blocked := []string{"/proc", "/sys", "/dev", "/run", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/tmp"}
	for _, prefix := range blocked {
		if cleaned == prefix || strings.HasPrefix(cleaned, prefix+"/") {
			return fmt.Errorf("persistent path %q overlaps a reserved container path", cleaned)
		}
	}
	return nil
}

func validHostname(value string) bool {
	value = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(value, ".")))
	if value == "" || len(value) > 253 || !strings.Contains(value, ".") || strings.ContainsAny(value, "/:?# ") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	return true
}

func containerMatches(container dockerContainerInspect, spec agentproto.ApplicationSpec, image string) bool {
	labels := container.Config.Labels
	return labels["io.microgarden.managed"] == "true" &&
		labels["io.microgarden.application"] == spec.ID &&
		labels["io.microgarden.release"] == spec.Release.ID &&
		labels["io.microgarden.runtime"] == spec.RuntimeType &&
		labels["io.microgarden.config-hash"] == spec.ConfigHash &&
		labels["io.microgarden.persistent-path"] == spec.PersistentPath &&
		container.Config.Image == image
}

func containerName(applicationID string) string {
	return "microgarden-" + strings.TrimPrefix(applicationID, "app_")
}

func networkName(applicationID string) string {
	return "mgnet-" + strings.TrimPrefix(applicationID, "app_")
}

func shortID(value string) string {
	if len(value) > 12 {
		return value[:12]
	}
	return value
}

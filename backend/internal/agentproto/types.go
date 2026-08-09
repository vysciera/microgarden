package agentproto

import "time"

type ReleaseSpec struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	ImageRef     string `json:"image_ref,omitempty"`
	ArtifactPath string `json:"artifact_path,omitempty"`
	Digest       string `json:"digest,omitempty"`
	Version      string `json:"version,omitempty"`
}

type DomainSpec struct {
	Hostname string `json:"hostname"`
	Primary  bool   `json:"primary"`
	Enabled  bool   `json:"enabled"`
}

type EnvironmentSpec struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SecretFileSpec struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type ApplicationSpec struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	RuntimeType    string            `json:"runtime_type"`
	DesiredState   string            `json:"desired_state"`
	Visibility     string            `json:"visibility"`
	PersistentPath string            `json:"persistent_path,omitempty"`
	Release        *ReleaseSpec      `json:"release,omitempty"`
	Domains        []DomainSpec      `json:"domains"`
	Environment    []EnvironmentSpec `json:"environment,omitempty"`
	SecretFiles    []SecretFileSpec  `json:"secret_files,omitempty"`
	ConfigHash     string            `json:"config_hash,omitempty"`
}

type ReconcileRequest struct {
	Applications []ApplicationSpec `json:"applications"`
}

type ReconcileResponse struct {
	Statuses     []RuntimeStatus `json:"statuses"`
	ReconciledAt time.Time       `json:"reconciled_at"`
	RouteError   string          `json:"route_error,omitempty"`
}

type RuntimeStatus struct {
	ApplicationID  string     `json:"application_id"`
	DesiredState   string     `json:"desired_state"`
	State          string     `json:"state"`
	Health         string     `json:"health,omitempty"`
	ContainerID    string     `json:"container_id,omitempty"`
	ReleaseID      string     `json:"release_id,omitempty"`
	Image          string     `json:"image,omitempty"`
	PersistentPath string     `json:"persistent_path,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	RestartCount   int        `json:"restart_count,omitempty"`
	MemoryBytes    uint64     `json:"memory_bytes,omitempty"`
	CPUPercent     float64    `json:"cpu_percent,omitempty"`
	Error          string     `json:"error,omitempty"`
	Warnings       []string   `json:"warnings,omitempty"`
}

type AgentHealth struct {
	Status        string    `json:"status"`
	Version       string    `json:"version"`
	DockerVersion string    `json:"docker_version,omitempty"`
	DockerAPI     string    `json:"docker_api,omitempty"`
	Applications  int       `json:"applications"`
	Registries    []string  `json:"registries,omitempty"`
	ReconciledAt  time.Time `json:"reconciled_at,omitempty"`
	Error         string    `json:"error,omitempty"`
}

type LogsResponse struct {
	ApplicationID string `json:"application_id"`
	Logs          string `json:"logs"`
}

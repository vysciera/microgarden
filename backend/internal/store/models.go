package store

import "time"

type User struct {
	ID              int64     `json:"id"`
	Username        string    `json:"username"`
	PasswordHash    string    `json:"-"`
	RecoveryKeyHash string    `json:"-"`
	SessionVersion  int64     `json:"session_version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type PublicUser struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

func (u User) Public() PublicUser {
	return PublicUser{ID: u.ID, Username: u.Username, CreatedAt: u.CreatedAt}
}

type Application struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	Slug                 string    `json:"slug"`
	Description          string    `json:"description,omitempty"`
	RuntimeType          string    `json:"runtime_type"`
	PersistentPath       string    `json:"persistent_path,omitempty"`
	HealthPath           string    `json:"health_path,omitempty"`
	HealthTimeoutSeconds int       `json:"health_timeout_seconds"`
	DesiredState         string    `json:"desired_state"`
	RuntimeStatus        string    `json:"runtime_status"`
	Visibility           string    `json:"visibility"`
	PrimaryDomain        string    `json:"primary_domain,omitempty"`
	ActiveReleaseID      string    `json:"active_release_id,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

type Domain struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	Hostname      string    `json:"hostname"`
	Primary       bool      `json:"primary"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
}

type Release struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	Version       string    `json:"version"`
	Kind          string    `json:"kind"`
	ImageRef      string    `json:"image_ref,omitempty"`
	ArtifactPath  string    `json:"artifact_path,omitempty"`
	Digest        string    `json:"digest,omitempty"`
	Notes         string    `json:"notes,omitempty"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"created_at"`
}

type Summary struct {
	Applications int `json:"applications"`
	Running      int `json:"running"`
	Stopped      int `json:"stopped"`
	Releases     int `json:"releases"`
	Domains      int `json:"domains"`
}

type DeploymentEvent struct {
	ID                 string    `json:"id"`
	ApplicationID      string    `json:"application_id"`
	Action             string    `json:"action"`
	Status             string    `json:"status"`
	ReleaseID          string    `json:"release_id,omitempty"`
	PreviousReleaseID  string    `json:"previous_release_id,omitempty"`
	SnapshotID         string    `json:"snapshot_id,omitempty"`
	ConfigHash         string    `json:"config_hash,omitempty"`
	PreviousConfigHash string    `json:"previous_config_hash,omitempty"`
	ContainerID        string    `json:"container_id,omitempty"`
	Message            string    `json:"message,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
}

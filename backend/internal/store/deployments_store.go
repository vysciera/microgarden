package store

import (
	"strings"
)

type DeploymentInput struct {
	ID                 string
	ApplicationID      string
	Action             string
	Status             string
	ReleaseID          string
	PreviousReleaseID  string
	SnapshotID         string
	ConfigHash         string
	PreviousConfigHash string
	ContainerID        string
	Message            string
}

func (s *Store) RecordDeployment(input DeploymentInput) (DeploymentEvent, error) {
	input.ApplicationID = strings.TrimSpace(input.ApplicationID)
	input.Action = cleanText(input.Action, 64)
	input.Status = cleanText(input.Status, 32)
	input.ReleaseID = cleanText(input.ReleaseID, 128)
	input.PreviousReleaseID = cleanText(input.PreviousReleaseID, 128)
	input.SnapshotID = cleanText(input.SnapshotID, 128)
	input.ConfigHash = cleanText(input.ConfigHash, 128)
	input.PreviousConfigHash = cleanText(input.PreviousConfigHash, 128)
	input.ContainerID = cleanText(input.ContainerID, 128)
	input.Message = cleanText(input.Message, 4000)
	if input.ApplicationID == "" || input.Action == "" || input.Status == "" {
		return DeploymentEvent{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := requireApplicationExists(s.db, input.ApplicationID); err != nil {
		return DeploymentEvent{}, err
	}
	if strings.TrimSpace(input.ID) == "" {
		input.ID = newID("dep_")
	}
	now := nowString()
	if _, err := s.db.exec(`INSERT OR IGNORE INTO deployment_events(id,application_id,action,status,release_id,previous_release_id,snapshot_id,config_hash,previous_config_hash,container_id,message,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		input.ID, input.ApplicationID, input.Action, input.Status, input.ReleaseID, input.PreviousReleaseID, input.SnapshotID, input.ConfigHash, input.PreviousConfigHash, input.ContainerID, input.Message, now); err != nil {
		return DeploymentEvent{}, err
	}
	return s.deploymentByIDLocked(input.ApplicationID, input.ID)
}

func scanDeployment(row sqliteRow) DeploymentEvent {
	return DeploymentEvent{
		ID: row.text(0), ApplicationID: row.text(1), Action: row.text(2), Status: row.text(3), ReleaseID: row.text(4), PreviousReleaseID: row.text(5), SnapshotID: row.text(6), ConfigHash: row.text(7), PreviousConfigHash: row.text(8), ContainerID: row.text(9), Message: row.text(10), CreatedAt: parseTime(row.text(11)),
	}
}

func (s *Store) ListDeployments(applicationID string, limit int) ([]DeploymentEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []DeploymentEvent{}
	err := s.db.query(`SELECT id,application_id,action,status,release_id,previous_release_id,snapshot_id,config_hash,previous_config_hash,container_id,message,created_at FROM deployment_events WHERE application_id=? ORDER BY created_at DESC LIMIT ?`, []any{applicationID, limit}, func(row sqliteRow) error {
		items = append(items, scanDeployment(row))
		return nil
	})
	return items, err
}

func (s *Store) DeploymentByID(applicationID, deploymentID string) (DeploymentEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.deploymentByIDLocked(applicationID, deploymentID)
}

func (s *Store) deploymentByIDLocked(applicationID, deploymentID string) (DeploymentEvent, error) {
	var item DeploymentEvent
	found := false
	err := s.db.query(`SELECT id,application_id,action,status,release_id,previous_release_id,snapshot_id,config_hash,previous_config_hash,container_id,message,created_at FROM deployment_events WHERE application_id=? AND id=?`, []any{applicationID, deploymentID}, func(row sqliteRow) error {
		item = scanDeployment(row)
		found = true
		return nil
	})
	if err != nil {
		return DeploymentEvent{}, err
	}
	if !found {
		return DeploymentEvent{}, ErrNotFound
	}
	return item, nil
}

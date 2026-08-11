package store

import (
	"errors"
	"strings"
)

type ReleaseInput struct {
	Version      string
	ImageRef     string
	ArtifactPath string
	Digest       string
	Notes        string
}

func scanRelease(row sqliteRow) Release {
	return Release{ID: row.text(0), ApplicationID: row.text(1), Version: row.text(2), Kind: row.text(3), ImageRef: row.text(4), ArtifactPath: row.text(5), Digest: row.text(6), Notes: row.text(7), Active: row.bool(8), CreatedAt: parseTime(row.text(9))}
}

func (s *Store) ListReleases(applicationID string) ([]Release, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []Release{}
	err := s.db.query(`SELECT r.id,r.application_id,r.version,r.kind,r.image_ref,r.artifact_path,r.digest,r.notes,CASE WHEN a.active_release_id=r.id THEN 1 ELSE 0 END,r.created_at FROM releases r JOIN applications a ON a.id=r.application_id WHERE r.application_id=? ORDER BY r.created_at DESC`, []any{applicationID}, func(row sqliteRow) error { items = append(items, scanRelease(row)); return nil })
	return items, err
}

func (s *Store) CreateRelease(applicationID string, input ReleaseInput) (Release, error) {
	input.Version = strings.TrimSpace(input.Version)
	if err := validateReleaseVersion(input.Version); err != nil {
		return Release{}, err
	}
	input.ImageRef = cleanText(input.ImageRef, 500)
	input.ArtifactPath = cleanText(input.ArtifactPath, 500)
	input.Digest = cleanText(input.Digest, 200)
	input.Notes = cleanText(input.Notes, 4000)
	s.mu.Lock()
	defer s.mu.Unlock()
	app, err := s.applicationByIDLocked(applicationID)
	if err != nil {
		return Release{}, err
	}
	if app.RuntimeType == "container" {
		hasImage := input.ImageRef != ""
		hasArtifact := input.ArtifactPath != ""
		if hasImage == hasArtifact {
			return Release{}, errors.New("container releases require exactly one source: image_ref or uploaded ZIP artifact")
		}
	}
	if app.RuntimeType == "static" {
		if input.ArtifactPath == "" {
			return Release{}, errors.New("static releases require an uploaded ZIP artifact")
		}
		if input.ImageRef != "" {
			return Release{}, errors.New("static releases may not use image_ref")
		}
	}
	id := newID("rel_")
	_, err = s.db.exec(`INSERT INTO releases(id,application_id,version,kind,image_ref,artifact_path,digest,notes,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, applicationID, input.Version, app.RuntimeType, input.ImageRef, input.ArtifactPath, input.Digest, input.Notes, nowString())
	if err != nil {
		if uniqueViolation(err, "releases.application_id") || uniqueViolation(err, "releases.version") {
			return Release{}, ErrVersionTaken
		}
		return Release{}, err
	}
	var item Release
	found := false
	err = s.db.query(`SELECT r.id,r.application_id,r.version,r.kind,r.image_ref,r.artifact_path,r.digest,r.notes,CASE WHEN a.active_release_id=r.id THEN 1 ELSE 0 END,r.created_at FROM releases r JOIN applications a ON a.id=r.application_id WHERE r.id=?`, []any{id}, func(row sqliteRow) error { item = scanRelease(row); found = true; return nil })
	if err != nil {
		return Release{}, err
	}
	if !found {
		return Release{}, ErrNotFound
	}
	return item, nil
}

func (s *Store) ActivateRelease(applicationID, releaseID string) (Application, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.query(`SELECT 1 FROM releases WHERE id=? AND application_id=?`, []any{releaseID, applicationID}, func(row sqliteRow) error { exists = true; return nil }); err != nil {
		return Application{}, err
	}
	if !exists {
		return Application{}, ErrNotFound
	}
	changes, err := s.db.exec(`UPDATE applications SET active_release_id=?,updated_at=? WHERE id=?`, releaseID, nowString(), applicationID)
	if err != nil {
		return Application{}, err
	}
	if changes == 0 {
		return Application{}, ErrNotFound
	}
	return s.applicationByIDLocked(applicationID)
}

func (s *Store) DeleteRelease(applicationID, releaseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var active bool
	var found bool
	if err := s.db.query(`SELECT CASE WHEN a.active_release_id=r.id THEN 1 ELSE 0 END FROM releases r JOIN applications a ON a.id=r.application_id WHERE r.id=? AND r.application_id=?`, []any{releaseID, applicationID}, func(row sqliteRow) error { active = row.bool(0); found = true; return nil }); err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	if active {
		return ErrActiveRelease
	}
	changes, err := s.db.exec(`DELETE FROM releases WHERE id=? AND application_id=?`, releaseID, applicationID)
	if err != nil {
		return err
	}
	if changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ReleaseByID(applicationID, releaseID string) (Release, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var item Release
	found := false
	err := s.db.query(`SELECT r.id,r.application_id,r.version,r.kind,r.image_ref,r.artifact_path,r.digest,r.notes,CASE WHEN a.active_release_id=r.id THEN 1 ELSE 0 END,r.created_at FROM releases r JOIN applications a ON a.id=r.application_id WHERE r.id=? AND r.application_id=?`, []any{releaseID, applicationID}, func(row sqliteRow) error {
		item = scanRelease(row)
		found = true
		return nil
	})
	if err != nil {
		return Release{}, err
	}
	if !found {
		return Release{}, ErrNotFound
	}
	return item, nil
}

func (s *Store) SetReleaseArtifactPath(applicationID, releaseID, artifactPath string) (Release, error) {
	artifactPath = cleanText(artifactPath, 500)
	if artifactPath == "" {
		return Release{}, errors.New("artifact path is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.db.exec(`UPDATE releases SET artifact_path=? WHERE id=? AND application_id=? AND kind='static'`, artifactPath, releaseID, applicationID)
	if err != nil {
		return Release{}, err
	}
	if changes == 0 {
		return Release{}, ErrNotFound
	}
	var item Release
	found := false
	err = s.db.query(`SELECT r.id,r.application_id,r.version,r.kind,r.image_ref,r.artifact_path,r.digest,r.notes,CASE WHEN a.active_release_id=r.id THEN 1 ELSE 0 END,r.created_at FROM releases r JOIN applications a ON a.id=r.application_id WHERE r.id=? AND r.application_id=?`, []any{releaseID, applicationID}, func(row sqliteRow) error {
		item = scanRelease(row)
		found = true
		return nil
	})
	if err != nil {
		return Release{}, err
	}
	if !found {
		return Release{}, ErrNotFound
	}
	return item, nil
}

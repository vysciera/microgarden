package store

import (
	"errors"
	"strings"
)

type ApplicationInput struct {
	Name                 string
	Slug                 string
	Description          string
	RuntimeType          string
	Visibility           string
	PrimaryDomain        string
	PersistentPath       string
	HealthPath           string
	HealthTimeoutSeconds int
}

func scanApplication(row sqliteRow) Application {
	return Application{
		ID: row.text(0), Name: row.text(1), Slug: row.text(2), Description: row.text(3), RuntimeType: row.text(4), PersistentPath: row.text(5),
		HealthPath: row.text(6), HealthTimeoutSeconds: int(row.int64(7)), DesiredState: row.text(8), RuntimeStatus: "not_connected", Visibility: row.text(9), ActiveReleaseID: row.text(10),
		PrimaryDomain: row.text(11), CreatedAt: parseTime(row.text(12)), UpdatedAt: parseTime(row.text(13)),
	}
}

const applicationSelect = `SELECT a.id,a.name,a.slug,a.description,a.runtime_type,a.persistent_path,a.health_path,a.health_timeout_seconds,a.desired_state,a.visibility,COALESCE(a.active_release_id,''),
	COALESCE((SELECT d.hostname FROM domains d WHERE d.application_id=a.id AND d.primary_flag=1 LIMIT 1),''),a.created_at,a.updated_at FROM applications a`

func (s *Store) ListApplications() ([]Application, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []Application{}
	err := s.db.query(applicationSelect+` ORDER BY lower(a.name), a.created_at`, nil, func(row sqliteRow) error { items = append(items, scanApplication(row)); return nil })
	return items, err
}

func (s *Store) ApplicationByID(id string) (Application, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.applicationByIDLocked(id)
}

func (s *Store) applicationByIDLocked(id string) (Application, error) {
	var item Application
	found := false
	err := s.db.query(applicationSelect+` WHERE a.id=?`, []any{id}, func(row sqliteRow) error { item = scanApplication(row); found = true; return nil })
	if err != nil {
		return Application{}, err
	}
	if !found {
		return Application{}, ErrNotFound
	}
	return item, nil
}

func (s *Store) CreateApplication(input ApplicationInput) (Application, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = strings.ToLower(strings.TrimSpace(input.Slug))
	input.Description = cleanText(input.Description, 4000)
	input.RuntimeType = strings.TrimSpace(input.RuntimeType)
	input.Visibility = strings.TrimSpace(input.Visibility)
	persistentPath, err := NormalizePersistentPath(input.PersistentPath)
	if err != nil {
		return Application{}, err
	}
	input.PersistentPath = persistentPath
	healthPath, err := NormalizeHealthPath(input.HealthPath)
	if err != nil {
		return Application{}, err
	}
	input.HealthPath = healthPath
	healthTimeout, err := NormalizeHealthTimeout(input.HealthTimeoutSeconds)
	if err != nil {
		return Application{}, err
	}
	input.HealthTimeoutSeconds = healthTimeout
	if err := validateApplicationFields(input.Name, input.Slug, input.RuntimeType, input.Visibility); err != nil {
		return Application{}, err
	}
	domain, err := NormalizeHostname(input.PrimaryDomain)
	if err != nil {
		return Application{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err = s.db.exec("BEGIN IMMEDIATE"); err != nil {
		return Application{}, err
	}
	id := newID("app_")
	now := nowString()
	if _, err = s.db.exec(`INSERT INTO applications(id,name,slug,description,runtime_type,persistent_path,health_path,health_timeout_seconds,desired_state,visibility,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,'stopped',?,?,?)`, id, input.Name, input.Slug, input.Description, input.RuntimeType, input.PersistentPath, input.HealthPath, input.HealthTimeoutSeconds, input.Visibility, now, now); err != nil {
		rollback(s.db)
		if uniqueViolation(err, "applications.slug") {
			return Application{}, ErrSlugTaken
		}
		return Application{}, err
	}
	if _, err = s.db.exec(`INSERT INTO domains(id,application_id,hostname,primary_flag,enabled,created_at) VALUES(?,?,?,1,1,?)`, newID("dom_"), id, domain, now); err != nil {
		rollback(s.db)
		if uniqueViolation(err, "domains.hostname") {
			return Application{}, ErrDomainTaken
		}
		return Application{}, err
	}
	if _, err = s.db.exec("COMMIT"); err != nil {
		return Application{}, err
	}
	return s.applicationByIDLocked(id)
}

func (s *Store) UpdateApplication(id string, input ApplicationInput) (Application, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = strings.ToLower(strings.TrimSpace(input.Slug))
	input.Description = cleanText(input.Description, 4000)
	input.RuntimeType = strings.TrimSpace(input.RuntimeType)
	input.Visibility = strings.TrimSpace(input.Visibility)
	persistentPath, err := NormalizePersistentPath(input.PersistentPath)
	if err != nil {
		return Application{}, err
	}
	input.PersistentPath = persistentPath
	healthPath, err := NormalizeHealthPath(input.HealthPath)
	if err != nil {
		return Application{}, err
	}
	input.HealthPath = healthPath
	healthTimeout, err := NormalizeHealthTimeout(input.HealthTimeoutSeconds)
	if err != nil {
		return Application{}, err
	}
	input.HealthTimeoutSeconds = healthTimeout
	if err := validateApplicationFields(input.Name, input.Slug, input.RuntimeType, input.Visibility); err != nil {
		return Application{}, err
	}
	domain, err := NormalizeHostname(input.PrimaryDomain)
	if err != nil {
		return Application{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.applicationByIDLocked(id)
	if err != nil {
		return Application{}, err
	}
	if current.RuntimeType != input.RuntimeType {
		var releases int64
		if err := s.db.query(`SELECT COUNT(*) FROM releases WHERE application_id=?`, []any{id}, func(row sqliteRow) error {
			releases = row.int64(0)
			return nil
		}); err != nil {
			return Application{}, err
		}
		if releases > 0 {
			return Application{}, ErrRuntimeLocked
		}
	}
	if _, err = s.db.exec("BEGIN IMMEDIATE"); err != nil {
		return Application{}, err
	}
	changes, err := s.db.exec(`UPDATE applications SET name=?,slug=?,description=?,runtime_type=?,persistent_path=?,health_path=?,health_timeout_seconds=?,visibility=?,updated_at=? WHERE id=?`, input.Name, input.Slug, input.Description, input.RuntimeType, input.PersistentPath, input.HealthPath, input.HealthTimeoutSeconds, input.Visibility, nowString(), id)
	if err != nil {
		rollback(s.db)
		if uniqueViolation(err, "applications.slug") {
			return Application{}, ErrSlugTaken
		}
		return Application{}, err
	}
	if changes == 0 {
		rollback(s.db)
		return Application{}, ErrNotFound
	}

	var primaryID, matchingID string
	if err := s.db.query(`SELECT id,hostname FROM domains WHERE application_id=? AND primary_flag=1`, []any{id}, func(row sqliteRow) error {
		primaryID = row.text(0)
		return nil
	}); err != nil {
		rollback(s.db)
		return Application{}, err
	}
	if err := s.db.query(`SELECT id FROM domains WHERE application_id=? AND hostname=? COLLATE NOCASE LIMIT 1`, []any{id, domain}, func(row sqliteRow) error {
		matchingID = row.text(0)
		return nil
	}); err != nil {
		rollback(s.db)
		return Application{}, err
	}

	switch {
	case matchingID != "" && matchingID != primaryID:
		if _, err = s.db.exec(`UPDATE domains SET primary_flag=0 WHERE application_id=?`, id); err == nil {
			_, err = s.db.exec(`UPDATE domains SET primary_flag=1,enabled=1 WHERE id=?`, matchingID)
		}
	case primaryID == "":
		_, err = s.db.exec(`INSERT INTO domains(id,application_id,hostname,primary_flag,enabled,created_at) VALUES(?,?,?,1,1,?)`, newID("dom_"), id, domain, nowString())
	case matchingID == "":
		_, err = s.db.exec(`UPDATE domains SET hostname=?,enabled=1 WHERE id=?`, domain, primaryID)
	}
	if err != nil {
		rollback(s.db)
		if uniqueViolation(err, "domains.hostname") {
			return Application{}, ErrDomainTaken
		}
		return Application{}, err
	}
	if _, err = s.db.exec("COMMIT"); err != nil {
		return Application{}, err
	}
	return s.applicationByIDLocked(id)
}

func (s *Store) DeleteApplication(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.db.exec(`DELETE FROM applications WHERE id=?`, id)
	if err != nil {
		return err
	}
	if changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetDesiredState(id, state string) (Application, error) {
	state = strings.TrimSpace(state)
	if !validateDesiredState(state) {
		return Application{}, errors.New("state must be running or stopped")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.db.exec(`UPDATE applications SET desired_state=?,updated_at=? WHERE id=?`, state, nowString(), id)
	if err != nil {
		return Application{}, err
	}
	if changes == 0 {
		return Application{}, ErrNotFound
	}
	return s.applicationByIDLocked(id)
}

func (s *Store) Summary() (Summary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var summary Summary
	queries := []struct {
		q      string
		target *int
	}{
		{`SELECT COUNT(*) FROM applications`, &summary.Applications},
		{`SELECT COUNT(*) FROM applications WHERE desired_state='running'`, &summary.Running},
		{`SELECT COUNT(*) FROM applications WHERE desired_state='stopped'`, &summary.Stopped},
		{`SELECT COUNT(*) FROM releases`, &summary.Releases},
		{`SELECT COUNT(*) FROM domains`, &summary.Domains},
	}
	for _, item := range queries {
		if err := s.db.query(item.q, nil, func(row sqliteRow) error { *item.target = int(row.int64(0)); return nil }); err != nil {
			return Summary{}, err
		}
	}
	return summary, nil
}

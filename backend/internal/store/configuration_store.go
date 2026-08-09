package store

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

var configNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type ApplicationConfigEntry struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Value         string    `json:"value,omitempty"`
	Configured    bool      `json:"configured"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ApplicationConfigInput struct {
	Name  string
	Kind  string
	Value string
}

func validateConfigInput(input ApplicationConfigInput) (ApplicationConfigInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Kind = strings.ToLower(strings.TrimSpace(input.Kind))
	if !configNamePattern.MatchString(input.Name) {
		return input, errors.New("configuration name must match [A-Za-z_][A-Za-z0-9_]*")
	}
	if strings.HasPrefix(strings.ToUpper(input.Name), "MICROGARDEN_") {
		return input, errors.New("MICROGARDEN_* configuration names are reserved")
	}
	if input.Kind != "variable" && input.Kind != "secret" && input.Kind != "secret_file" {
		return input, errors.New("configuration kind must be variable, secret, or secret_file")
	}
	if len(input.Value) > 64*1024 {
		return input, errors.New("configuration value is too large")
	}
	return input, nil
}

func (s *Store) ListApplicationConfig(applicationID string) ([]ApplicationConfigEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []ApplicationConfigEntry{}
	err := s.db.query(`SELECT id,application_id,name,kind,value,created_at,updated_at FROM application_config WHERE application_id=? ORDER BY lower(name)`, []any{applicationID}, func(row sqliteRow) error {
		kind := row.text(3)
		value := row.text(4)
		item := ApplicationConfigEntry{ID: row.text(0), ApplicationID: row.text(1), Name: row.text(2), Kind: kind, Configured: true, CreatedAt: parseTime(row.text(5)), UpdatedAt: parseTime(row.text(6))}
		if kind == "variable" {
			item.Value = value
		}
		items = append(items, item)
		return nil
	})
	return items, err
}

func (s *Store) ApplicationConfigValues(applicationID string) ([]ApplicationConfigEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []ApplicationConfigEntry{}
	err := s.db.query(`SELECT id,application_id,name,kind,value,created_at,updated_at FROM application_config WHERE application_id=? ORDER BY lower(name)`, []any{applicationID}, func(row sqliteRow) error {
		items = append(items, ApplicationConfigEntry{ID: row.text(0), ApplicationID: row.text(1), Name: row.text(2), Kind: row.text(3), Value: row.text(4), Configured: true, CreatedAt: parseTime(row.text(5)), UpdatedAt: parseTime(row.text(6))})
		return nil
	})
	return items, err
}

func (s *Store) UpsertApplicationConfig(applicationID string, input ApplicationConfigInput) (ApplicationConfigEntry, error) {
	input, err := validateConfigInput(input)
	if err != nil {
		return ApplicationConfigEntry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.applicationByIDLocked(applicationID); err != nil {
		return ApplicationConfigEntry{}, err
	}
	now := nowString()
	var existingID string
	_ = s.db.query(`SELECT id FROM application_config WHERE application_id=? AND name=? COLLATE NOCASE LIMIT 1`, []any{applicationID, input.Name}, func(row sqliteRow) error { existingID = row.text(0); return nil })
	if existingID == "" {
		existingID = newID("cfg_")
		if _, err := s.db.exec(`INSERT INTO application_config(id,application_id,name,kind,value,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, existingID, applicationID, input.Name, input.Kind, input.Value, now, now); err != nil {
			return ApplicationConfigEntry{}, err
		}
	} else {
		if _, err := s.db.exec(`UPDATE application_config SET name=?,kind=?,value=?,updated_at=? WHERE id=?`, input.Name, input.Kind, input.Value, now, existingID); err != nil {
			return ApplicationConfigEntry{}, err
		}
	}
	var item ApplicationConfigEntry
	found := false
	err = s.db.query(`SELECT id,application_id,name,kind,value,created_at,updated_at FROM application_config WHERE id=?`, []any{existingID}, func(row sqliteRow) error {
		item = ApplicationConfigEntry{ID: row.text(0), ApplicationID: row.text(1), Name: row.text(2), Kind: row.text(3), Value: row.text(4), Configured: true, CreatedAt: parseTime(row.text(5)), UpdatedAt: parseTime(row.text(6))}
		found = true
		return nil
	})
	if err != nil {
		return ApplicationConfigEntry{}, err
	}
	if !found {
		return ApplicationConfigEntry{}, ErrNotFound
	}
	if item.Kind != "variable" {
		item.Value = ""
	}
	return item, nil
}

func (s *Store) DeleteApplicationConfig(applicationID, configID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.db.exec(`DELETE FROM application_config WHERE id=? AND application_id=?`, configID, applicationID)
	if err != nil {
		return err
	}
	if changes == 0 {
		return ErrNotFound
	}
	return nil
}

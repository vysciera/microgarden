package store

func scanDomain(row sqliteRow) Domain {
	return Domain{ID: row.text(0), ApplicationID: row.text(1), Hostname: row.text(2), Primary: row.bool(3), Enabled: row.bool(4), CreatedAt: parseTime(row.text(5))}
}

func (s *Store) ListDomains(applicationID string) ([]Domain, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := []Domain{}
	err := s.db.query(`SELECT id,application_id,hostname,primary_flag,enabled,created_at FROM domains WHERE application_id=? ORDER BY primary_flag DESC,hostname`, []any{applicationID}, func(row sqliteRow) error { items = append(items, scanDomain(row)); return nil })
	return items, err
}

func (s *Store) AddDomain(applicationID, hostname string, primary bool) (Domain, error) {
	var err error
	hostname, err = NormalizeHostname(hostname)
	if err != nil {
		return Domain{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err = requireApplicationExists(s.db, applicationID); err != nil {
		return Domain{}, err
	}
	if _, err = s.db.exec("BEGIN IMMEDIATE"); err != nil {
		return Domain{}, err
	}
	if primary {
		if _, err = s.db.exec(`UPDATE domains SET primary_flag=0 WHERE application_id=?`, applicationID); err != nil {
			rollback(s.db)
			return Domain{}, err
		}
	}
	id := newID("dom_")
	if _, err = s.db.exec(`INSERT INTO domains(id,application_id,hostname,primary_flag,enabled,created_at) VALUES(?,?,?,?,1,?)`, id, applicationID, hostname, primary, nowString()); err != nil {
		rollback(s.db)
		if uniqueViolation(err, "domains.hostname") {
			return Domain{}, ErrDomainTaken
		}
		return Domain{}, err
	}
	if _, err = s.db.exec("COMMIT"); err != nil {
		return Domain{}, err
	}
	var item Domain
	found := false
	err = s.db.query(`SELECT id,application_id,hostname,primary_flag,enabled,created_at FROM domains WHERE id=?`, []any{id}, func(row sqliteRow) error { item = scanDomain(row); found = true; return nil })
	if err != nil {
		return Domain{}, err
	}
	if !found {
		return Domain{}, ErrNotFound
	}
	return item, nil
}

func (s *Store) DeleteDomain(applicationID, domainID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var primary bool
	found := false
	if err := s.db.query(`SELECT primary_flag FROM domains WHERE id=? AND application_id=?`, []any{domainID, applicationID}, func(row sqliteRow) error { primary = row.bool(0); found = true; return nil }); err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	if primary {
		return ErrPrimaryDomain
	}
	changes, err := s.db.exec(`DELETE FROM domains WHERE id=? AND application_id=?`, domainID, applicationID)
	if err != nil {
		return err
	}
	if changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetPrimaryDomain(applicationID, domainID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	var exists bool
	if err := s.db.query(`SELECT 1 FROM domains WHERE id=? AND application_id=?`, []any{domainID, applicationID}, func(row sqliteRow) error { exists = true; return nil }); err != nil {
		rollback(s.db)
		return err
	}
	if !exists {
		rollback(s.db)
		return ErrNotFound
	}
	if _, err := s.db.exec(`UPDATE domains SET primary_flag=0 WHERE application_id=?`, applicationID); err != nil {
		rollback(s.db)
		return err
	}
	if _, err := s.db.exec(`UPDATE domains SET primary_flag=1,enabled=1 WHERE id=?`, domainID); err != nil {
		rollback(s.db)
		return err
	}
	_, err := s.db.exec("COMMIT")
	return err
}

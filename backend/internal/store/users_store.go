package store

import (
	"strings"
)

func scanUser(row sqliteRow) User {
	return User{
		ID: row.int64(0), Username: row.text(1), PasswordHash: row.text(2), RecoveryKeyHash: row.text(3),
		SessionVersion: row.int64(4), CreatedAt: parseTime(row.text(5)), UpdatedAt: parseTime(row.text(6)),
	}
}

func (s *Store) UserCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := int64(0)
	_ = s.db.query("SELECT COUNT(*) FROM users", nil, func(row sqliteRow) error { count = row.int64(0); return nil })
	return int(count)
}

func (s *Store) CreateInitialUser(username, passwordHash, recoveryHash string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.exec("BEGIN IMMEDIATE"); err != nil {
		return User{}, err
	}
	count := int64(0)
	if err := s.db.query("SELECT COUNT(*) FROM users", nil, func(row sqliteRow) error { count = row.int64(0); return nil }); err != nil {
		rollback(s.db)
		return User{}, err
	}
	if count > 0 {
		rollback(s.db)
		return User{}, ErrSetupClosed
	}
	now := nowString()
	if _, err := s.db.exec(`INSERT INTO users(username,password_hash,recovery_key_hash,session_version,created_at,updated_at) VALUES(?,?,?,?,?,?)`, username, passwordHash, recoveryHash, 1, now, now); err != nil {
		rollback(s.db)
		if uniqueViolation(err, "users.username") {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	if _, err := s.db.exec("COMMIT"); err != nil {
		return User{}, err
	}
	return s.userByUsernameLocked(username)
}

func (s *Store) UserByUsername(username string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.userByUsernameLocked(username)
}

func (s *Store) userByUsernameLocked(username string) (User, error) {
	var user User
	found := false
	err := s.db.query(`SELECT id,username,password_hash,recovery_key_hash,session_version,created_at,updated_at FROM users WHERE username = ? COLLATE NOCASE`, []any{strings.TrimSpace(username)}, func(row sqliteRow) error { user = scanUser(row); found = true; return nil })
	if err != nil {
		return User{}, err
	}
	if !found {
		return User{}, ErrNotFound
	}
	return user, nil
}

func (s *Store) UserByID(id int64) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var user User
	found := false
	err := s.db.query(`SELECT id,username,password_hash,recovery_key_hash,session_version,created_at,updated_at FROM users WHERE id = ?`, []any{id}, func(row sqliteRow) error { user = scanUser(row); found = true; return nil })
	if err != nil {
		return User{}, err
	}
	if !found {
		return User{}, ErrNotFound
	}
	return user, nil
}

func (s *Store) UpdateUsername(id int64, username string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changes, err := s.db.exec(`UPDATE users SET username=?, updated_at=? WHERE id=?`, strings.TrimSpace(username), nowString(), id)
	if err != nil {
		if uniqueViolation(err, "users.username") {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	if changes == 0 {
		return User{}, ErrNotFound
	}
	var user User
	found := false
	err = s.db.query(`SELECT id,username,password_hash,recovery_key_hash,session_version,created_at,updated_at FROM users WHERE id=?`, []any{id}, func(row sqliteRow) error { user = scanUser(row); found = true; return nil })
	if err != nil {
		return User{}, err
	}
	if !found {
		return User{}, ErrNotFound
	}
	return user, nil
}

func (s *Store) UpdatePasswordRecovery(id int64, passwordHash, recoveryHash string, invalidateSessions bool) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, err := func() (User, error) {
		var u User
		found := false
		err := s.db.query(`SELECT id,username,password_hash,recovery_key_hash,session_version,created_at,updated_at FROM users WHERE id=?`, []any{id}, func(row sqliteRow) error { u = scanUser(row); found = true; return nil })
		if err != nil {
			return User{}, err
		}
		if !found {
			return User{}, ErrNotFound
		}
		return u, nil
	}()
	if err != nil {
		return User{}, err
	}
	if passwordHash != "" {
		user.PasswordHash = passwordHash
	}
	if recoveryHash != "" {
		user.RecoveryKeyHash = recoveryHash
	}
	if invalidateSessions {
		user.SessionVersion++
	}
	user.UpdatedAt = parseTime(nowString())
	_, err = s.db.exec(`UPDATE users SET password_hash=?, recovery_key_hash=?, session_version=?, updated_at=? WHERE id=?`, user.PasswordHash, user.RecoveryKeyHash, user.SessionVersion, user.UpdatedAt.Format(timeRFC3339Nano()), id)
	if err != nil {
		return User{}, err
	}
	return user, nil
}

func timeRFC3339Nano() string { return "2006-01-02T15:04:05.999999999Z07:00" }
